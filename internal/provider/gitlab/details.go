package gitlab

import (
	"context"

	"github.com/Dan6erbond/greenlight/internal/domain"
	"github.com/Dan6erbond/greenlight/internal/provider"
)

var _ provider.RangeReader = (*Client)(nil)

// FilesSinceReview implements provider.RangeReader with the comparison the
// sync makes for the count of lines since the review: one REST request.
func (c *Client) FilesSinceReview(ctx context.Context, repo domain.RepoRef, pr domain.PullRequest) (domain.FileRange, error) {
	if !provider.Comparable(pr) {
		return domain.FileRange{}, provider.ErrNotComparable
	}
	r, _, err := c.compare(ctx, repo.FullPath, pr.LastReview.CommitSHA, pr.HeadSHA, pr.Files)
	return r, err
}
