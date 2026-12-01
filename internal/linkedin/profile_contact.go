package linkedin

import (
	"context"
	"fmt"
	"strings"
	"unicode/utf8"

	"github.com/clysnelzum/wayfarer/internal/linkedin/scripts"
)

const (
	scriptProfileContact scripts.ScriptID = "profile_contact"

	maxProfileContactWebsites = 30
	maxProfileContactHandles  = 20
	maxProfileContactSections = 30
	maxProfileContactItems    = 50
)

// ProfileContactInfo represents contact details extracted from a profile's contact-info overlay.
type ProfileContactInfo struct {
	Slug           string                  `json:"slug"`
	URL            string                  `json:"url"`
	ProfileURL     string                  `json:"profile_url,omitempty"`
	Email          string                  `json:"email,omitempty"`
	Phone          string                  `json:"phone,omitempty"`
	IM             string                  `json:"im,omitempty"`
	Address        string                  `json:"address,omitempty"`
	Birthday       string                  `json:"birthday,omitempty"`
	ConnectedSince string                  `json:"connected_since,omitempty"`
	Websites       []ProfileContactLink    `json:"websites,omitempty"`
	Handles        []string                `json:"handles,omitempty"`
	Sections       []ProfileContactSection `json:"sections,omitempty"`
}

// ProfileContactLink represents a website link shown in a profile's contact info.
type ProfileContactLink struct {
	URL   string `json:"url"`
	Label string `json:"label,omitempty"`
}

// ProfileContactSection represents one heading block inside a profile's contact info.
type ProfileContactSection struct {
	Heading string               `json:"heading"`
	Items   []ProfileContactItem `json:"items,omitempty"`
}

// ProfileContactItem represents one rendered entry inside a contact info section.
type ProfileContactItem struct {
	Text string `json:"text,omitempty"`
	URL  string `json:"url,omitempty"`
}

type wireProfileContactResponse struct {
	Found          *bool                       `json:"found"`
	NotFound       bool                        `json:"not_found"`
	Slug           string                      `json:"slug"`
	ProfileURL     string                      `json:"profile_url"`
	Email          string                      `json:"email"`
	Phone          string                      `json:"phone"`
	IM             string                      `json:"im"`
	Address        string                      `json:"address"`
	Birthday       string                      `json:"birthday"`
	ConnectedSince string                      `json:"connected_since"`
	Websites       []wireProfileContactLink    `json:"websites"`
	Handles        []string                    `json:"handles"`
	Sections       []wireProfileContactSection `json:"sections"`
}

type wireProfileContactLink struct {
	URL   string `json:"url"`
	Label string `json:"label"`
}

type wireProfileContactSection struct {
	Heading string                   `json:"heading"`
	Items   []wireProfileContactItem `json:"items"`
}

type wireProfileContactItem struct {
	Text string `json:"text"`
	URL  string `json:"url"`
}

// ProfileContactInfo reads the rendered contact-info overlay for a personal LinkedIn profile.
func (c *Client) ProfileContactInfo(ctx context.Context, slug string) (ProfileContactInfo, error) {
	if !ValidSlug(slug) {
		return ProfileContactInfo{}, fmt.Errorf("%w: invalid profile slug", ErrInvalidInput)
	}
	if err := c.ensureReady(); err != nil {
		return ProfileContactInfo{}, err
	}
	inv, err := c.scripts.Build(scriptProfileContact)
	if err != nil {
		return ProfileContactInfo{}, err
	}
	path := "/in/" + slug + "/overlay/contact-info/"
	return readWireDomain(ctx, c, true, "profile_contact", path, inv.Expression, func(wire wireProfileContactResponse) (ProfileContactInfo, error) {
		return wire.toDomain(slug, c.baseURL)
	})
}

func (w wireProfileContactResponse) toDomain(slug, baseURL string) (ProfileContactInfo, error) {
	const op = "profile_contact"
	if w.NotFound || (w.Found != nil && !*w.Found) {
		return ProfileContactInfo{}, ErrProfileNotFound
	}
	if w.Found == nil || !*w.Found {
		return ProfileContactInfo{}, contractError(op, "missing found marker", nil)
	}
	if w.Slug != "" && !strings.EqualFold(w.Slug, slug) {
		return ProfileContactInfo{}, contractError(op, "mismatched profile slug", nil)
	}

	profileURL := optionalHTTPURL(w.ProfileURL)
	if strings.TrimSpace(w.ProfileURL) != "" && profileURL == "" {
		return ProfileContactInfo{}, contractError(op, "invalid profile_url", nil)
	}

	email, err := validateContactField(op, "email", w.Email, 500)
	if err != nil {
		return ProfileContactInfo{}, err
	}
	phone, err := validateContactField(op, "phone", w.Phone, 500)
	if err != nil {
		return ProfileContactInfo{}, err
	}
	im, err := validateContactField(op, "im", w.IM, 500)
	if err != nil {
		return ProfileContactInfo{}, err
	}
	address, err := validateContactField(op, "address", w.Address, 500)
	if err != nil {
		return ProfileContactInfo{}, err
	}
	birthday, err := validateContactField(op, "birthday", w.Birthday, 500)
	if err != nil {
		return ProfileContactInfo{}, err
	}
	connectedSince, err := validateContactField(op, "connected_since", w.ConnectedSince, 500)
	if err != nil {
		return ProfileContactInfo{}, err
	}

	if len(w.Websites) > maxProfileContactWebsites {
		return ProfileContactInfo{}, contractError(op, "websites exceeds max items", nil)
	}
	var websites []ProfileContactLink
	if len(w.Websites) > 0 {
		websites = make([]ProfileContactLink, len(w.Websites))
		for i, raw := range w.Websites {
			siteURL := optionalHTTPURL(raw.URL)
			label := strings.TrimSpace(raw.Label)
			if siteURL == "" || len(siteURL) > 2048 || utf8.RuneCountInString(label) > 300 {
				return ProfileContactInfo{}, contractError(op, "invalid website entry", nil)
			}
			websites[i] = ProfileContactLink{URL: siteURL, Label: label}
		}
	}

	handles, err := validateNonEmptyStrings(op, "handles", w.Handles, maxProfileContactHandles)
	if err != nil {
		return ProfileContactInfo{}, err
	}

	if len(w.Sections) > maxProfileContactSections {
		return ProfileContactInfo{}, contractError(op, "sections exceeds max items", nil)
	}
	var sections []ProfileContactSection
	if len(w.Sections) > 0 {
		sections = make([]ProfileContactSection, len(w.Sections))
		for i, sec := range w.Sections {
			heading := strings.TrimSpace(sec.Heading)
			if heading == "" || utf8.RuneCountInString(heading) > 200 || len(sec.Items) > maxProfileContactItems {
				return ProfileContactInfo{}, contractError(op, "invalid contact section", nil)
			}
			var items []ProfileContactItem
			if len(sec.Items) > 0 {
				items = make([]ProfileContactItem, len(sec.Items))
				for j, item := range sec.Items {
					text := strings.TrimSpace(item.Text)
					itemURL := optionalHTTPURL(item.URL)
					if (strings.TrimSpace(item.URL) != "" && itemURL == "") ||
						(text == "" && itemURL == "") ||
						utf8.RuneCountInString(text) > 1000 ||
						len(itemURL) > 2048 {
						return ProfileContactInfo{}, contractError(op, "invalid contact section item", nil)
					}
					items[j] = ProfileContactItem{Text: text, URL: itemURL}
				}
			}
			sections[i] = ProfileContactSection{Heading: heading, Items: items}
		}
	}

	return ProfileContactInfo{
		Slug:           slug,
		URL:            baseURL + "/in/" + slug + "/overlay/contact-info/",
		ProfileURL:     profileURL,
		Email:          email,
		Phone:          phone,
		IM:             im,
		Address:        address,
		Birthday:       birthday,
		ConnectedSince: connectedSince,
		Websites:       websites,
		Handles:        handles,
		Sections:       sections,
	}, nil
}

func validateContactField(op, field, raw string, maxRunes int) (string, error) {
	trimmed := strings.TrimSpace(raw)
	if utf8.RuneCountInString(trimmed) > maxRunes {
		return "", contractError(op, field+" exceeds max length", nil)
	}
	return trimmed, nil
}
