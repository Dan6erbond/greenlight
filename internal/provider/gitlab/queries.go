package gitlab

import (
	"encoding/json"
	"fmt"
	"strconv"
	"strings"
)

// Batch and page sizes. GitLab limits a GraphQL query's complexity (250 for
// a signed-in user by default) and scores a connection by its page size, not
// by the nodes it returns. Measured on GitLab 19.5: the listing of one
// project's open merge requests scores 63, plus 3 for the whole query, and
// one more branch head 3. The details of 10 merge requests with
// all their discussions and the heads of 10 target branches score 163.
const (
	listPage         = 100 // open merge requests per listing page
	listPages        = 10  // listing pages per project at most
	listBudget       = 245 // complexity budget of one listing query
	listCost         = 65  // estimated complexity of one project in the listing
	branchCost       = 3   // estimated complexity of one branch head
	maxBranches      = 5   // target branch heads tracked per project
	detailBatch      = 10  // merge requests per detail query
	discussionsPage  = 100 // the maximum GitLab allows
	maxExtraPages    = 20  // follow-up pages of discussions per merge request
	versionsPage     = 100
	diffsPage        = 100 // the maximum GitLab allows
	searchResults    = 30
	listingFragments = `fragment Listed on MergeRequest {
  id iid updatedAt diffHeadSha targetBranch detailedMergeStatus conflicts divergedFromTargetBranch
  resolvedDiscussionsCount
  headPipeline { status path }
  blockingMergeRequests { hiddenCount visibleMergeRequests { title webUrl state } }
}
`
)

// listProject is one project in a listing query: its path and the target
// branches whose heads to read.
type listProject struct {
	path     string
	branches []string
}

// listingQuery reads the open merge requests of several projects, with what
// changes without changing a merge request's updatedAt, plus the default
// branch (rootRef) with its head (lastCommit) and the heads of the given target branches, one alias per
// project (r0, r1, ...) with one alias per branch head (h0, h1, ...).
func listingQuery(projects []listProject) (string, map[string]any) {
	var b strings.Builder
	vars := map[string]any{}
	var decl []string
	for i, p := range projects {
		pv := "p" + strconv.Itoa(i)
		decl = append(decl, "$"+pv+": ID!")
		vars[pv] = p.path
		for j, br := range p.branches {
			bv := fmt.Sprintf("b%d_%d", i, j)
			decl = append(decl, "$"+bv+": String!")
			vars[bv] = br
		}
	}
	b.WriteString("query(" + strings.Join(decl, ", ") + ") {\n")
	for i, p := range projects {
		fmt.Fprintf(&b, "  r%d: project(fullPath: $p%d) {\n", i, i)
		fmt.Fprintf(&b, "    mergeRequests(state: opened, first: %d) { pageInfo { hasNextPage endCursor } nodes { ...Listed } }\n", listPage)
		b.WriteString("    repository { rootRef lastCommit { sha }")
		for j := range p.branches {
			fmt.Fprintf(&b, " h%d: lastCommit(ref: $b%d_%d) { sha }", j, i, j)
		}
		b.WriteString(" }\n")
		b.WriteString("  }\n")
	}
	b.WriteString("}\n")
	b.WriteString(listingFragments)
	return b.String(), vars
}

// listingPageQuery reads one more page of a project's open merge requests.
var listingPageQuery = `query($p: ID!, $after: String!) {
  project(fullPath: $p) {
    mergeRequests(state: opened, first: ` + strconv.Itoa(listPage) + `, after: $after) { pageInfo { hasNextPage endCursor } nodes { ...Listed } }
  }
}
` + listingFragments

const discussionsFragment = `fragment Discussions on DiscussionConnection {
  pageInfo { hasNextPage endCursor }
  nodes {
    id resolvable resolved
    notes(first: 100) {
      pageInfo { hasNextPage }
      nodes { author { username bot } createdAt url system systemNoteMetadata { action } position { diffRefs { headSha } } }
    }
  }
}
`

// detailQuery reads the details of up to detailBatch merge requests of one
// project, plus the heads of the given number of target branches ($b0,
// $b1, ...; aliases h0, h1, ...) that the listing did not read. The page
// size is the number of merge requests, because GitLab scores a connection
// by its page size.
func detailQuery(n, branches int) string {
	decl, heads := "", ""
	for j := range branches {
		decl += fmt.Sprintf(", $b%d: String!", j)
		heads += fmt.Sprintf(" h%d: lastCommit(ref: $b%d) { sha }", j, j)
	}
	if heads != "" {
		heads = "\n    repository {" + heads + " }"
	}
	return `query($p: ID!, $iids: [String!]` + decl + `) {
  project(fullPath: $p) {
    mergeRequests(iids: $iids, first: ` + strconv.Itoa(n) + `) { nodes { ...Detail } }` + heads + `
  }
}
fragment Detail on MergeRequest {
  id iid title webUrl draft createdAt updatedAt
  sourceBranch targetBranch diffHeadSha sourceProjectId targetProjectId
  author { username }
  assignees { nodes { username } }
  reviewers { nodes { username name mergeRequestInteraction { reviewState updatedAt } } }
  approved approvalsLeft approvalsRequired
  approvedBy { nodes { username name } }
  detailedMergeStatus conflicts divergedFromTargetBranch
  headPipeline { status path jobs(statuses: [FAILED], retried: false, first: 20) { nodes { webPath allowFailure } } }
  diffStats { path additions deletions }
  discussions(first: ` + strconv.Itoa(discussionsPage) + `) { ...Discussions }
}
` + discussionsFragment
}

// discussionsPageQuery reads one more page of a merge request's discussions.
var discussionsPageQuery = `query($p: ID!, $iid: String!, $after: String!) {
  project(fullPath: $p) {
    mergeRequest(iid: $iid) { discussions(first: ` + strconv.Itoa(discussionsPage) + `, after: $after) { ...Discussions } }
  }
}
` + discussionsFragment

// defaultHeadQuery reads the head commit of a project's default branch.
const defaultHeadQuery = `query($p: ID!) {
  project(fullPath: $p) { repository { lastCommit { sha } } }
}`

// The response shapes.

type pageInfo struct {
	HasNextPage bool   `json:"hasNextPage"`
	EndCursor   string `json:"endCursor"`
}

type user struct {
	Username string `json:"username"`
	Name     string `json:"name"`
	// Bot is only selected for note authors.
	Bot bool `json:"bot"`
}

type users struct {
	Nodes []user `json:"nodes"`
}

type pipeline struct {
	Status string `json:"status"`
	Path   string `json:"path"`
	Jobs   *struct {
		Nodes []job `json:"nodes"`
	} `json:"jobs"`
}

type job struct {
	WebPath      string `json:"webPath"`
	AllowFailure bool   `json:"allowFailure"`
}

// gqlListed is a merge request as the listing selects it.
type gqlListed struct {
	ID                       string    `json:"id"`
	IID                      string    `json:"iid"`
	UpdatedAt                string    `json:"updatedAt"`
	DiffHeadSha              string    `json:"diffHeadSha"`
	TargetBranch             string    `json:"targetBranch"`
	DetailedMergeStatus      string    `json:"detailedMergeStatus"`
	Conflicts                bool      `json:"conflicts"`
	DivergedFromTargetBranch bool      `json:"divergedFromTargetBranch"`
	ResolvedDiscussionsCount *int      `json:"resolvedDiscussionsCount"`
	HeadPipeline             *pipeline `json:"headPipeline"`
	BlockingMergeRequests    *struct {
		// HiddenCount leaves merged ones out; VisibleMergeRequests does not.
		HiddenCount          int `json:"hiddenCount"`
		VisibleMergeRequests []struct {
			Title  string `json:"title"`
			WebURL string `json:"webUrl"`
			State  string `json:"state"`
		} `json:"visibleMergeRequests"`
	} `json:"blockingMergeRequests"`
}

type mrConn[T any] struct {
	PageInfo pageInfo `json:"pageInfo"`
	Nodes    []T      `json:"nodes"`
}

// gqlListProject is one project alias of the listing query. Repository
// holds rootRef, the default branch, its head as lastCommit, and the branch
// heads by alias.
type gqlListProject struct {
	MergeRequests mrConn[gqlListed]          `json:"mergeRequests"`
	Repository    map[string]json.RawMessage `json:"repository"`
}

type gqlNote struct {
	Author             *user  `json:"author"`
	CreatedAt          string `json:"createdAt"`
	URL                string `json:"url"`
	System             bool   `json:"system"`
	SystemNoteMetadata *struct {
		Action string `json:"action"`
	} `json:"systemNoteMetadata"`
	// Position is set on a diff note: a comment on a line of a version.
	Position *struct {
		DiffRefs struct {
			HeadSha string `json:"headSha"`
		} `json:"diffRefs"`
	} `json:"position"`
}

type gqlDiscussion struct {
	ID         string `json:"id"`
	Resolvable bool   `json:"resolvable"`
	Resolved   bool   `json:"resolved"`
	Notes      struct {
		PageInfo pageInfo  `json:"pageInfo"`
		Nodes    []gqlNote `json:"nodes"`
	} `json:"notes"`
}

type discussionsConn struct {
	PageInfo pageInfo        `json:"pageInfo"`
	Nodes    []gqlDiscussion `json:"nodes"`
}

type gqlReviewer struct {
	Username                string `json:"username"`
	Name                    string `json:"name"`
	MergeRequestInteraction *struct {
		ReviewState string `json:"reviewState"`
		UpdatedAt   string `json:"updatedAt"`
	} `json:"mergeRequestInteraction"`
}

// gqlMR is a merge request as the detail query selects it.
type gqlMR struct {
	ID              string `json:"id"`
	IID             string `json:"iid"`
	Title           string `json:"title"`
	WebURL          string `json:"webUrl"`
	Draft           bool   `json:"draft"`
	CreatedAt       string `json:"createdAt"`
	UpdatedAt       string `json:"updatedAt"`
	SourceBranch    string `json:"sourceBranch"`
	TargetBranch    string `json:"targetBranch"`
	DiffHeadSha     string `json:"diffHeadSha"`
	SourceProjectID *int   `json:"sourceProjectId"`
	TargetProjectID *int   `json:"targetProjectId"`
	Author          *user  `json:"author"`
	Assignees       users  `json:"assignees"`
	Reviewers       struct {
		Nodes []gqlReviewer `json:"nodes"`
	} `json:"reviewers"`
	Approved                 bool             `json:"approved"`
	ApprovalsLeft            *int             `json:"approvalsLeft"`
	ApprovalsRequired        *int             `json:"approvalsRequired"`
	ApprovedBy               users            `json:"approvedBy"`
	DetailedMergeStatus      string           `json:"detailedMergeStatus"`
	Conflicts                bool             `json:"conflicts"`
	DivergedFromTargetBranch bool             `json:"divergedFromTargetBranch"`
	HeadPipeline             *pipeline        `json:"headPipeline"`
	DiffStats                []gqlDiffStat    `json:"diffStats"`
	Discussions              *discussionsConn `json:"discussions"`
}

type gqlDiffStat struct {
	Path      string `json:"path"`
	Additions int    `json:"additions"`
	Deletions int    `json:"deletions"`
}
