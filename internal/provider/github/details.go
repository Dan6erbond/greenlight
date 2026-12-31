package github

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strconv"
	"time"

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

// FilesSinceReview implements provider.RangeReader with the comparison the
// sync already made for the count of lines since the review, so it costs one
// REST request that GitHub usually answers with a free 304.
func (c *Client) FilesSinceReview(ctx context.Context, repo domain.RepoRef, pr domain.PullRequest) (domain.FileRange, error) {
	if !provider.Comparable(pr) {
		return domain.FileRange{}, provider.ErrNotComparable
	}
	return c.filesSince(ctx, repo, pr.LastReview.CommitSHA, pr.HeadSHA, pr.Files)
}

// pullRequest reads fields of one pull request into out: one GraphQL query,
// which costs one point at the sizes used here.
func (c *Client) pullRequest(ctx context.Context, name, id, fields string, out any) error {
	res, err := c.query(ctx, "query "+name+"($id: ID!) {\n  "+rateLimitField+"\n  node(id: $id) { ... on PullRequest { "+fields+" } }\n}\n", map[string]any{"id": id})
	if err != nil {
		return err
	}
	var d struct {
		Node json.RawMessage `json:"node"`
	}
	if err := json.Unmarshal(res.Data, &d); err != nil {
		return fmt.Errorf("reading GitHub's GraphQL answer: %w", err)
	}
	if len(d.Node) == 0 || string(d.Node) == "null" {
		if len(res.Errors) > 0 {
			return fmt.Errorf("GitHub's GraphQL API: %s", res.Errors[0].Message)
		}
		return errors.New("GitHub no longer has the pull request")
	}
	if err := json.Unmarshal(d.Node, out); err != nil {
		return fmt.Errorf("reading GitHub's GraphQL answer: %w", err)
	}
	return nil
}

// ApprovalRules implements provider.ApprovalRuleReader with the conditions of
// the base branch's rulesets and branch protection. GitHub has no named
// approval rules, and shows branch protection only to people who may push.
func (c *Client) ApprovalRules(ctx context.Context, _ domain.RepoRef, pr domain.PullRequest) (domain.ApprovalRules, error) {
	sc, err := c.schema(ctx)
	if err != nil {
		return domain.ApprovalRules{}, err
	}
	var d struct {
		BaseRef *struct {
			Rules struct {
				Nodes []struct {
					Parameters *struct {
						RequireCodeOwnerReview    bool `json:"requireCodeOwnerReview"`
						RequireLastPushApproval   bool `json:"requireLastPushApproval"`
						DismissStaleReviewsOnPush bool `json:"dismissStaleReviewsOnPush"`
					} `json:"parameters"`
				} `json:"nodes"`
			} `json:"rules"`
			BranchProtectionRule *struct {
				RequiresCodeOwnerReviews bool `json:"requiresCodeOwnerReviews"`
				RequireLastPushApproval  bool `json:"requireLastPushApproval"`
				DismissesStaleReviews    bool `json:"dismissesStaleReviews"`
			} `json:"branchProtectionRule"`
		} `json:"baseRef"`
	}
	rules := ""
	if sc.rules {
		rules = "rules(first: 100) { nodes { parameters { ... on PullRequestParameters { requireCodeOwnerReview requireLastPushApproval dismissStaleReviewsOnPush } } } } "
	}
	if err := c.pullRequest(ctx, "ApprovalRules", pr.ID,
		"baseRef { "+rules+"branchProtectionRule { requiresCodeOwnerReviews requireLastPushApproval dismissesStaleReviews } }", &d); err != nil {
		return domain.ApprovalRules{}, err
	}
	out := domain.ApprovalRules{Rules: []domain.ApprovalRule{}, Conditions: []domain.ApprovalCondition{}}
	if d.BaseRef == nil {
		return out, nil
	}
	var owners, lastPush, stale bool
	for _, r := range d.BaseRef.Rules.Nodes {
		if p := r.Parameters; p != nil {
			owners = owners || p.RequireCodeOwnerReview
			lastPush = lastPush || p.RequireLastPushApproval
			stale = stale || p.DismissStaleReviewsOnPush
		}
	}
	if p := d.BaseRef.BranchProtectionRule; p != nil {
		owners = owners || p.RequiresCodeOwnerReviews
		lastPush = lastPush || p.RequireLastPushApproval
		stale = stale || p.DismissesStaleReviews
	}
	for _, x := range []struct {
		on bool
		c  domain.ApprovalCondition
	}{{owners, domain.ApprovalCodeOwners}, {lastPush, domain.ApprovalLastPush}, {stale, domain.ApprovalStaleDismissed}} {
		if x.on {
			out.Conditions = append(out.Conditions, x.c)
		}
	}
	return out, nil
}

const checksFields = `statusCheckRollup { contexts(first: 100) { pageInfo { hasNextPage } nodes { __typename
    ... on CheckRun { name status conclusion startedAt completedAt detailsUrl url
      checkSuite { id status conclusion url app { name } workflowRun { url workflow { name } } } }
    ... on StatusContext { context description state targetUrl createdAt } } } }`

// Checks implements provider.CheckReader. Check runs are grouped by their
// check suite, which is the workflow run for GitHub Actions; statuses set
// through the older API follow in a group of their own.
func (c *Client) Checks(ctx context.Context, _ domain.RepoRef, pr domain.PullRequest) (domain.CheckRuns, error) {
	out := domain.CheckRuns{Runs: []domain.CheckRun{}}
	sc, err := c.schema(ctx)
	if err != nil {
		return out, err
	}
	if !sc.checks {
		return out, errors.New("this GitHub server does not list the checks of a pull request")
	}
	var d struct {
		StatusCheckRollup *struct {
			Contexts struct {
				PageInfo pageInfo `json:"pageInfo"`
				Nodes    []struct {
					Typename    string     `json:"__typename"`
					Name        string     `json:"name"`
					Status      string     `json:"status"`
					Conclusion  string     `json:"conclusion"`
					StartedAt   *time.Time `json:"startedAt"`
					CompletedAt *time.Time `json:"completedAt"`
					DetailsURL  string     `json:"detailsUrl"`
					URL         string     `json:"url"`
					CheckSuite  struct {
						ID         string `json:"id"`
						Status     string `json:"status"`
						Conclusion string `json:"conclusion"`
						URL        string `json:"url"`
						App        *struct {
							Name string `json:"name"`
						} `json:"app"`
						WorkflowRun *struct {
							URL      string `json:"url"`
							Workflow struct {
								Name string `json:"name"`
							} `json:"workflow"`
						} `json:"workflowRun"`
					} `json:"checkSuite"`
					Context     string `json:"context"`
					Description string `json:"description"`
					State       string `json:"state"`
					TargetURL   string `json:"targetUrl"`
				} `json:"nodes"`
			} `json:"contexts"`
		} `json:"statusCheckRollup"`
	}
	if err := c.pullRequest(ctx, "Checks", pr.ID, checksFields, &d); err != nil {
		return out, err
	}
	if d.StatusCheckRollup == nil {
		return out, nil
	}
	out.Truncated = d.StatusCheckRollup.Contexts.PageInfo.HasNextPage
	var statuses []domain.Job
	suites := map[string]int{}
	for _, n := range d.StatusCheckRollup.Contexts.Nodes {
		if n.Typename == "" { // null, for a check the token may not read
			out.Unreadable = true
			continue
		}
		if n.Typename == "StatusContext" {
			statuses = append(statuses, domain.Job{Name: n.Context, Description: n.Description, URL: n.TargetURL, State: statusState(n.State)})
			continue
		}
		i, ok := suites[n.CheckSuite.ID]
		if !ok {
			i = len(out.Runs)
			suites[n.CheckSuite.ID] = i
			run := domain.CheckRun{Name: "Checks", URL: n.CheckSuite.URL, State: jobState(n.CheckSuite.Status, n.CheckSuite.Conclusion)}
			if a := n.CheckSuite.App; a != nil {
				run.Name = a.Name
			}
			if w := n.CheckSuite.WorkflowRun; w != nil {
				run.Name, run.URL = w.Workflow.Name, w.URL
			}
			out.Runs = append(out.Runs, run)
		}
		job := domain.Job{Name: n.Name, URL: n.DetailsURL, State: jobState(n.Status, n.Conclusion), StartedAt: n.StartedAt, FinishedAt: n.CompletedAt}
		if job.URL == "" {
			job.URL = n.URL
		}
		out.Runs[i].Jobs = append(out.Runs[i].Jobs, job)
	}
	for i := range out.Runs {
		out.Runs[i].StartedAt, out.Runs[i].FinishedAt = span(out.Runs[i].Jobs)
	}
	if len(statuses) > 0 {
		out.Runs = append(out.Runs, domain.CheckRun{Name: "Other statuses", Jobs: statuses})
	}
	return out, nil
}

// span returns when the first job started and, once every job finished, when
// the last one did.
func span(jobs []domain.Job) (start, end *time.Time) {
	finished := true
	for _, j := range jobs {
		if j.StartedAt != nil && (start == nil || j.StartedAt.Before(*start)) {
			start = j.StartedAt
		}
		if j.FinishedAt == nil {
			finished = false
		} else if end == nil || j.FinishedAt.After(*end) {
			end = j.FinishedAt
		}
	}
	if !finished {
		end = nil
	}
	return start, end
}

// jobState is the state of a check run or check suite.
func jobState(status, conclusion string) domain.JobState {
	switch status {
	case "COMPLETED":
	case "IN_PROGRESS":
		return domain.JobRunning
	default: // QUEUED, PENDING, REQUESTED and WAITING
		return domain.JobPending
	}
	switch {
	case conclusion == "SUCCESS":
		return domain.JobSucceeded
	case conclusion == "CANCELLED":
		return domain.JobCanceled
	case slices.Contains(failedConclusions, conclusion):
		return domain.JobFailed
	case conclusion == "SKIPPED":
		return domain.JobSkipped
	default: // NEUTRAL and STALE
		return domain.JobNeutral
	}
}

func statusState(s string) domain.JobState {
	switch checkState(s) {
	case domain.ChecksPassing:
		return domain.JobSucceeded
	case domain.ChecksFailing:
		return domain.JobFailed
	default:
		return domain.JobPending
	}
}

// Discussions implements provider.DiscussionReader: one query per 100
// threads, each costing one point.
func (c *Client) Discussions(ctx context.Context, _ domain.RepoRef, pr domain.PullRequest) ([]domain.Discussion, error) {
	out := []domain.Discussion{}
	for after := "null"; ; {
		var d struct {
			ReviewThreads struct {
				PageInfo pageInfo `json:"pageInfo"`
				Nodes    []struct {
					ID           string `json:"id"`
					Path         string `json:"path"`
					Line         int    `json:"line"`
					OriginalLine int    `json:"originalLine"`
					IsOutdated   bool   `json:"isOutdated"`
					IsResolved   bool   `json:"isResolved"`
					Comments     struct {
						PageInfo pageInfo `json:"pageInfo"`
						Nodes    []struct {
							Author    *login    `json:"author"`
							URL       string    `json:"url"`
							CreatedAt time.Time `json:"createdAt"`
							BodyHTML  string    `json:"bodyHTML"`
						} `json:"nodes"`
					} `json:"comments"`
				} `json:"nodes"`
			} `json:"reviewThreads"`
		}
		err := c.pullRequest(ctx, "Discussions", pr.ID, "reviewThreads(first: 100, after: "+after+`) { pageInfo { hasNextPage endCursor } nodes {
    id path line originalLine isOutdated isResolved
    comments(first: 100) { pageInfo { hasNextPage } nodes { author { login } url createdAt bodyHTML } } } }`, &d)
		if err != nil {
			return nil, err
		}
		for _, t := range d.ReviewThreads.Nodes {
			if len(t.Comments.Nodes) == 0 {
				continue
			}
			th := domain.Discussion{ID: t.ID, URL: t.Comments.Nodes[0].URL, Path: t.Path, Line: t.Line, Resolved: t.IsResolved,
				Outdated: t.IsOutdated, Truncated: t.Comments.PageInfo.HasNextPage}
			if th.Line == 0 {
				th.Line = t.OriginalLine
			}
			for _, n := range t.Comments.Nodes {
				th.Comments = append(th.Comments, domain.Comment{Author: loginOf(n.Author), URL: n.URL, CreatedAt: n.CreatedAt, HTML: n.BodyHTML})
			}
			out = append(out, th)
		}
		if !d.ReviewThreads.PageInfo.HasNextPage {
			return out, nil
		}
		after = strconv.Quote(d.ReviewThreads.PageInfo.EndCursor)
	}
}

// Author implements provider.CardReader. It reads the author through the
// pull request, because a bot is not a user GitHub can look up by login.
func (c *Client) Author(ctx context.Context, _ domain.RepoRef, pr domain.PullRequest) (domain.Person, error) {
	var d struct {
		Author *struct {
			Name      string `json:"name"`
			AvatarURL string `json:"avatarUrl"`
		} `json:"author"`
	}
	err := c.pullRequest(ctx, "Author", pr.ID, "author { avatarUrl(size: 80) ... on User { name } }", &d)
	if err != nil || d.Author == nil {
		return domain.Person{}, err
	}
	return domain.Person{Name: d.Author.Name, AvatarURL: d.Author.AvatarURL}, nil
}

// RepoInfo implements provider.CardReader.
func (c *Client) RepoInfo(ctx context.Context, _ domain.RepoRef, pr domain.PullRequest) (domain.RepoInfo, error) {
	var d struct {
		BaseRepository struct {
			Description      string `json:"description"`
			DefaultBranchRef struct {
				Name string `json:"name"`
			} `json:"defaultBranchRef"`
		} `json:"baseRepository"`
	}
	err := c.pullRequest(ctx, "RepoInfo", pr.ID, "baseRepository { description defaultBranchRef { name } }", &d)
	return domain.RepoInfo{Description: d.BaseRepository.Description, DefaultBranch: d.BaseRepository.DefaultBranchRef.Name}, err
}

type gqlCommit struct {
	OID             string    `json:"oid"`
	MessageHeadline string    `json:"messageHeadline"`
	CommittedDate   time.Time `json:"committedDate"`
	Author          struct {
		Name string `json:"name"`
		User *login `json:"user"`
	} `json:"author"`
}

func (g gqlCommit) toCommit() *domain.Commit {
	return &domain.Commit{SHA: g.OID, Title: g.MessageHeadline, Author: cmp.Or(loginOf(g.Author.User), g.Author.Name), At: g.CommittedDate}
}

const commitFields = "oid messageHeadline committedDate author { name user { login } }"

// Branches implements provider.CardReader.
func (c *Client) Branches(ctx context.Context, _ domain.RepoRef, pr domain.PullRequest) (domain.BranchInfo, error) {
	var d struct {
		Commits struct {
			TotalCount int `json:"totalCount"`
			Nodes      []struct {
				Commit gqlCommit `json:"commit"`
			} `json:"nodes"`
		} `json:"commits"`
		BaseRef *struct {
			Target gqlCommit `json:"target"`
		} `json:"baseRef"`
	}
	err := c.pullRequest(ctx, "Branches", pr.ID, "commits(last: 1) { totalCount nodes { commit { "+commitFields+" } } } baseRef { target { ... on Commit { "+commitFields+" } } }", &d)
	if err != nil {
		return domain.BranchInfo{}, err
	}
	out := domain.BranchInfo{Ahead: d.Commits.TotalCount, Behind: pr.CommitsBehind}
	if n := d.Commits.Nodes; len(n) > 0 {
		out.Head = n[0].Commit.toCommit()
	}
	if d.BaseRef != nil {
		out.Base = d.BaseRef.Target.toCommit()
	}
	return out, nil
}

// Activity implements provider.ActivityReader.
func (c *Client) Activity(ctx context.Context, _ domain.RepoRef, pr domain.PullRequest) (domain.Activity, error) {
	var d struct {
		Labels struct {
			Nodes []struct {
				Name string `json:"name"`
			} `json:"nodes"`
		} `json:"labels"`
		Milestone *struct {
			Title string     `json:"title"`
			URL   string     `json:"url"`
			DueOn *time.Time `json:"dueOn"`
		} `json:"milestone"`
		TimelineItems struct {
			Nodes []struct {
				Typename    string     `json:"__typename"`
				URL         string     `json:"url"`
				Commit      gqlCommit  `json:"commit"`
				Actor       *login     `json:"actor"`
				Author      *login     `json:"author"`
				CreatedAt   time.Time  `json:"createdAt"`
				SubmittedAt *time.Time `json:"submittedAt"`
				State       string     `json:"state"`
			} `json:"nodes"`
		} `json:"timelineItems"`
	}
	err := c.pullRequest(ctx, "Activity", pr.ID, `labels(first: 50) { nodes { name } } milestone { title url dueOn }
    timelineItems(last: 50, itemTypes: [PULL_REQUEST_COMMIT, HEAD_REF_FORCE_PUSHED_EVENT, ISSUE_COMMENT, PULL_REQUEST_REVIEW]) { nodes { __typename
      ... on PullRequestCommit { url commit { `+commitFields+` } }
      ... on HeadRefForcePushedEvent { createdAt actor { login } }
      ... on IssueComment { url createdAt author { login } }
      ... on PullRequestReview { url submittedAt state author { login } } } }`, &d)
	if err != nil {
		return domain.Activity{}, err
	}
	out := domain.Activity{Labels: []string{}}
	for _, l := range d.Labels.Nodes {
		out.Labels = append(out.Labels, l.Name)
	}
	if m := d.Milestone; m != nil {
		out.Milestone = &domain.Milestone{Title: m.Title, URL: m.URL}
		if m.DueOn != nil {
			out.Milestone.DueOn = m.DueOn.Format(time.DateOnly)
		}
	}
	var events []domain.ActivityEvent
	for _, n := range d.TimelineItems.Nodes {
		e := domain.ActivityEvent{URL: n.URL, At: n.CreatedAt, Author: loginOf(n.Author)}
		switch n.Typename {
		case "PullRequestCommit":
			commit := n.Commit.toCommit()
			e.Kind, e.Author, e.At = domain.ActivityPushed, commit.Author, commit.At
		case "HeadRefForcePushedEvent":
			e.Kind, e.Author = domain.ActivityPushed, loginOf(n.Actor)
		case "IssueComment":
			e.Kind = domain.ActivityCommented
		case "PullRequestReview":
			if n.SubmittedAt == nil {
				continue // the account's own review that is not submitted yet
			}
			e.At = *n.SubmittedAt
			switch n.State {
			case "APPROVED":
				e.Kind = domain.ActivityApproved
			case "CHANGES_REQUESTED":
				e.Kind = domain.ActivityChangesRequested
			default:
				e.Kind = domain.ActivityReviewed
			}
		}
		events = append(events, e)
	}
	out.Events = domain.LatestActivity(events)
	return out, nil
}
