package linkedin

import (
	"context"
	"errors"
	"fmt"
	"regexp"
	"strings"
	"unicode/utf8"

	"github.com/clysnelzum/wayfarer/internal/linkedin/scripts"
)

// ErrPostNotFound indicates that LinkedIn reported the requested post as unavailable.
var ErrPostNotFound = errors.New("post not found")

const (
	scriptPostDetail  scripts.ScriptID = "post_detail"
	scriptEntityPosts scripts.ScriptID = "entity_posts"

	// DefaultPostCommentsLimit is the default maximum number of comments returned for a post.
	DefaultPostCommentsLimit = 20
	// MaxPostCommentsLimit is the maximum supported comments limit per post request.
	MaxPostCommentsLimit = 50
	// DefaultEntityPostsLimit is the default maximum number of posts returned for a profile or company.
	DefaultEntityPostsLimit = 10
	// MaxEntityPostsLimit is the maximum supported posts limit for profile or company timelines.
	MaxEntityPostsLimit = 30

	maxPostMediaURLs = 30
)

var (
	numericPostIDPattern = regexp.MustCompile(`^[0-9]{1,30}$`)
	postURNPattern       = regexp.MustCompile(`^urn:li:(?:activity|ugcPost|share):[A-Za-z0-9_-]{1,64}$`)
	postSlugPattern      = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9_-]{0,199}$`)
)

// ValidPostID reports whether id is a numeric activity ID, a LinkedIn post URN
// (urn:li:activity:..., urn:li:ugcPost:..., urn:li:share:...), or a safe post slug.
func ValidPostID(id string) bool {
	return numericPostIDPattern.MatchString(id) ||
		postURNPattern.MatchString(id) ||
		postSlugPattern.MatchString(id)
}

func postPath(id string) string {
	switch {
	case numericPostIDPattern.MatchString(id):
		return "/feed/update/urn:li:activity:" + id + "/"
	case postURNPattern.MatchString(id):
		return "/feed/update/" + id + "/"
	default:
		return "/posts/" + id + "/"
	}
}

// PostAuthor represents the author of a LinkedIn post.
type PostAuthor struct {
	Name       string `json:"name"`
	Headline   string `json:"headline,omitempty"`
	URL        string `json:"url,omitempty"`
	EntityType string `json:"entity_type,omitempty"`
}

// PostComment represents one comment rendered under a LinkedIn post.
type PostComment struct {
	ID             string `json:"id,omitempty"`
	AuthorName     string `json:"author_name,omitempty"`
	AuthorHeadline string `json:"author_headline,omitempty"`
	AuthorURL      string `json:"author_url,omitempty"`
	Text           string `json:"text"`
	PublishedLabel string `json:"published_label,omitempty"`
}

// PostDetail represents a rendered LinkedIn post and its initial comments.
type PostDetail struct {
	ID             string        `json:"id"`
	URN            string        `json:"urn,omitempty"`
	URL            string        `json:"url"`
	Author         *PostAuthor   `json:"author,omitempty"`
	Text           string        `json:"text,omitempty"`
	PublishedLabel string        `json:"published_label,omitempty"`
	ReactionsCount int           `json:"reactions_count,omitempty"`
	CommentsCount  int           `json:"comments_count,omitempty"`
	RepostsCount   int           `json:"reposts_count,omitempty"`
	MediaURLs      []string      `json:"media_urls,omitempty"`
	Comments       []PostComment `json:"comments,omitempty"`
}

// PostCommentsResult represents comments extracted from a LinkedIn post.
type PostCommentsResult struct {
	PostID   string        `json:"post_id"`
	PostURN  string        `json:"post_urn,omitempty"`
	URL      string        `json:"url"`
	Total    int           `json:"total,omitempty"`
	Comments []PostComment `json:"comments"`
}

// EntityPostItem represents a post card from a personal profile or company timeline.
type EntityPostItem struct {
	ID             string `json:"id"`
	URN            string `json:"urn,omitempty"`
	URL            string `json:"url,omitempty"`
	AuthorName     string `json:"author_name,omitempty"`
	AuthorURL      string `json:"author_url,omitempty"`
	Text           string `json:"text,omitempty"`
	PublishedLabel string `json:"published_label,omitempty"`
	ReactionsLabel string `json:"reactions_label,omitempty"`
	CommentsLabel  string `json:"comments_label,omitempty"`
}

// EntityPostsResult represents recent posts extracted from a profile or company page.
type EntityPostsResult struct {
	EntityType string           `json:"entity_type"`
	Slug       string           `json:"slug"`
	URL        string           `json:"url"`
	Empty      bool             `json:"empty,omitempty"`
	Items      []EntityPostItem `json:"items"`
}

type wirePostAuthor struct {
	Name       string `json:"name"`
	Headline   string `json:"headline"`
	URL        string `json:"url"`
	EntityType string `json:"entity_type"`
}

type wirePostComment struct {
	ID             string `json:"id"`
	AuthorName     string `json:"author_name"`
	AuthorHeadline string `json:"author_headline"`
	AuthorURL      string `json:"author_url"`
	Text           string `json:"text"`
	PublishedLabel string `json:"published_label"`
}

type wirePostDetailResponse struct {
	Found          *bool             `json:"found"`
	NotFound       bool              `json:"not_found"`
	ID             string            `json:"id"`
	URN            string            `json:"urn"`
	URL            string            `json:"url"`
	Author         *wirePostAuthor   `json:"author"`
	Text           string            `json:"text"`
	PublishedLabel string            `json:"published_label"`
	ReactionsCount int               `json:"reactions_count"`
	CommentsCount  int               `json:"comments_count"`
	RepostsCount   int               `json:"reposts_count"`
	MediaURLs      []string          `json:"media_urls"`
	Comments       []wirePostComment `json:"comments"`
}

type wireEntityPostItem struct {
	ID             string `json:"id"`
	URN            string `json:"urn"`
	URL            string `json:"url"`
	AuthorName     string `json:"author_name"`
	AuthorURL      string `json:"author_url"`
	Text           string `json:"text"`
	PublishedLabel string `json:"published_label"`
	ReactionsLabel string `json:"reactions_label"`
	CommentsLabel  string `json:"comments_label"`
}

type wireEntityPostsResponse struct {
	Found    *bool                `json:"found"`
	NotFound bool                 `json:"not_found"`
	Empty    bool                 `json:"empty"`
	URL      string               `json:"url"`
	Items    []wireEntityPostItem `json:"items"`
}

// Post reads a rendered LinkedIn post and up to the default number of comments.
func (c *Client) Post(ctx context.Context, id string) (PostDetail, error) {
	return c.fetchPostDetail(ctx, "post_detail", id, DefaultPostCommentsLimit)
}

// PostComments reads rendered comments for a LinkedIn post bounded to limit (default 20, max 50).
func (c *Client) PostComments(ctx context.Context, id string, limit int) (PostCommentsResult, error) {
	resolved, err := resolveLimit(limit, DefaultPostCommentsLimit, MaxPostCommentsLimit)
	if err != nil {
		return PostCommentsResult{}, err
	}
	detail, err := c.fetchPostDetail(ctx, "post_comments", id, resolved)
	if err != nil {
		return PostCommentsResult{}, err
	}
	comments := detail.Comments
	if comments == nil {
		comments = []PostComment{}
	}
	return PostCommentsResult{
		PostID:   detail.ID,
		PostURN:  detail.URN,
		URL:      detail.URL,
		Total:    detail.CommentsCount,
		Comments: comments,
	}, nil
}

// ProfilePosts reads recent posts from a personal LinkedIn profile's activity timeline.
func (c *Client) ProfilePosts(ctx context.Context, slug string, limit int) (EntityPostsResult, error) {
	if !ValidSlug(slug) {
		return EntityPostsResult{}, fmt.Errorf("%w: invalid profile slug", ErrInvalidInput)
	}
	path := "/in/" + slug + "/recent-activity/all/"
	return c.fetchEntityPosts(ctx, "profile_posts", "person", slug, path, limit, ErrProfileNotFound)
}

// CompanyPosts reads recent posts from a LinkedIn company's posts timeline.
func (c *Client) CompanyPosts(ctx context.Context, slug string, limit int) (EntityPostsResult, error) {
	if !ValidSlug(slug) {
		return EntityPostsResult{}, fmt.Errorf("%w: invalid company slug", ErrInvalidInput)
	}
	path := "/company/" + slug + "/posts/"
	return c.fetchEntityPosts(ctx, "company_posts", "company", slug, path, limit, ErrCompanyNotFound)
}

func resolveLimit(limit, def, max int) (int, error) {
	if limit == 0 {
		return def, nil
	}
	if limit < 0 || limit > max {
		return 0, fmt.Errorf("%w: limit must be between 1 and %d", ErrInvalidInput, max)
	}
	return limit, nil
}

func (c *Client) fetchPostDetail(ctx context.Context, op, id string, maxComments int) (PostDetail, error) {
	if !ValidPostID(id) {
		return PostDetail{}, fmt.Errorf("%w: invalid post id", ErrInvalidInput)
	}
	if err := c.ensureReady(); err != nil {
		return PostDetail{}, err
	}
	inv, err := c.scripts.Build(scriptPostDetail, map[string]int{"maxComments": maxComments})
	if err != nil {
		return PostDetail{}, err
	}
	path := postPath(id)
	return readWireDomain(ctx, c, true, op, path, inv.Expression, func(wire wirePostDetailResponse) (PostDetail, error) {
		return wire.toDomain(op, c.baseURL+path, maxComments)
	})
}

func (c *Client) fetchEntityPosts(ctx context.Context, op, entityType, slug, path string, limit int, notFoundErr error) (EntityPostsResult, error) {
	resolved, err := resolveLimit(limit, DefaultEntityPostsLimit, MaxEntityPostsLimit)
	if err != nil {
		return EntityPostsResult{}, err
	}
	if err := c.ensureReady(); err != nil {
		return EntityPostsResult{}, err
	}
	inv, err := c.scripts.Build(scriptEntityPosts, map[string]int{"limit": resolved})
	if err != nil {
		return EntityPostsResult{}, err
	}
	return readWireDomain(ctx, c, true, op, path, inv.Expression, func(wire wireEntityPostsResponse) (EntityPostsResult, error) {
		return wire.toDomain(op, entityType, slug, c.baseURL+path, resolved, notFoundErr)
	})
}

func (w wirePostDetailResponse) toDomain(op, fallbackURL string, maxComments int) (PostDetail, error) {
	if w.NotFound || (w.Found != nil && !*w.Found) {
		return PostDetail{}, ErrPostNotFound
	}
	if w.Found == nil || !*w.Found {
		return PostDetail{}, contractError(op, "missing found marker", nil)
	}

	id := strings.TrimSpace(w.ID)
	if id == "" || utf8.RuneCountInString(id) > 200 {
		return PostDetail{}, contractError(op, "invalid post id", nil)
	}
	urn, err := validateBoundedText(op, "urn", w.URN, 200)
	if err != nil {
		return PostDetail{}, err
	}

	pageURL := fallbackURL
	if strings.TrimSpace(w.URL) != "" {
		pageURL = optionalHTTPURL(w.URL)
		if pageURL == "" || len(pageURL) > 2048 {
			return PostDetail{}, contractError(op, "invalid post url", nil)
		}
	}

	var author *PostAuthor
	if w.Author != nil {
		name, err := validateBoundedText(op, "author.name", w.Author.Name, 300)
		if err != nil {
			return PostDetail{}, err
		}
		if name == "" {
			return PostDetail{}, contractError(op, "missing author name", nil)
		}
		headline, err := validateBoundedText(op, "author.headline", w.Author.Headline, 500)
		if err != nil {
			return PostDetail{}, err
		}
		authorURL, err := validateOptionalHTTPURL(op, "author.url", w.Author.URL)
		if err != nil {
			return PostDetail{}, err
		}
		entityType := strings.TrimSpace(w.Author.EntityType)
		if entityType != "" && entityType != "person" && entityType != "company" {
			return PostDetail{}, contractError(op, "invalid author entity_type", nil)
		}
		author = &PostAuthor{
			Name:       name,
			Headline:   headline,
			URL:        authorURL,
			EntityType: entityType,
		}
	}

	text, err := validateBoundedText(op, "text", w.Text, 50000)
	if err != nil {
		return PostDetail{}, err
	}
	if text == "" && author == nil {
		return PostDetail{}, contractError(op, "missing post text and author", nil)
	}
	publishedLabel, err := validateBoundedText(op, "published_label", w.PublishedLabel, 200)
	if err != nil {
		return PostDetail{}, err
	}
	if w.ReactionsCount < 0 || w.CommentsCount < 0 || w.RepostsCount < 0 {
		return PostDetail{}, contractError(op, "negative engagement count", nil)
	}

	if len(w.MediaURLs) > maxPostMediaURLs {
		return PostDetail{}, contractError(op, "media_urls exceeds max items", nil)
	}
	var mediaURLs []string
	if len(w.MediaURLs) > 0 {
		mediaURLs = make([]string, len(w.MediaURLs))
		for i, raw := range w.MediaURLs {
			u, ok := parseHTTPURL(strings.TrimSpace(raw))
			if !ok || u.Scheme != "https" || len(raw) > 2048 {
				return PostDetail{}, contractError(op, "invalid https media url", nil)
			}
			mediaURLs[i] = strings.TrimSpace(raw)
		}
	}

	if len(w.Comments) > maxComments {
		return PostDetail{}, contractError(op, "comments exceed maxComments", nil)
	}
	var comments []PostComment
	if len(w.Comments) > 0 {
		comments = make([]PostComment, len(w.Comments))
		for i, raw := range w.Comments {
			cID, err := validateBoundedText(op, "comment.id", raw.ID, 200)
			if err != nil {
				return PostDetail{}, err
			}
			cAuthor, err := validateBoundedText(op, "comment.author_name", raw.AuthorName, 300)
			if err != nil {
				return PostDetail{}, err
			}
			cHeadline, err := validateBoundedText(op, "comment.author_headline", raw.AuthorHeadline, 500)
			if err != nil {
				return PostDetail{}, err
			}
			cURL, err := validateOptionalHTTPURL(op, "comment.author_url", raw.AuthorURL)
			if err != nil {
				return PostDetail{}, err
			}
			cText, err := validateBoundedText(op, "comment.text", raw.Text, 10000)
			if err != nil {
				return PostDetail{}, err
			}
			cPublished, err := validateBoundedText(op, "comment.published_label", raw.PublishedLabel, 200)
			if err != nil {
				return PostDetail{}, err
			}
			if cText == "" && cAuthor == "" {
				return PostDetail{}, contractError(op, "empty comment entry", nil)
			}
			comments[i] = PostComment{
				ID:             cID,
				AuthorName:     cAuthor,
				AuthorHeadline: cHeadline,
				AuthorURL:      cURL,
				Text:           cText,
				PublishedLabel: cPublished,
			}
		}
	}

	return PostDetail{
		ID:             id,
		URN:            urn,
		URL:            pageURL,
		Author:         author,
		Text:           text,
		PublishedLabel: publishedLabel,
		ReactionsCount: w.ReactionsCount,
		CommentsCount:  w.CommentsCount,
		RepostsCount:   w.RepostsCount,
		MediaURLs:      mediaURLs,
		Comments:       comments,
	}, nil
}

func (w wireEntityPostsResponse) toDomain(op, entityType, slug, fallbackURL string, limit int, notFoundErr error) (EntityPostsResult, error) {
	if w.NotFound || (w.Found != nil && !*w.Found) {
		return EntityPostsResult{}, notFoundErr
	}
	if w.Found == nil || !*w.Found {
		return EntityPostsResult{}, contractError(op, "missing found marker", nil)
	}
	if !w.Empty && w.Items == nil {
		return EntityPostsResult{}, contractError(op, "missing items array", nil)
	}
	if w.Empty && len(w.Items) > 0 {
		return EntityPostsResult{}, contractError(op, "non-empty items in empty state", nil)
	}
	if len(w.Items) > limit {
		return EntityPostsResult{}, contractError(op, "items exceed requested limit", nil)
	}

	pageURL := fallbackURL
	if strings.TrimSpace(w.URL) != "" {
		pageURL = optionalHTTPURL(w.URL)
		if pageURL == "" || len(pageURL) > 2048 {
			return EntityPostsResult{}, contractError(op, "invalid entity posts url", nil)
		}
	}

	items := make([]EntityPostItem, len(w.Items))
	for i, raw := range w.Items {
		itemID, err := validateBoundedText(op, "item.id", raw.ID, 200)
		if err != nil {
			return EntityPostsResult{}, err
		}
		if itemID == "" {
			return EntityPostsResult{}, contractError(op, "missing post item id", nil)
		}
		itemURN, err := validateBoundedText(op, "item.urn", raw.URN, 200)
		if err != nil {
			return EntityPostsResult{}, err
		}
		itemURL, err := validateOptionalHTTPURL(op, "item.url", raw.URL)
		if err != nil {
			return EntityPostsResult{}, err
		}
		authorName, err := validateBoundedText(op, "item.author_name", raw.AuthorName, 300)
		if err != nil {
			return EntityPostsResult{}, err
		}
		authorURL, err := validateOptionalHTTPURL(op, "item.author_url", raw.AuthorURL)
		if err != nil {
			return EntityPostsResult{}, err
		}
		text, err := validateBoundedText(op, "item.text", raw.Text, 20000)
		if err != nil {
			return EntityPostsResult{}, err
		}
		if text == "" && authorName == "" {
			return EntityPostsResult{}, contractError(op, "empty post item", nil)
		}
		publishedLabel, err := validateBoundedText(op, "item.published_label", raw.PublishedLabel, 200)
		if err != nil {
			return EntityPostsResult{}, err
		}
		reactionsLabel, err := validateBoundedText(op, "item.reactions_label", raw.ReactionsLabel, 100)
		if err != nil {
			return EntityPostsResult{}, err
		}
		commentsLabel, err := validateBoundedText(op, "item.comments_label", raw.CommentsLabel, 100)
		if err != nil {
			return EntityPostsResult{}, err
		}
		items[i] = EntityPostItem{
			ID:             itemID,
			URN:            itemURN,
			URL:            itemURL,
			AuthorName:     authorName,
			AuthorURL:      authorURL,
			Text:           text,
			PublishedLabel: publishedLabel,
			ReactionsLabel: reactionsLabel,
			CommentsLabel:  commentsLabel,
		}
	}

	return EntityPostsResult{
		EntityType: entityType,
		Slug:       slug,
		URL:        pageURL,
		Empty:      w.Empty,
		Items:      items,
	}, nil
}

func validateBoundedText(op, field, raw string, maxRunes int) (string, error) {
	trimmed := strings.TrimSpace(raw)
	if utf8.RuneCountInString(trimmed) > maxRunes {
		return "", contractError(op, field+" exceeds max length", nil)
	}
	return trimmed, nil
}

func validateOptionalHTTPURL(op, field, raw string) (string, error) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return "", nil
	}
	validated := optionalHTTPURL(trimmed)
	if validated == "" || len(validated) > 2048 {
		return "", contractError(op, "invalid "+field, nil)
	}
	return validated, nil
}
