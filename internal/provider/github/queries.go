package github

import (
	"fmt"
	"strconv"
	"strings"
)

// Page sizes and batch sizes. GitHub charges one point per 100 connection
// requests a query may need and allows at most 500,000 nodes in one query;
// a detail batch of 20 pull requests stays below 10,000 nodes and costs
// about one point per pull request, mostly for the threads' comments.
const (
	detailBatch    = 20  // pull requests per detail query
	volatileBatch  = 50  // pull requests per volatile-fields query; 100 comparisons can time out
	viewedBatch    = 25  // pull requests per viewed-state query
	filesPage      = 100 // the maximum GitHub allows
	markBatch      = 20  // files marked as viewed per request; GitHub runs mutations one by one
	threadsPage    = 50
	listPages      = 10 // pages of 100 open pull requests per repo at most
	maxExtraPages  = 30 // follow-up pages of files or threads per pull request
	searchResults  = 30
	reviewersFirst = 30
)

// reviewFields selects what the reviewers list needs from a review.
const reviewFields = `state submittedAt author { login ... on User { name } }`

// prFragment selects everything the dashboards need from a pull request.
// $login is the account's login, for its own last review. Fields the
// server's schema lacks (see schema) are left out, among them the native
// stack fields, which only github.com and GitHub Enterprise Cloud with data
// residency know.
func prFragment(sc schema) string {
	opt := func(on bool, field string) string {
		if on {
			return field
		}
		return ""
	}
	return `fragment PR on PullRequest {
  id number title url isDraft createdAt updatedAt
  baseRefName headRefName headRefOid isCrossRepository
  author { login }
  viewerDidAuthor` + opt(sc.checksURL, `
  checksUrl`) + `
  mergeable
  reviewDecision
  assignees(first: 20) { nodes { login } }` + opt(sc.reviewRequest, `
  viewerLatestReviewRequest { id }`) + `
  reviewRequests(first: ` + strconv.Itoa(reviewersFirst) + `) { nodes { requestedReviewer { __typename ...Reviewer } } }
  timelineItems(last: 30, itemTypes: [REVIEW_REQUESTED_EVENT]) { nodes { ... on ReviewRequestedEvent { createdAt requestedReviewer { __typename ...Reviewer } } } }
  latestOpinionatedReviews(first: ` + strconv.Itoa(reviewersFirst) + `) { nodes { ` + reviewFields + ` } }
  approvals: latestOpinionatedReviews(first: ` + strconv.Itoa(reviewersFirst) + `, writersOnly: true) { nodes { state } }
  latestReviews(first: ` + strconv.Itoa(reviewersFirst) + `) { nodes { ` + reviewFields + ` } }
  viewerReviews: reviews(author: $login, last: 1, states: [APPROVED, CHANGES_REQUESTED, COMMENTED, DISMISSED]) { nodes { submittedAt commit { oid } } }
  files(first: ` + strconv.Itoa(filesPage) + `) { ...Files }
  reviewThreads(first: ` + strconv.Itoa(threadsPage) + `) { ...Threads }` + opt(sc.checks, `
  statusCheckRollup { state contexts(first: 100) { nodes { __typename
    ... on CheckRun { conclusion detailsUrl url }
    ... on StatusContext { state targetUrl } } } }`) + `
  baseRef {` + opt(sc.rules, `
    rules(first: 20) { nodes { type parameters { ... on PullRequestParameters { requiredApprovingReviewCount } } } }`) + `
    branchProtectionRule { requiredApprovingReviewCount }
  }` + opt(sc.stacks, stackFields) + `
}
fragment Reviewer on RequestedReviewer {
  ... on User { login name }` + opt(sc.botReviewer, `
  ... on Bot { login }`) + `
  ... on Mannequin { login }
  ... on Team { combinedSlug name }
}
` + filesFragment + threadsFragment
}

const stackFields = `
  stackEntry { position stack { id number baseRefName size } }`

const filesFragment = `fragment Files on PullRequestChangedFileConnection {
  pageInfo { hasNextPage endCursor }
  nodes { path additions deletions changeType viewerViewedState }
}
`

const threadsFragment = `fragment Threads on PullRequestReviewThreadConnection {
  pageInfo { hasNextPage endCursor }
  nodes {
    id isResolved
    first: comments(first: 1) { nodes { author { login } url createdAt } }
    last: comments(last: 1) { nodes { author { login } url createdAt } }
  }
}
`

// volatileFragment selects what changes without changing a pull request's
// updatedAt: its checks, whether it merges cleanly, and its stack, as far
// as the server's schema has them.
func volatileFragment(sc schema) string {
	extra := ""
	if sc.checks {
		extra += "\n  statusCheckRollup { state }"
	}
	if sc.stacks {
		extra += stackFields
	}
	return `fragment Volatile on PullRequest {
  id updatedAt headRefOid mergeable` + extra + `
}
`
}

// aliasedQuery builds a query with one aliased node per pull request:
// prefix+i: node(id: $iI) { ...frag  baseRef { compare(headRef: $hI) { behindBy } } }.
// Ref.compare takes the head commit as an argument per pull request, which
// is why these queries are built with aliases rather than nodes(ids:).
// extraVars declares more variables used by the fragments.
func aliasedQuery(prefix, frag string, n int, extraVars, fragments string) string {
	var b strings.Builder
	b.WriteString("query(")
	for i := range n {
		if i > 0 {
			b.WriteString(", ")
		}
		fmt.Fprintf(&b, "$i%d: ID!, $h%d: String!", i, i)
	}
	if extraVars != "" {
		b.WriteString(", " + extraVars)
	}
	b.WriteString(") {\n  " + rateLimitField + "\n")
	for i := range n {
		fmt.Fprintf(&b, "  %s%d: node(id: $i%d) { ...%s ... on PullRequest { baseRef { compare(headRef: $h%d) { behindBy } } } }\n",
			prefix, i, i, frag, i)
	}
	b.WriteString("}\n")
	b.WriteString(fragments)
	return b.String()
}

// pageQuery fetches one more page of a pull request's files or threads.
func pageQuery(field string, first int, frag, fragment string) string {
	return `query($id: ID!, $after: String!) {
  ` + rateLimitField + `
  node(id: $id) { ... on PullRequest { ` + field + `(first: ` + strconv.Itoa(first) + `, after: $after) { ...` + frag + ` } } }
}
` + fragment
}

// viewedQuery fetches the files with their viewed state of many pull
// requests at once.
var viewedQuery = `query($ids: [ID!]!) {
  ` + rateLimitField + `
  nodes(ids: $ids) { ... on PullRequest { id files(first: ` + strconv.Itoa(filesPage) + `) { ...Files } } }
}
` + filesFragment

// markViewedMutation marks n files as viewed, one alias per file (m0, m1,
// ...), each with its own pull request id ($i0) and path ($f0).
func markViewedMutation(n int) string {
	var decl []string
	var body strings.Builder
	for i := range n {
		decl = append(decl, fmt.Sprintf("$i%d: ID!, $f%d: String!", i, i))
		fmt.Fprintf(&body, "  m%d: markFileAsViewed(input: {pullRequestId: $i%d, path: $f%d}) { clientMutationId }\n", i, i, i)
	}
	return "mutation(" + strings.Join(decl, ", ") + ") {\n" + body.String() + "}\n"
}

// The response shapes.

type pageInfo struct {
	HasNextPage bool   `json:"hasNextPage"`
	EndCursor   string `json:"endCursor"`
}

type login struct {
	Login string `json:"login"`
}

type gqlFile struct {
	Path              string `json:"path"`
	Additions         int    `json:"additions"`
	Deletions         int    `json:"deletions"`
	ChangeType        string `json:"changeType"`
	ViewerViewedState string `json:"viewerViewedState"`
}

type filesConn struct {
	PageInfo pageInfo  `json:"pageInfo"`
	Nodes    []gqlFile `json:"nodes"`
}

type gqlComment struct {
	Author    *login `json:"author"`
	URL       string `json:"url"`
	CreatedAt string `json:"createdAt"`
}

type gqlThread struct {
	ID         string `json:"id"`
	IsResolved bool   `json:"isResolved"`
	First      struct {
		Nodes []gqlComment `json:"nodes"`
	} `json:"first"`
	Last struct {
		Nodes []gqlComment `json:"nodes"`
	} `json:"last"`
}

type threadsConn struct {
	PageInfo pageInfo    `json:"pageInfo"`
	Nodes    []gqlThread `json:"nodes"`
}

type gqlReviewer struct {
	Typename     string `json:"__typename"`
	Login        string `json:"login"`
	Name         string `json:"name"`
	CombinedSlug string `json:"combinedSlug"`
}

// key is the reviewer's login, or "org/team" for a team.
func (r gqlReviewer) key() string {
	if r.Typename == "Team" {
		return r.CombinedSlug
	}
	return r.Login
}

type gqlReview struct {
	State       string `json:"state"`
	SubmittedAt string `json:"submittedAt"`
	Author      *struct {
		Login string `json:"login"`
		Name  string `json:"name"`
	} `json:"author"`
}

type gqlStackEntry struct {
	Position int `json:"position"`
	Stack    struct {
		ID          string `json:"id"`
		Number      int    `json:"number"`
		BaseRefName string `json:"baseRefName"`
		Size        int    `json:"size"`
	} `json:"stack"`
}

type gqlBaseRef struct {
	Compare *struct {
		BehindBy int `json:"behindBy"`
	} `json:"compare"`
	Rules *struct {
		Nodes []struct {
			Type       string `json:"type"`
			Parameters *struct {
				RequiredApprovingReviewCount *int `json:"requiredApprovingReviewCount"`
			} `json:"parameters"`
		} `json:"nodes"`
	} `json:"rules"`
	BranchProtectionRule *struct {
		RequiredApprovingReviewCount *int `json:"requiredApprovingReviewCount"`
	} `json:"branchProtectionRule"`
}

type gqlRollup struct {
	State    string `json:"state"`
	Contexts *struct {
		Nodes []struct {
			Typename   string `json:"__typename"`
			Conclusion string `json:"conclusion"`
			DetailsURL string `json:"detailsUrl"`
			URL        string `json:"url"`
			State      string `json:"state"`
			TargetURL  string `json:"targetUrl"`
		} `json:"nodes"`
	} `json:"contexts"`
}

// gqlPR is a pull request as prFragment (or volatileFragment, which fills
// a subset) selects it, plus the aliased comparison.
type gqlPR struct {
	ID                        string                  `json:"id"`
	Number                    int                     `json:"number"`
	Title                     string                  `json:"title"`
	URL                       string                  `json:"url"`
	IsDraft                   bool                    `json:"isDraft"`
	CreatedAt                 string                  `json:"createdAt"`
	UpdatedAt                 string                  `json:"updatedAt"`
	BaseRefName               string                  `json:"baseRefName"`
	HeadRefName               string                  `json:"headRefName"`
	HeadRefOid                string                  `json:"headRefOid"`
	IsCrossRepository         bool                    `json:"isCrossRepository"`
	Author                    *login                  `json:"author"`
	ViewerDidAuthor           bool                    `json:"viewerDidAuthor"`
	ChecksURL                 string                  `json:"checksUrl"`
	Mergeable                 string                  `json:"mergeable"`
	ReviewDecision            *string                 `json:"reviewDecision"`
	Assignees                 struct{ Nodes []login } `json:"assignees"`
	ViewerLatestReviewRequest *struct {
		ID string `json:"id"`
	} `json:"viewerLatestReviewRequest"`
	ReviewRequests struct {
		Nodes []struct {
			RequestedReviewer *gqlReviewer `json:"requestedReviewer"`
		} `json:"nodes"`
	} `json:"reviewRequests"`
	TimelineItems struct {
		Nodes []struct {
			CreatedAt         string       `json:"createdAt"`
			RequestedReviewer *gqlReviewer `json:"requestedReviewer"`
		} `json:"nodes"`
	} `json:"timelineItems"`
	LatestOpinionatedReviews struct{ Nodes []gqlReview } `json:"latestOpinionatedReviews"`
	Approvals                struct{ Nodes []gqlReview } `json:"approvals"`
	LatestReviews            struct{ Nodes []gqlReview } `json:"latestReviews"`
	ViewerReviews            struct {
		Nodes []struct {
			SubmittedAt string `json:"submittedAt"`
			Commit      *struct {
				Oid string `json:"oid"`
			} `json:"commit"`
		} `json:"nodes"`
	} `json:"viewerReviews"`
	Files             *filesConn     `json:"files"`
	ReviewThreads     *threadsConn   `json:"reviewThreads"`
	StatusCheckRollup *gqlRollup     `json:"statusCheckRollup"`
	BaseRef           *gqlBaseRef    `json:"baseRef"`
	StackEntry        *gqlStackEntry `json:"stackEntry"`
}
