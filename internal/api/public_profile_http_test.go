package api

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/clysnelzum/wayfarer/internal/linkedin"
)

type publicProfileHTTPStub struct{ stub }

func (*publicProfileHTTPStub) Profile(_ context.Context, slug string) (linkedin.Profile, error) {
	return linkedin.Profile{Slug: slug, URL: "https://www.linkedin.com/in/" + slug + "/", Name: "Example", ConnectionDegree: "1st"}, nil
}

func TestPublicProfileOmitsViewerRelationship(t *testing.T) {
	req := httptest.NewRequest(http.MethodGet, "/v1/profiles/example", nil)
	req.Header.Set("Authorization", "Bearer local")
	rec := httptest.NewRecorder()
	New("local", &publicProfileHTTPStub{}).ServeHTTP(rec, req)
	if rec.Code != http.StatusOK || strings.Contains(rec.Body.String(), `"connection_degree"`) || !strings.Contains(rec.Body.String(), `"name":"Example"`) {
		t.Fatalf("unexpected profile response: %d %s", rec.Code, rec.Body)
	}
}
