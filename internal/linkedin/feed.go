package linkedin

import (
	"context"
	"fmt"
)

// ValidFeedSort reports whether sort is a supported feed ordering option.
func ValidFeedSort(sort string) bool {
	return sort == "" || sort == "top" || sort == "recent"
}

// Feed reads cards from the signed-in user's LinkedIn feed. A limit of 0 reads
// the initially rendered batch without scrolling; a positive limit up to
// MaxFeedLimit enables bounded scrolling and loading.
func (c *Client) Feed(ctx context.Context, limit int) (FeedResults, error) {
	return c.FeedWithOptions(ctx, limit, "")
}

// FeedWithOptions reads cards from the signed-in user's LinkedIn feed with an
// optional sort order ("top" or "recent").
func (c *Client) FeedWithOptions(ctx context.Context, limit int, sort string) (FeedResults, error) {
	if limit < 0 || limit > MaxFeedLimit {
		return FeedResults{}, fmt.Errorf("%w: feed limit must be between 0 and %d", ErrInvalidInput, MaxFeedLimit)
	}
	if !ValidFeedSort(sort) {
		return FeedResults{}, fmt.Errorf("%w: feed sort must be top or recent", ErrInvalidInput)
	}
	if err := c.ensureReady(); err != nil {
		return FeedResults{}, err
	}
	inv, err := c.scripts.Feed(limit)
	if err != nil {
		return FeedResults{}, err
	}
	path := "/feed/foryou/"
	if sort == "recent" {
		path = "/feed/?sortOrder=chronological"
	}
	return readWireDomain(ctx, c, false, "feed", path, inv.Expression, func(wire wireFeedResults) (FeedResults, error) {
		return wire.toDomain(limit)
	})
}
