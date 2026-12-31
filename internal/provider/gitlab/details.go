package gitlab

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"

	gl "gitlab.com/gitlab-org/api/client-go"

	"github.com/Dan6erbond/greenlight/internal/domain"
	"github.com/Dan6erbond/greenlight/internal/provider"
)

var (
	_ provider.RangeReader        = (*Client)(nil)
	_ provider.ApprovalRuleReader = (*Client)(nil)
	_ provider.CheckReader        = (*Client)(nil)
	_ provider.DiscussionReader   = (*Client)(nil)
	_ provider.CardReader         = (*Client)(nil)
	_ provider.ActivityReader     = (*Client)(nil)
)

// FilesSinceReview implements provider.RangeReader with the changes the sync
// found, without a request. A snapshot without them (their comparison failed,
// or an older build saved it) has them read now.
func (c *Client) FilesSinceReview(ctx context.Context, repo domain.RepoRef, pr domain.PullRequest) (domain.FileRange, error) {
	if !provider.Comparable(pr) {
		return domain.FileRange{}, provider.ErrNotComparable
	}
	if pr.ChangesSinceReview != nil {
		return *pr.ChangesSinceReview, nil
	}
	versions, err := c.diffVersions(ctx, repo, pr.Number)
	if err != nil {
		return domain.FileRange{}, fmt.Errorf("reading the diff versions: %w", err)
	}
	version := func(head string) *gl.MergeRequestDiffVersion {
		i := slices.IndexFunc(versions, func(v *gl.MergeRequestDiffVersion) bool { return v.HeadCommitSHA == head })
		if i < 0 {
			return nil
		}
		return versions[i]
	}
	reviewed, latest := version(pr.LastReview.CommitSHA), version(pr.HeadSHA)
	if reviewed == nil || latest == nil {
		return domain.FileRange{}, provider.ErrNotComparable
	}
	return c.changesSince(ctx, repo.FullPath, pr.Number, reviewed, latest, pr.Files)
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

// Discussions implements provider.DiscussionReader: one query per 100
// discussions. GitLab counts every comment and system note outside a thread
// as a discussion too, so a busy merge request takes a few.
func (c *Client) Discussions(ctx context.Context, repo domain.RepoRef, pr domain.PullRequest) ([]domain.Discussion, error) {
	out := []domain.Discussion{}
	for after := "null"; ; {
		var d struct {
			Discussions struct {
				PageInfo pageInfo `json:"pageInfo"`
				Nodes    []struct {
					ID         string `json:"id"`
					Resolvable bool   `json:"resolvable"`
					Resolved   bool   `json:"resolved"`
					Notes      struct {
						PageInfo pageInfo `json:"pageInfo"`
						Nodes    []struct {
							System    bool      `json:"system"`
							BodyHTML  string    `json:"bodyHtml"`
							URL       string    `json:"url"`
							CreatedAt time.Time `json:"createdAt"`
							Author    *user     `json:"author"`
							Position  *struct {
								FilePath string `json:"filePath"`
								NewLine  int    `json:"newLine"`
								OldLine  int    `json:"oldLine"`
							} `json:"position"`
						} `json:"nodes"`
					} `json:"notes"`
				} `json:"nodes"`
			} `json:"discussions"`
		}
		err := c.mergeRequest(ctx, "Discussions", repo, pr.Number, "discussions(first: 100, after: "+after+`) { pageInfo { hasNextPage endCursor } nodes {
    id resolvable resolved
    notes(first: 100) { pageInfo { hasNextPage } nodes { system bodyHtml url createdAt author { username } position { filePath newLine oldLine } } } } }`, &d)
		if err != nil {
			return nil, err
		}
		for _, t := range d.Discussions.Nodes {
			if !t.Resolvable {
				continue
			}
			th := domain.Discussion{ID: t.ID, Resolved: t.Resolved, Truncated: t.Notes.PageInfo.HasNextPage}
			for _, n := range t.Notes.Nodes {
				if n.System {
					continue
				}
				if len(th.Comments) == 0 {
					th.URL = n.URL
					if p := n.Position; p != nil {
						th.Path, th.Line = p.FilePath, cmp.Or(p.NewLine, p.OldLine)
					}
				}
				th.Comments = append(th.Comments, domain.Comment{Author: username(n.Author), URL: n.URL, CreatedAt: n.CreatedAt, HTML: n.BodyHTML})
			}
			if len(th.Comments) > 0 {
				out = append(out, th)
			}
		}
		if !d.Discussions.PageInfo.HasNextPage {
			return out, nil
		}
		after = strconv.Quote(d.Discussions.PageInfo.EndCursor)
	}
}

// Author implements provider.CardReader.
func (c *Client) Author(ctx context.Context, repo domain.RepoRef, pr domain.PullRequest) (domain.Person, error) {
	var d struct {
		Author *struct {
			Name      string `json:"name"`
			AvatarURL string `json:"avatarUrl"`
		} `json:"author"`
	}
	err := c.mergeRequest(ctx, "Author", repo, pr.Number, "author { name avatarUrl }", &d)
	if err != nil || d.Author == nil {
		return domain.Person{}, err
	}
	p := domain.Person{Name: d.Author.Name, AvatarURL: d.Author.AvatarURL}
	if strings.HasPrefix(p.AvatarURL, "/") { // an uploaded avatar
		p.AvatarURL = c.webURL(p.AvatarURL)
	}
	return p, nil
}

// RepoInfo implements provider.CardReader.
func (c *Client) RepoInfo(ctx context.Context, repo domain.RepoRef, pr domain.PullRequest) (domain.RepoInfo, error) {
	var d struct {
		TargetProject struct {
			Description string `json:"description"`
			Repository  struct {
				RootRef string `json:"rootRef"`
			} `json:"repository"`
		} `json:"targetProject"`
	}
	err := c.mergeRequest(ctx, "RepoInfo", repo, pr.Number, "targetProject { description repository { rootRef } }", &d)
	return domain.RepoInfo{Description: d.TargetProject.Description, DefaultBranch: d.TargetProject.Repository.RootRef}, err
}

type gqlCommit struct {
	SHA          string    `json:"sha"`
	Title        string    `json:"title"`
	AuthoredDate time.Time `json:"authoredDate"`
	AuthorName   string    `json:"authorName"`
	Author       *user     `json:"author"`
}

func (g *gqlCommit) toCommit() *domain.Commit {
	if g == nil {
		return nil
	}
	return &domain.Commit{SHA: g.SHA, Title: g.Title, Author: cmp.Or(username(g.Author), g.AuthorName), At: g.AuthoredDate}
}

const commitFields = "sha title authoredDate authorName author { username }"

// Branches implements provider.CardReader. The sync counts the commits
// behind only for the account's own merge requests, so this counts them with
// a second request.
func (c *Client) Branches(ctx context.Context, repo domain.RepoRef, pr domain.PullRequest) (domain.BranchInfo, error) {
	var d struct {
		CommitCount int `json:"commitCount"`
		Commits     struct {
			Nodes []*gqlCommit `json:"nodes"`
		} `json:"commits"`
		TargetProject struct {
			Repository struct {
				LastCommit *gqlCommit `json:"lastCommit"`
			} `json:"repository"`
		} `json:"targetProject"`
	}
	err := c.mergeRequest(ctx, "Branches", repo, pr.Number, "commitCount commits(first: 1) { nodes { "+commitFields+" } } targetProject { repository { lastCommit(ref: "+
		strconv.Quote(pr.BaseBranch)+") { "+commitFields+" } } }", &d)
	if err != nil {
		return domain.BranchInfo{}, err
	}
	behind, err := c.divergedCount(ctx, repo.FullPath, pr.Number)
	if err != nil {
		return domain.BranchInfo{}, fmt.Errorf("counting the commits behind: %w", err)
	}
	out := domain.BranchInfo{Ahead: d.CommitCount, Behind: behind, Base: d.TargetProject.Repository.LastCommit.toCommit()}
	if n := d.Commits.Nodes; len(n) > 0 {
		out.Head = n[0].toCommit()
	}
	return out, nil
}

// activityKinds are the system notes Activity shows, by their action.
var activityKinds = map[string]domain.ActivityKind{
	"commit":            domain.ActivityPushed,
	"approved":          domain.ActivityApproved,
	"unapproved":        domain.ActivityUnapproved,
	"requested_changes": domain.ActivityChangesRequested,
	"reviewed":          domain.ActivityReviewed,
}

// Activity implements provider.ActivityReader with the latest 100 notes.
func (c *Client) Activity(ctx context.Context, repo domain.RepoRef, pr domain.PullRequest) (domain.Activity, error) {
	var d struct {
		Labels struct {
			Nodes []struct {
				Title string `json:"title"`
			} `json:"nodes"`
		} `json:"labels"`
		Milestone *struct {
			Title   string `json:"title"`
			WebPath string `json:"webPath"`
			DueDate string `json:"dueDate"`
		} `json:"milestone"`
		Notes struct {
			Nodes []gqlNote `json:"nodes"`
		} `json:"notes"`
	}
	err := c.mergeRequest(ctx, "Activity", repo, pr.Number, `labels(first: 50) { nodes { title } } milestone { title webPath dueDate }
    notes(last: 100) { nodes { system url createdAt author { username } systemNoteMetadata { action } } }`, &d)
	if err != nil {
		return domain.Activity{}, err
	}
	out := domain.Activity{Labels: []string{}}
	for _, l := range d.Labels.Nodes {
		out.Labels = append(out.Labels, l.Title)
	}
	if m := d.Milestone; m != nil {
		// GitLab sends the due date as a time at midnight.
		due, _, _ := strings.Cut(m.DueDate, "T")
		out.Milestone = &domain.Milestone{Title: m.Title, URL: c.webURL(m.WebPath), DueOn: due}
	}
	var events []domain.ActivityEvent
	for _, n := range d.Notes.Nodes {
		kind := domain.ActivityCommented
		if n.System {
			if n.SystemNoteMetadata == nil {
				continue
			}
			if kind = activityKinds[n.SystemNoteMetadata.Action]; kind == "" {
				continue
			}
		}
		events = append(events, domain.ActivityEvent{Kind: kind, Author: username(n.Author), At: parseTime(n.CreatedAt), URL: n.URL})
	}
	out.Events = domain.LatestActivity(events)
	return out, nil
}
