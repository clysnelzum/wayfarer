package linkedin

import (
	"context"
	"fmt"
	"unicode/utf8"

	"github.com/clysnelzum/wayfarer/internal/linkedin/scripts"
)

// ProfileDetails contains the rendered rows from one profile detail page.
// Partial is always true unless LinkedIn provides a verifiable end-of-list signal.
type ProfileDetails struct {
	Slug           string               `json:"slug"`
	Section        string               `json:"section"`
	Entries        []ProfileDetailEntry `json:"entries"`
	Partial        bool                 `json:"partial"`
	Completeness   string               `json:"completeness"`
	LoadIncomplete bool                 `json:"load_incomplete,omitempty"`
}

// ProfileDetailEntry is a sanitized visible row from a detail page.
type ProfileDetailEntry struct {
	Text  string              `json:"text"`
	Links []ProfileDetailLink `json:"links,omitempty"`
}

// ProfileDetailLink is a visible link contained in a detail row.
type ProfileDetailLink struct {
	Text string `json:"text"`
	URL  string `json:"url,omitempty"`
}

// ValidProfileDetailSection reports whether section is a supported details route.
func ValidProfileDetailSection(section string) bool {
	_, ok := profileDetailRouteSection(section)
	return ok
}

func profileDetailRouteSection(section string) (string, bool) {
	switch section {
	case "experience", "education", "skills", "certifications", "recommendations", "projects", "interests",
		"languages", "publications", "honors", "courses", "organizations", "patents", "test-scores", "causes":
		return section, true
	case "volunteering", "volunteering-experiences":
		return "volunteering-experiences", true
	default:
		return "", false
	}
}

type wireProfileDetailsResponse struct {
	Details  *wireProfileDetails `json:"profile_details"`
	NotFound bool                `json:"not_found"`
}

type wireProfileDetails struct {
	Slug           string                   `json:"slug"`
	Section        string                   `json:"section"`
	Entries        []wireProfileDetailEntry `json:"entries"`
	Partial        bool                     `json:"partial"`
	Completeness   string                   `json:"completeness"`
	LoadIncomplete bool                     `json:"load_incomplete"`
}

type wireProfileDetailEntry struct {
	Text  string                  `json:"text"`
	Links []wireProfileDetailLink `json:"links"`
}

type wireProfileDetailLink struct {
	Text string `json:"text"`
	URL  string `json:"url"`
}

// ProfileDetails reads one supported personal profile detail sub-route.
func (c *Client) ProfileDetails(ctx context.Context, slug, section string) (ProfileDetails, error) {
	if !ValidSlug(slug) {
		return ProfileDetails{}, fmt.Errorf("%w: invalid profile slug", ErrInvalidInput)
	}
	routeSection, ok := profileDetailRouteSection(section)
	if !ok {
		return ProfileDetails{}, fmt.Errorf("%w: invalid profile detail section", ErrInvalidInput)
	}
	if err := c.ensureReady(); err != nil {
		return ProfileDetails{}, err
	}
	inv, err := c.scripts.Build(scripts.ScriptProfileDetails)
	if err != nil {
		return ProfileDetails{}, err
	}
	path := "/in/" + slug + "/details/" + routeSection + "/"
	return readWireDomain(ctx, c, true, "profile_details", path, inv.Expression, func(wire wireProfileDetailsResponse) (ProfileDetails, error) {
		if wire.NotFound {
			return ProfileDetails{}, ErrProfileNotFound
		}
		if wire.Details == nil {
			return ProfileDetails{}, contractError("profile_details", "missing profile details object", nil)
		}
		details := wire.Details
		if details.Slug != slug || (details.Section != section && details.Section != routeSection) ||
			details.Completeness != "unknown" || !details.Partial ||
			details.LoadIncomplete != (len(details.Entries) == 0) {
			return ProfileDetails{}, contractError("profile_details", "invalid details identity or completeness marker", nil)
		}
		if len(details.Entries) > 200 {
			return ProfileDetails{}, contractError("profile_details", "too many detail entries", nil)
		}
		out := ProfileDetails{
			Slug: details.Slug, Section: section, Entries: make([]ProfileDetailEntry, 0, len(details.Entries)),
			Partial: true, Completeness: "unknown", LoadIncomplete: details.LoadIncomplete,
		}
		for _, entry := range details.Entries {
			if entry.Text == "" || utf8.RuneCountInString(entry.Text) > 8000 || len(entry.Links) > 30 {
				return ProfileDetails{}, contractError("profile_details", "invalid detail entry", nil)
			}
			converted := ProfileDetailEntry{Text: entry.Text, Links: make([]ProfileDetailLink, 0, len(entry.Links))}
			for _, link := range entry.Links {
				url := optionalHTTPURL(link.URL)
				if link.Text == "" || utf8.RuneCountInString(link.Text) > 500 || (link.URL != "" && url == "") {
					return ProfileDetails{}, contractError("profile_details", "invalid detail link", nil)
				}
				converted.Links = append(converted.Links, ProfileDetailLink{Text: link.Text, URL: url})
			}
			out.Entries = append(out.Entries, converted)
		}
		return out, nil
	})
}
