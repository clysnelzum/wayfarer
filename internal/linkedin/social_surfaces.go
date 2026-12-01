package linkedin

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/clysnelzum/wayfarer/internal/linkedin/scripts"
)

const (
	scriptNotifications scripts.ScriptID = "notifications"
	scriptNetwork       scripts.ScriptID = "network"
	scriptMessaging     scripts.ScriptID = "messaging"
	scriptSchool        scripts.ScriptID = "school"

	defaultSocialListLimit = 20
	// MaxSocialListLimit is the maximum number of items requested from social surface list endpoints.
	MaxSocialListLimit = 50
)

// ErrSchoolNotFound indicates that LinkedIn reported the school profile as unavailable.
var ErrSchoolNotFound = errors.New("school not found")

// NotificationItem represents a single rendered card from the LinkedIn notifications feed.
type NotificationItem struct {
	ID        string `json:"id"`
	Text      string `json:"text"`
	URL       string `json:"url,omitempty"`
	TimeLabel string `json:"time_label,omitempty"`
	Unread    bool   `json:"unread,omitempty"`
}

// NotificationsResult holds extracted notification cards or an observed empty state.
type NotificationsResult struct {
	Items []NotificationItem `json:"items"`
	Empty bool               `json:"empty,omitempty"`
}

// ConnectionItem represents one LinkedIn 1st-degree connection card.
type ConnectionItem struct {
	Slug           string `json:"slug"`
	Name           string `json:"name"`
	Headline       string `json:"headline,omitempty"`
	ConnectedLabel string `json:"connected_label,omitempty"`
	ProfileURL     string `json:"profile_url"`
}

// ConnectionsResult holds extracted connections or an observed empty state.
type ConnectionsResult struct {
	Items []ConnectionItem `json:"items"`
	Empty bool             `json:"empty,omitempty"`
}

// InvitationItem represents a pending received or sent LinkedIn network invitation.
type InvitationItem struct {
	ID         string `json:"id"`
	Slug       string `json:"slug,omitempty"`
	Name       string `json:"name"`
	Headline   string `json:"headline,omitempty"`
	Message    string `json:"message,omitempty"`
	SentLabel  string `json:"sent_label,omitempty"`
	ProfileURL string `json:"profile_url,omitempty"`
}

// InvitationsResult holds extracted invitations for a direction or an observed empty state.
type InvitationsResult struct {
	Direction string           `json:"direction"`
	Items     []InvitationItem `json:"items"`
	Empty     bool             `json:"empty,omitempty"`
}

// ConversationItem represents one conversation summary row in LinkedIn messaging.
type ConversationItem struct {
	ID             string `json:"id"`
	Participants   string `json:"participants"`
	TimestampLabel string `json:"timestamp_label,omitempty"`
	Snippet        string `json:"snippet,omitempty"`
	Unread         bool   `json:"unread,omitempty"`
}

// ConversationsResult holds extracted messaging conversations or an observed empty state.
type ConversationsResult struct {
	Items []ConversationItem `json:"items"`
	Empty bool               `json:"empty,omitempty"`
}

// School represents a LinkedIn school profile's About page details.
type School struct {
	Slug           string `json:"slug"`
	URL            string `json:"url"`
	Name           string `json:"name"`
	Tagline        string `json:"tagline,omitempty"`
	Website        string `json:"website,omitempty"`
	Industry       string `json:"industry,omitempty"`
	Size           string `json:"size,omitempty"`
	Headquarters   string `json:"headquarters,omitempty"`
	Founded        string `json:"founded,omitempty"`
	Specialties    string `json:"specialties,omitempty"`
	AlumniCount    *int64 `json:"alumni_count,omitempty"`
	FollowersLabel string `json:"followers_label,omitempty"`
	Description    string `json:"description,omitempty"`
	LogoURL        string `json:"logo_url,omitempty"`
}

type wireNotificationsResponse struct {
	Items *[]wireNotificationItem `json:"items"`
	Empty bool                    `json:"empty"`
}

type wireNotificationItem struct {
	ID        string `json:"id"`
	Text      string `json:"text"`
	URL       string `json:"url"`
	TimeLabel string `json:"time_label"`
	Unread    bool   `json:"unread"`
}

type wireConnectionsResponse struct {
	Items *[]wireConnectionItem `json:"items"`
	Empty bool                  `json:"empty"`
}

type wireConnectionItem struct {
	Slug           string `json:"slug"`
	Name           string `json:"name"`
	Headline       string `json:"headline"`
	ConnectedLabel string `json:"connected_label"`
	ProfileURL     string `json:"profile_url"`
}

type wireInvitationsResponse struct {
	Items *[]wireInvitationItem `json:"items"`
	Empty bool                  `json:"empty"`
}

type wireInvitationItem struct {
	ID         string `json:"id"`
	Slug       string `json:"slug"`
	Name       string `json:"name"`
	Headline   string `json:"headline"`
	Message    string `json:"message"`
	SentLabel  string `json:"sent_label"`
	ProfileURL string `json:"profile_url"`
}

type wireConversationsResponse struct {
	Items *[]wireConversationItem `json:"items"`
	Empty bool                    `json:"empty"`
}

type wireConversationItem struct {
	ID             string `json:"id"`
	Participants   string `json:"participants"`
	TimestampLabel string `json:"timestamp_label"`
	Snippet        string `json:"snippet"`
	Unread         bool   `json:"unread"`
}

type wireSchoolResponse struct {
	Found          *bool  `json:"found"`
	NotFound       bool   `json:"not_found"`
	Slug           string `json:"slug"`
	URL            string `json:"url"`
	Name           string `json:"name"`
	Tagline        string `json:"tagline"`
	Website        string `json:"website"`
	Industry       string `json:"industry"`
	Size           string `json:"size"`
	Headquarters   string `json:"headquarters"`
	Founded        string `json:"founded"`
	Specialties    string `json:"specialties"`
	AlumniCount    *int64 `json:"alumni_count"`
	FollowersLabel string `json:"followers_label"`
	Description    string `json:"description"`
	LogoURL        string `json:"logo_url"`
}

// Notifications reads rendered notification cards for the signed-in LinkedIn user.
func (c *Client) Notifications(ctx context.Context, limit int) (NotificationsResult, error) {
	effectiveLimit, err := resolveSocialListLimit(limit)
	if err != nil {
		return NotificationsResult{}, err
	}
	if err := c.ensureReady(); err != nil {
		return NotificationsResult{}, err
	}
	inv, err := c.scripts.Build(scriptNotifications, map[string]any{"limit": effectiveLimit})
	if err != nil {
		return NotificationsResult{}, err
	}
	return readWireDomain(ctx, c, true, "notifications", "/notifications/", inv.Expression, func(w wireNotificationsResponse) (NotificationsResult, error) {
		return w.toDomain(effectiveLimit)
	})
}

// Connections reads the signed-in LinkedIn user's connections list.
func (c *Client) Connections(ctx context.Context, limit int) (ConnectionsResult, error) {
	effectiveLimit, err := resolveSocialListLimit(limit)
	if err != nil {
		return ConnectionsResult{}, err
	}
	if err := c.ensureReady(); err != nil {
		return ConnectionsResult{}, err
	}
	inv, err := c.scripts.Build(scriptNetwork, map[string]any{"mode": "connections", "limit": effectiveLimit})
	if err != nil {
		return ConnectionsResult{}, err
	}
	return readWireDomain(ctx, c, true, "connections", "/mynetwork/invite-connect/connections/", inv.Expression, func(w wireConnectionsResponse) (ConnectionsResult, error) {
		return w.toDomain(effectiveLimit)
	})
}

// Invitations reads pending received or sent LinkedIn network invitations.
func (c *Client) Invitations(ctx context.Context, direction string, limit int) (InvitationsResult, error) {
	if direction == "" {
		direction = "received"
	}
	if direction != "received" && direction != "sent" {
		return InvitationsResult{}, fmt.Errorf("%w: invitation direction must be received or sent", ErrInvalidInput)
	}
	effectiveLimit, err := resolveSocialListLimit(limit)
	if err != nil {
		return InvitationsResult{}, err
	}
	if err := c.ensureReady(); err != nil {
		return InvitationsResult{}, err
	}
	inv, err := c.scripts.Build(scriptNetwork, map[string]any{"mode": "invitations", "limit": effectiveLimit})
	if err != nil {
		return InvitationsResult{}, err
	}
	path := "/mynetwork/invitation-manager/" + direction + "/"
	return readWireDomain(ctx, c, true, "invitations", path, inv.Expression, func(w wireInvitationsResponse) (InvitationsResult, error) {
		return w.toDomain(direction, effectiveLimit)
	})
}

// Conversations reads conversation summaries from LinkedIn messaging.
func (c *Client) Conversations(ctx context.Context, limit int) (ConversationsResult, error) {
	effectiveLimit, err := resolveSocialListLimit(limit)
	if err != nil {
		return ConversationsResult{}, err
	}
	if err := c.ensureReady(); err != nil {
		return ConversationsResult{}, err
	}
	inv, err := c.scripts.Build(scriptMessaging, map[string]any{"limit": effectiveLimit})
	if err != nil {
		return ConversationsResult{}, err
	}
	return readWireDomain(ctx, c, true, "messaging", "/messaging/", inv.Expression, func(w wireConversationsResponse) (ConversationsResult, error) {
		return w.toDomain(effectiveLimit)
	})
}

// School reads a LinkedIn school profile's About page details for slug.
func (c *Client) School(ctx context.Context, slug string) (School, error) {
	if !ValidSlug(slug) {
		return School{}, fmt.Errorf("%w: invalid school slug", ErrInvalidInput)
	}
	if err := c.ensureReady(); err != nil {
		return School{}, err
	}
	inv, err := c.scripts.Build(scriptSchool)
	if err != nil {
		return School{}, err
	}
	path := "/school/" + slug + "/about/"
	return readWireDomain(ctx, c, false, "school", path, inv.Expression, func(w wireSchoolResponse) (School, error) {
		return w.toDomain(slug, c.baseURL)
	})
}

func resolveSocialListLimit(limit int) (int, error) {
	if limit < 0 || limit > MaxSocialListLimit {
		return 0, fmt.Errorf("%w: limit must be between 0 and %d", ErrInvalidInput, MaxSocialListLimit)
	}
	if limit == 0 {
		return defaultSocialListLimit, nil
	}
	return limit, nil
}

func validateListEnvelope(op string, itemsPresent bool, itemCount int, empty bool, maxItems int) error {
	if !itemsPresent {
		return contractError(op, "missing items array", nil)
	}
	if itemCount > maxItems {
		return contractError(op, "items exceed requested limit", nil)
	}
	if (itemCount == 0) != empty {
		return contractError(op, "inconsistent empty state", nil)
	}
	return nil
}

func validateRequiredText(op, field, raw string, maxRunes int) (string, error) {
	trimmed, err := validateBoundedText(op, field, raw, maxRunes)
	if err != nil {
		return "", err
	}
	if trimmed == "" {
		return "", contractError(op, "missing "+field, nil)
	}
	return trimmed, nil
}

func validateRequiredHTTPURL(op, field, raw string) (string, error) {
	parsed, err := validateOptionalHTTPURL(op, field, raw)
	if err != nil {
		return "", err
	}
	if parsed == "" {
		return "", contractError(op, "missing "+field, nil)
	}
	return parsed, nil
}

func (w wireNotificationsResponse) toDomain(maxItems int) (NotificationsResult, error) {
	const op = "notifications"
	count := 0
	if w.Items != nil {
		count = len(*w.Items)
	}
	if err := validateListEnvelope(op, w.Items != nil, count, w.Empty, maxItems); err != nil {
		return NotificationsResult{}, err
	}
	items := make([]NotificationItem, count)
	seen := make(map[string]struct{}, count)
	for i, raw := range *w.Items {
		id, err := validateRequiredText(op, "id", raw.ID, 256)
		if err != nil {
			return NotificationsResult{}, err
		}
		if _, dup := seen[id]; dup {
			return NotificationsResult{}, contractError(op, "duplicate notification id", nil)
		}
		seen[id] = struct{}{}

		text, err := validateRequiredText(op, "text", raw.Text, 2000)
		if err != nil {
			return NotificationsResult{}, err
		}
		itemURL, err := validateOptionalHTTPURL(op, "url", raw.URL)
		if err != nil {
			return NotificationsResult{}, err
		}
		timeLabel, err := validateBoundedText(op, "time_label", raw.TimeLabel, 100)
		if err != nil {
			return NotificationsResult{}, err
		}
		items[i] = NotificationItem{
			ID:        id,
			Text:      text,
			URL:       itemURL,
			TimeLabel: timeLabel,
			Unread:    raw.Unread,
		}
	}
	return NotificationsResult{Items: items, Empty: w.Empty}, nil
}

func (w wireConnectionsResponse) toDomain(maxItems int) (ConnectionsResult, error) {
	const op = "connections"
	count := 0
	if w.Items != nil {
		count = len(*w.Items)
	}
	if err := validateListEnvelope(op, w.Items != nil, count, w.Empty, maxItems); err != nil {
		return ConnectionsResult{}, err
	}
	items := make([]ConnectionItem, count)
	seen := make(map[string]struct{}, count)
	for i, raw := range *w.Items {
		slug := strings.TrimSpace(raw.Slug)
		if !ValidSlug(slug) {
			return ConnectionsResult{}, contractError(op, "invalid connection slug", nil)
		}
		key := strings.ToLower(slug)
		if _, dup := seen[key]; dup {
			return ConnectionsResult{}, contractError(op, "duplicate connection slug", nil)
		}
		seen[key] = struct{}{}

		name, err := validateRequiredText(op, "name", raw.Name, 200)
		if err != nil {
			return ConnectionsResult{}, err
		}
		headline, err := validateBoundedText(op, "headline", raw.Headline, 500)
		if err != nil {
			return ConnectionsResult{}, err
		}
		connectedLabel, err := validateBoundedText(op, "connected_label", raw.ConnectedLabel, 120)
		if err != nil {
			return ConnectionsResult{}, err
		}
		profileURL, err := validateRequiredHTTPURL(op, "profile_url", raw.ProfileURL)
		if err != nil {
			return ConnectionsResult{}, err
		}
		items[i] = ConnectionItem{
			Slug:           slug,
			Name:           name,
			Headline:       headline,
			ConnectedLabel: connectedLabel,
			ProfileURL:     profileURL,
		}
	}
	return ConnectionsResult{Items: items, Empty: w.Empty}, nil
}

func (w wireInvitationsResponse) toDomain(direction string, maxItems int) (InvitationsResult, error) {
	const op = "invitations"
	count := 0
	if w.Items != nil {
		count = len(*w.Items)
	}
	if err := validateListEnvelope(op, w.Items != nil, count, w.Empty, maxItems); err != nil {
		return InvitationsResult{}, err
	}
	items := make([]InvitationItem, count)
	seen := make(map[string]struct{}, count)
	for i, raw := range *w.Items {
		id, err := validateRequiredText(op, "id", raw.ID, 256)
		if err != nil {
			return InvitationsResult{}, err
		}
		if _, dup := seen[id]; dup {
			return InvitationsResult{}, contractError(op, "duplicate invitation id", nil)
		}
		seen[id] = struct{}{}

		slug := strings.TrimSpace(raw.Slug)
		if slug != "" && !ValidSlug(slug) {
			return InvitationsResult{}, contractError(op, "invalid invitation slug", nil)
		}
		name, err := validateRequiredText(op, "name", raw.Name, 200)
		if err != nil {
			return InvitationsResult{}, err
		}
		headline, err := validateBoundedText(op, "headline", raw.Headline, 500)
		if err != nil {
			return InvitationsResult{}, err
		}
		message, err := validateBoundedText(op, "message", raw.Message, 2000)
		if err != nil {
			return InvitationsResult{}, err
		}
		sentLabel, err := validateBoundedText(op, "sent_label", raw.SentLabel, 120)
		if err != nil {
			return InvitationsResult{}, err
		}
		profileURL, err := validateOptionalHTTPURL(op, "profile_url", raw.ProfileURL)
		if err != nil {
			return InvitationsResult{}, err
		}
		items[i] = InvitationItem{
			ID:         id,
			Slug:       slug,
			Name:       name,
			Headline:   headline,
			Message:    message,
			SentLabel:  sentLabel,
			ProfileURL: profileURL,
		}
	}
	return InvitationsResult{Direction: direction, Items: items, Empty: w.Empty}, nil
}

func (w wireConversationsResponse) toDomain(maxItems int) (ConversationsResult, error) {
	const op = "messaging"
	count := 0
	if w.Items != nil {
		count = len(*w.Items)
	}
	if err := validateListEnvelope(op, w.Items != nil, count, w.Empty, maxItems); err != nil {
		return ConversationsResult{}, err
	}
	items := make([]ConversationItem, count)
	seen := make(map[string]struct{}, count)
	for i, raw := range *w.Items {
		id, err := validateRequiredText(op, "id", raw.ID, 256)
		if err != nil {
			return ConversationsResult{}, err
		}
		if _, dup := seen[id]; dup {
			return ConversationsResult{}, contractError(op, "duplicate conversation id", nil)
		}
		seen[id] = struct{}{}

		participants, err := validateRequiredText(op, "participants", raw.Participants, 300)
		if err != nil {
			return ConversationsResult{}, err
		}
		timestampLabel, err := validateBoundedText(op, "timestamp_label", raw.TimestampLabel, 100)
		if err != nil {
			return ConversationsResult{}, err
		}
		snippet, err := validateBoundedText(op, "snippet", raw.Snippet, 1000)
		if err != nil {
			return ConversationsResult{}, err
		}
		items[i] = ConversationItem{
			ID:             id,
			Participants:   participants,
			TimestampLabel: timestampLabel,
			Snippet:        snippet,
			Unread:         raw.Unread,
		}
	}
	return ConversationsResult{Items: items, Empty: w.Empty}, nil
}

func (w wireSchoolResponse) toDomain(slug, baseURL string) (School, error) {
	const op = "school"
	if w.NotFound || (w.Found != nil && !*w.Found) {
		return School{}, ErrSchoolNotFound
	}
	if w.Found == nil || !*w.Found {
		return School{}, contractError(op, "missing found marker", nil)
	}
	if w.Slug != "" && !strings.EqualFold(w.Slug, slug) {
		return School{}, contractError(op, "mismatched school slug", nil)
	}
	name, err := validateRequiredText(op, "name", w.Name, 300)
	if err != nil {
		return School{}, err
	}
	schoolURL, err := validateOptionalHTTPURL(op, "url", w.URL)
	if err != nil {
		return School{}, err
	}
	if schoolURL == "" {
		schoolURL = baseURL + "/school/" + slug + "/"
	}
	tagline, err := validateBoundedText(op, "tagline", w.Tagline, 500)
	if err != nil {
		return School{}, err
	}
	website, err := validateOptionalHTTPURL(op, "website", w.Website)
	if err != nil {
		return School{}, err
	}
	industry, err := validateBoundedText(op, "industry", w.Industry, 2000)
	if err != nil {
		return School{}, err
	}
	size, err := validateBoundedText(op, "size", w.Size, 200)
	if err != nil {
		return School{}, err
	}
	headquarters, err := validateBoundedText(op, "headquarters", w.Headquarters, 2000)
	if err != nil {
		return School{}, err
	}
	founded, err := validateBoundedText(op, "founded", w.Founded, 2000)
	if err != nil {
		return School{}, err
	}
	specialties, err := validateBoundedText(op, "specialties", w.Specialties, 2000)
	if err != nil {
		return School{}, err
	}
	if w.AlumniCount != nil && *w.AlumniCount < 0 {
		return School{}, contractError(op, "negative alumni_count", nil)
	}
	followersLabel, err := validateBoundedText(op, "followers_label", w.FollowersLabel, 120)
	if err != nil {
		return School{}, err
	}
	description, err := validateBoundedText(op, "description", w.Description, 16000)
	if err != nil {
		return School{}, err
	}
	logoURL, err := validateOptionalHTTPURL(op, "logo_url", w.LogoURL)
	if err != nil {
		return School{}, err
	}

	return School{
		Slug:           slug,
		URL:            schoolURL,
		Name:           name,
		Tagline:        tagline,
		Website:        website,
		Industry:       industry,
		Size:           size,
		Headquarters:   headquarters,
		Founded:        founded,
		Specialties:    specialties,
		AlumniCount:    w.AlumniCount,
		FollowersLabel: followersLabel,
		Description:    description,
		LogoURL:        logoURL,
	}, nil
}
