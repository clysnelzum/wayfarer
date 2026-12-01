package linkedin

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/url"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/clysnelzum/wayfarer/internal/linkedin/scripts"
)

const (
	scriptVerticalSearch scripts.ScriptID = "vertical_search"

	// MaxVerticalSearchQueryRunes is the maximum allowed query length for vertical search.
	MaxVerticalSearchQueryRunes = 200

	maxVerticalSearchResults = 100
)

// VerticalSearchItem represents one rendered search card from a LinkedIn vertical search page.
type VerticalSearchItem struct {
	ID             string `json:"id,omitempty"`
	Slug           string `json:"slug,omitempty"`
	EntityType     string `json:"entity_type,omitempty"`
	Title          string `json:"title,omitempty"`
	Subtitle       string `json:"subtitle,omitempty"`
	Summary        string `json:"summary,omitempty"`
	AuthorName     string `json:"author_name,omitempty"`
	AuthorURL      string `json:"author_url,omitempty"`
	Text           string `json:"text,omitempty"`
	PublishedLabel string `json:"published_label,omitempty"`
	URL            string `json:"url,omitempty"`
}

// VerticalSearchResults holds one paginated page of LinkedIn vertical search results.
type VerticalSearchResults struct {
	Vertical    string               `json:"vertical"`
	Query       string               `json:"query"`
	Page        int                  `json:"page"`
	URL         string               `json:"url"`
	Empty       bool                 `json:"empty"`
	HasNext     bool                 `json:"has_next"`
	HasPrevious bool                 `json:"has_previous"`
	Items       []VerticalSearchItem `json:"items"`
}

// PostSearchOptions configures a LinkedIn posts/content vertical search request.
type PostSearchOptions struct {
	Query      string
	Page       int
	Sort       string
	DatePosted string
}

type wireVerticalSearchResults struct {
	Vertical    string                    `json:"vertical"`
	Query       string                    `json:"query"`
	Page        int                       `json:"page"`
	URL         string                    `json:"url"`
	Empty       *bool                     `json:"empty"`
	HasNext     *bool                     `json:"has_next"`
	HasPrevious *bool                     `json:"has_previous"`
	Items       *[]wireVerticalSearchItem `json:"items"`
}

type wireVerticalSearchItem struct {
	ID             string `json:"id"`
	Slug           string `json:"slug"`
	EntityType     string `json:"entity_type"`
	Title          string `json:"title"`
	Subtitle       string `json:"subtitle"`
	Summary        string `json:"summary"`
	AuthorName     string `json:"author_name"`
	AuthorURL      string `json:"author_url"`
	Text           string `json:"text"`
	PublishedLabel string `json:"published_label"`
	URL            string `json:"url"`
}

// ValidVerticalSearchQuery reports whether query is a valid non-empty vertical search query (<= 200 characters).
func ValidVerticalSearchQuery(query string) bool {
	return utf8.ValidString(query) &&
		query != "" &&
		strings.TrimSpace(query) == query &&
		utf8.RuneCountInString(query) <= MaxVerticalSearchQueryRunes &&
		strings.IndexFunc(query, unicode.IsControl) == -1
}

// ValidPostSort reports whether sort is a supported post search sort option.
func ValidPostSort(sort string) bool {
	return sort == "" || sort == "relevance" || sort == "date"
}

// ValidPostDatePosted reports whether datePosted is a supported post search date filter.
func ValidPostDatePosted(datePosted string) bool {
	switch datePosted {
	case "", "past-24h", "past-week", "past-month":
		return true
	default:
		return false
	}
}

func normalizeVerticalSearchPage(page int) (int, bool) {
	if page == 0 {
		return 1, true
	}
	if page < 1 || page > MaxSearchPage {
		return 0, false
	}
	return page, true
}

// SearchPosts reads one page of LinkedIn posts/content search results.
func (c *Client) SearchPosts(ctx context.Context, opts PostSearchOptions) (VerticalSearchResults, error) {
	if !ValidPostSort(opts.Sort) {
		return VerticalSearchResults{}, fmt.Errorf("%w: invalid post search sort", ErrInvalidInput)
	}
	if !ValidPostDatePosted(opts.DatePosted) {
		return VerticalSearchResults{}, fmt.Errorf("%w: invalid post search date_posted filter", ErrInvalidInput)
	}
	page, ok := normalizeVerticalSearchPage(opts.Page)
	if !ValidVerticalSearchQuery(opts.Query) || !ok {
		return VerticalSearchResults{}, fmt.Errorf("%w: invalid posts search query or page", ErrInvalidInput)
	}
	values := url.Values{}
	values.Set("keywords", opts.Query)
	values.Set("page", strconv.Itoa(page))
	if opts.Sort == "date" {
		values.Set("sortBy", "date_posted")
	}
	if opts.DatePosted != "" {
		values.Set("datePosted", opts.DatePosted)
	}
	return c.searchVertical(ctx, "posts", opts.Query, page, "/search/results/content/?"+values.Encode())
}

// SearchSchools reads one page of LinkedIn schools search results.
func (c *Client) SearchSchools(ctx context.Context, query string, page int) (VerticalSearchResults, error) {
	return c.searchSimpleVertical(ctx, "schools", "schools", query, page)
}

// SearchGroups reads one page of LinkedIn groups search results.
func (c *Client) SearchGroups(ctx context.Context, query string, page int) (VerticalSearchResults, error) {
	return c.searchSimpleVertical(ctx, "groups", "groups", query, page)
}

// SearchEvents reads one page of LinkedIn events search results.
func (c *Client) SearchEvents(ctx context.Context, query string, page int) (VerticalSearchResults, error) {
	return c.searchSimpleVertical(ctx, "events", "events", query, page)
}

// SearchAll reads one page of LinkedIn combined ("all") search results.
func (c *Client) SearchAll(ctx context.Context, query string, page int) (VerticalSearchResults, error) {
	return c.searchSimpleVertical(ctx, "all", "all", query, page)
}

func (c *Client) searchSimpleVertical(ctx context.Context, vertical, routeSegment, query string, page int) (VerticalSearchResults, error) {
	normalizedPage, ok := normalizeVerticalSearchPage(page)
	if !ValidVerticalSearchQuery(query) || !ok {
		return VerticalSearchResults{}, fmt.Errorf("%w: invalid %s search query or page", ErrInvalidInput, vertical)
	}
	return c.searchVertical(ctx, vertical, query, normalizedPage, publicSearchPath(routeSegment, query, normalizedPage))
}

func (c *Client) searchVertical(ctx context.Context, vertical, query string, page int, path string) (VerticalSearchResults, error) {
	if err := c.ensureReady(); err != nil {
		return VerticalSearchResults{}, err
	}
	inv, err := c.scripts.Build(scriptVerticalSearch, map[string]string{"vertical": vertical})
	if err != nil {
		return VerticalSearchResults{}, err
	}
	op := vertical + "_search"
	body, err := c.readRaw(ctx, true, path, inv.Expression)
	if err != nil {
		return VerticalSearchResults{}, err
	}
	trimmed := bytes.TrimSpace(body)
	if len(trimmed) == 0 || bytes.Equal(trimmed, []byte("null")) {
		cerr := contractError(op, "empty or null browser payload", nil)
		c.logContractError(op, cerr)
		return VerticalSearchResults{}, cerr
	}
	var wire wireVerticalSearchResults
	decoder := json.NewDecoder(bytes.NewReader(trimmed))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&wire); err != nil {
		cerr := contractError(op, "decode strict browser JSON", err)
		c.logContractError(op, cerr)
		return VerticalSearchResults{}, cerr
	}
	if err := decoder.Decode(new(any)); err != io.EOF {
		cerr := contractError(op, "trailing browser JSON", err)
		c.logContractError(op, cerr)
		return VerticalSearchResults{}, cerr
	}
	out, err := wire.toDomain(op, vertical, query, page)
	if err != nil {
		c.logContractError(op, err)
		return VerticalSearchResults{}, err
	}
	return out, nil
}

func (w wireVerticalSearchResults) toDomain(op, vertical, query string, page int) (VerticalSearchResults, error) {
	if w.Vertical != vertical || w.Query != query || w.Page != page {
		return VerticalSearchResults{}, contractError(op, "upstream vertical, query, or page mismatch", nil)
	}
	if w.Items == nil || w.Empty == nil || w.HasNext == nil || w.HasPrevious == nil {
		return VerticalSearchResults{}, contractError(op, "missing items or search status", nil)
	}
	if len(*w.Items) > maxVerticalSearchResults {
		return VerticalSearchResults{}, contractError(op, "too many vertical search results", nil)
	}
	if *w.Empty != (len(*w.Items) == 0) {
		return VerticalSearchResults{}, contractError(op, "inconsistent empty vertical search state", nil)
	}
	if page == MaxSearchPage && *w.HasNext {
		return VerticalSearchResults{}, contractError(op, "vertical search cannot continue past maximum page", nil)
	}
	if page == 1 && *w.HasPrevious {
		return VerticalSearchResults{}, contractError(op, "page 1 cannot advertise previous page", nil)
	}
	pageURL := optionalHTTPURL(w.URL)
	if strings.TrimSpace(w.URL) != "" && pageURL == "" {
		return VerticalSearchResults{}, contractError(op, "invalid search page URL", nil)
	}

	items := make([]VerticalSearchItem, len(*w.Items))
	for i, raw := range *w.Items {
		item, err := raw.toDomain(op)
		if err != nil {
			return VerticalSearchResults{}, err
		}
		items[i] = item
	}
	return VerticalSearchResults{
		Vertical:    vertical,
		Query:       query,
		Page:        page,
		URL:         pageURL,
		Empty:       *w.Empty,
		HasNext:     *w.HasNext,
		HasPrevious: *w.HasPrevious,
		Items:       items,
	}, nil
}

func (raw wireVerticalSearchItem) toDomain(op string) (VerticalSearchItem, error) {
	itemURL := optionalHTTPURL(raw.URL)
	if strings.TrimSpace(raw.URL) != "" && itemURL == "" {
		return VerticalSearchItem{}, contractError(op, "invalid item url", nil)
	}
	authorURL := optionalHTTPURL(raw.AuthorURL)
	if strings.TrimSpace(raw.AuthorURL) != "" && authorURL == "" {
		return VerticalSearchItem{}, contractError(op, "invalid item author_url", nil)
	}
	slug := strings.TrimSpace(raw.Slug)
	if slug != "" && !ValidSlug(slug) {
		return VerticalSearchItem{}, contractError(op, "invalid item slug", nil)
	}

	item := VerticalSearchItem{
		ID:             strings.TrimSpace(raw.ID),
		Slug:           slug,
		EntityType:     strings.TrimSpace(raw.EntityType),
		Title:          strings.TrimSpace(raw.Title),
		Subtitle:       strings.TrimSpace(raw.Subtitle),
		Summary:        strings.TrimSpace(raw.Summary),
		AuthorName:     strings.TrimSpace(raw.AuthorName),
		AuthorURL:      authorURL,
		Text:           strings.TrimSpace(raw.Text),
		PublishedLabel: strings.TrimSpace(raw.PublishedLabel),
		URL:            itemURL,
	}
	for _, check := range []struct {
		name  string
		value string
		limit int
	}{
		{"id", item.ID, 500},
		{"entity_type", item.EntityType, 50},
		{"title", item.Title, 500},
		{"subtitle", item.Subtitle, 1000},
		{"summary", item.Summary, 4000},
		{"author_name", item.AuthorName, 500},
		{"text", item.Text, 25000},
		{"published_label", item.PublishedLabel, 200},
	} {
		if utf8.RuneCountInString(check.value) > check.limit {
			return VerticalSearchItem{}, contractError(op, check.name+" exceeds max length", nil)
		}
	}
	if item.Title == "" && item.Text == "" && item.URL == "" && item.ID == "" && item.Slug == "" && item.AuthorName == "" {
		return VerticalSearchItem{}, contractError(op, "empty vertical search item", nil)
	}
	return item, nil
}
