package gitlab

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strconv"
	"time"

	gl "gitlab.com/gitlab-org/api/client-go"

	"github.com/Dan6erbond/greenlight/internal/domain"
	"github.com/Dan6erbond/greenlight/internal/provider"
)

var (
	_ provider.RangeReader        = (*Client)(nil)
	_ provider.ApprovalRuleReader = (*Client)(nil)
	_ provider.CheckReader        = (*Client)(nil)
)

// FilesSinceReview implements provider.RangeReader with the comparison the
// sync makes for the count of lines since the review: one REST request.
func (c *Client) FilesSinceReview(ctx context.Context, repo domain.RepoRef, pr domain.PullRequest) (domain.FileRange, error) {
	if !provider.Comparable(pr) {
		return domain.FileRange{}, provider.ErrNotComparable
	}
	r, _, err := c.compare(ctx, repo.FullPath, pr.LastReview.CommitSHA, pr.HeadSHA, pr.Files)
	return r, err
}

// mergeRequest reads fields of one merge request into out with one GraphQL
// query, whose complexity stays far below GitLab's limit of 250.
func (c *Client) mergeRequest(ctx context.Context, name string, repo domain.RepoRef, number int, fields string, out any) error {
	res, err := c.query(ctx, "query "+name+"($p: ID!, $iid: String!) {\n  project(fullPath: $p) { mergeRequest(iid: $iid) { "+fields+" } }\n}\n",
		map[string]any{"p": repo.FullPath, "iid": strconv.Itoa(number)})
	if err != nil {
		return err
	}
	var d struct {
		Project *struct {
			MergeRequest json.RawMessage `json:"mergeRequest"`
		} `json:"project"`
	}
	if err := json.Unmarshal(res.Data, &d); err != nil {
		return fmt.Errorf("reading GitLab's GraphQL answer: %w", err)
	}
	if d.Project == nil || len(d.Project.MergeRequest) == 0 || string(d.Project.MergeRequest) == "null" {
		if len(res.Errors) > 0 {
			return fmt.Errorf("GitLab's GraphQL API: %s", res.Errors[0].Message)
		}
		return errors.New("GitLab no longer has the merge request")
	}
	if err := json.Unmarshal(d.Project.MergeRequest, out); err != nil {
		return fmt.Errorf("reading GitLab's GraphQL answer: %w", err)
	}
	return nil
}

// ApprovalRules implements provider.ApprovalRuleReader with one REST
// request. GitLab Free has no approval rules and answers 404.
func (c *Client) ApprovalRules(ctx context.Context, repo domain.RepoRef, pr domain.PullRequest) (domain.ApprovalRules, error) {
	out := domain.ApprovalRules{Rules: []domain.ApprovalRule{}, Conditions: []domain.ApprovalCondition{}}
	var state *gl.MergeRequestApprovalState
	err := c.call(ctx, func(opts []gl.RequestOptionFunc) (resp *gl.Response, err error) {
		state, resp, err = c.api.MergeRequestApprovals.GetApprovalState(repo.FullPath, int64(pr.Number), opts...)
		return resp, err
	})
	if notFound(err) {
		return out, nil
	}
	if err != nil {
		return out, fmt.Errorf("reading the approval rules: %w", err)
	}
	for _, r := range state.Rules {
		rule := domain.ApprovalRule{Name: r.Name, Required: int(r.ApprovalsRequired), Met: r.Approved,
			ApprovedBy: logins(r.ApprovedBy), Eligible: []string{}}
		if r.RuleType == "any_approver" {
			rule.Name = "Anyone who may approve"
		} else {
			rule.Eligible = logins(r.EligibleApprovers)
		}
		out.Rules = append(out.Rules, rule)
	}
	return out, nil
}

func logins(users []*gl.BasicUser) []string {
	out := make([]string, 0, len(users))
	for _, u := range users {
		out = append(out, u.Username)
	}
	return out
}

const checksFields = `headPipeline { path status startedAt finishedAt
    jobs(first: 100, retried: false) { pageInfo { hasNextPage } nodes {
      name status allowFailure webPath startedAt finishedAt stage { name } downstreamPipeline { path } } } }`

// Checks implements provider.CheckReader with the head pipeline, the one the
// check status comes from. A job that triggers another pipeline links to it.
func (c *Client) Checks(ctx context.Context, repo domain.RepoRef, pr domain.PullRequest) (domain.CheckRuns, error) {
	out := domain.CheckRuns{Runs: []domain.CheckRun{}}
	var d struct {
		HeadPipeline *struct {
			Path       string     `json:"path"`
			Status     string     `json:"status"`
			StartedAt  *time.Time `json:"startedAt"`
			FinishedAt *time.Time `json:"finishedAt"`
			Jobs       struct {
				PageInfo pageInfo `json:"pageInfo"`
				Nodes    []struct {
					Name         string     `json:"name"`
					Status       string     `json:"status"`
					AllowFailure bool       `json:"allowFailure"`
					WebPath      string     `json:"webPath"`
					StartedAt    *time.Time `json:"startedAt"`
					FinishedAt   *time.Time `json:"finishedAt"`
					Stage        *struct {
						Name string `json:"name"`
					} `json:"stage"`
					DownstreamPipeline *struct {
						Path string `json:"path"`
					} `json:"downstreamPipeline"`
				} `json:"nodes"`
			} `json:"jobs"`
		} `json:"headPipeline"`
	}
	if err := c.mergeRequest(ctx, "Checks", repo, pr.Number, checksFields, &d); err != nil {
		return out, err
	}
	p := d.HeadPipeline
	if p == nil {
		return out, nil
	}
	run := domain.CheckRun{Name: "Pipeline", URL: c.webURL(p.Path), State: jobState(p.Status), StartedAt: p.StartedAt, FinishedAt: p.FinishedAt, Jobs: []domain.Job{}}
	for _, j := range p.Jobs.Nodes {
		job := domain.Job{Name: j.Name, URL: c.webURL(j.WebPath), State: jobState(j.Status), StartedAt: j.StartedAt, FinishedAt: j.FinishedAt, MayFail: j.AllowFailure}
		if j.Stage != nil {
			job.Stage = j.Stage.Name
		}
		if j.DownstreamPipeline != nil {
			job.URL = c.webURL(j.DownstreamPipeline.Path)
		}
		run.Jobs = append(run.Jobs, job)
	}
	slices.Reverse(run.Jobs) // GitLab lists the last stage first.
	out.Runs, out.Truncated = append(out.Runs, run), p.Jobs.PageInfo.HasNextPage
	return out, nil
}

// jobState is the state of a pipeline or job.
func jobState(s string) domain.JobState {
	switch s {
	case "SUCCESS":
		return domain.JobSucceeded
	case "FAILED":
		return domain.JobFailed
	case "RUNNING":
		return domain.JobRunning
	case "CANCELED", "CANCELING":
		return domain.JobCanceled
	case "SKIPPED":
		return domain.JobSkipped
	case "MANUAL":
		return domain.JobManual
	default:
		// CREATED, WAITING_FOR_RESOURCE, PREPARING, WAITING_FOR_CALLBACK,
		// PENDING and SCHEDULED.
		return domain.JobPending
	}
}
