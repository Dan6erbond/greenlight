package github

import (
	"context"

	"github.com/Dan6erbond/greenlight/internal/domain"
	"github.com/Dan6erbond/greenlight/internal/provider"
)

var _ provider.RangeReader = (*Client)(nil)

// FilesSinceReview implements provider.RangeReader with the comparison the
// sync already made for the count of lines since the review, so it costs one
// REST request that GitHub usually answers with a free 304.
func (c *Client) FilesSinceReview(ctx context.Context, repo domain.RepoRef, pr domain.PullRequest) (domain.FileRange, error) {
	if !provider.Comparable(pr) {
		return domain.FileRange{}, provider.ErrNotComparable
	}
	return c.filesSince(ctx, repo, pr.LastReview.CommitSHA, pr.HeadSHA, pr.Files)
}
