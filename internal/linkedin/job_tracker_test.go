package linkedin

import (
	"context"
	"encoding/json"
	"errors"
	"io/fs"
	"strings"
	"testing"

	"github.com/clysnelzum/wayfarer/internal/linkedin/scripts"
)

type jobTrackerTestScripts struct {
	*scripts.Registry
}

func (p jobTrackerTestScripts) Build(id scripts.ScriptID, args ...any) (scripts.Invocation, error) {
	if id == scriptJobTracker {
		src, err := fs.ReadFile(scripts.FS, "job_tracker.js")
		if err != nil {
			return scripts.Invocation{}, err
		}
		return scripts.Invocation{ID: id, Expression: string(src)}, nil
	}
	return p.Registry.Build(id, args...)
}

func mustNewJobTrackerClient(t *testing.T, reader Reader) *Client {
	t.Helper()
	client, err := NewClient(reader, WithScripts(jobTrackerTestScripts{Registry: scripts.DefaultRegistry()}))
	if err != nil {
		t.Fatal(err)
	}
	return client
}

func TestJobTrackerReadsDefaultsAndMapsFields(t *testing.T) {
	var requestedURL, expression string
	reader := readerFunc(func(_ context.Context, pageURL, expr string) (json.RawMessage, error) {
		requestedURL, expression = pageURL, expr
		return json.RawMessage(`{
			"stage": "saved",
			"url": "https://www.linkedin.com/jobs-tracker/?stage=saved",
			"empty": false,
			"items": [{
				"id": "4123456789",
				"title": "Staff Go Engineer",
				"company": "Acme Corp",
				"location": "Remote",
				"status_label": "Saved 2d ago",
				"url": "https://www.linkedin.com/jobs/view/4123456789/"
			}]
		}`), nil
	})
	client := mustNewJobTrackerClient(t, reader)
	got, err := client.JobTracker(context.Background(), "", 0)
	if err != nil {
		t.Fatal(err)
	}
	wantURL := defaultBaseURL + "/jobs-tracker/?stage=saved"
	if requestedURL != wantURL {
		t.Fatalf("requested URL = %q, want %q", requestedURL, wantURL)
	}
	if !strings.Contains(expression, "main#workspace") {
		t.Fatalf("expected job_tracker.js expression, got %q", expression)
	}
	if got.Stage != JobTrackerStageSaved || got.Page != 1 || got.URL != wantURL || got.Empty ||
		len(got.Items) != 1 || got.Items[0].ID != "4123456789" || got.Items[0].Title != "Staff Go Engineer" ||
		got.Items[0].Company != "Acme Corp" || got.Items[0].Location != "Remote" ||
		got.Items[0].StatusLabel != "Saved 2d ago" {
		t.Fatalf("unexpected JobTracker result: %+v", got)
	}
}

func TestJobTrackerStagesPaginationAndEmptyState(t *testing.T) {
	var requestedURL string
	client := mustNewJobTrackerClient(t, readerFunc(func(_ context.Context, pageURL, _ string) (json.RawMessage, error) {
		requestedURL = pageURL
		return json.RawMessage(`{
			"stage": "interview",
			"url": "https://www.linkedin.com/jobs-tracker/?stage=interview&page=3",
			"empty": true,
			"items": []
		}`), nil
	}))
	got, err := client.JobTracker(context.Background(), "interview", 3)
	if err != nil {
		t.Fatal(err)
	}
	wantURL := defaultBaseURL + "/jobs-tracker/?stage=interview&page=3"
	if requestedURL != wantURL {
		t.Fatalf("requested URL = %q, want %q", requestedURL, wantURL)
	}
	if !got.Empty || got.Items == nil || len(got.Items) != 0 || got.Page != 3 {
		t.Fatalf("unexpected empty JobTracker result: %+v", got)
	}
}

func TestJobTrackerRejectsInvalidInputsBeforeNavigation(t *testing.T) {
	navigated := false
	client := mustNewJobTrackerClient(t, readerFunc(func(context.Context, string, string) (json.RawMessage, error) {
		navigated = true
		return nil, nil
	}))
	for _, tc := range []struct {
		stage string
		page  int
	}{
		{"unknown", 1},
		{"SAVED", 1},
		{"saved", -1},
		{"applied", MaxJobTrackerPage + 1},
	} {
		if _, err := client.JobTracker(context.Background(), tc.stage, tc.page); !errors.Is(err, ErrInvalidInput) {
			t.Errorf("stage=%q page=%d: err = %v, want ErrInvalidInput", tc.stage, tc.page, err)
		}
	}
	if navigated {
		t.Fatal("invalid inputs must not navigate")
	}
}

func TestJobTrackerRejectsContractViolations(t *testing.T) {
	cases := []string{
		`null`,
		`{}`,
		`{"stage":"applied","empty":true,"items":[]}`,
		`{"stage":"saved","empty":true,"items":[{"id":"1","title":"A","url":"https://www.linkedin.com/jobs/view/1/"}]}`,
		`{"stage":"saved","empty":false,"items":[]}`,
		`{"stage":"saved","empty":false,"items":[{"id":"abc","title":"A","url":"https://www.linkedin.com/jobs/view/1/"}]}`,
		`{"stage":"saved","empty":false,"items":[{"id":"1","title":" ","url":"https://www.linkedin.com/jobs/view/1/"}]}`,
		`{"stage":"saved","empty":false,"items":[{"id":"1","title":"A","url":"https://www.linkedin.com/jobs/view/2/"}]}`,
		`{"stage":"saved","empty":false,"items":[{"id":"1","title":"A","url":"https://www.linkedin.com/jobs/view/1/"},{"id":"1","title":"B","url":"https://www.linkedin.com/jobs/view/1/"}]}`,
	}
	for _, payload := range cases {
		client := mustNewJobTrackerClient(t, readerFunc(func(context.Context, string, string) (json.RawMessage, error) {
			return json.RawMessage(payload), nil
		}))
		if _, err := client.JobTracker(context.Background(), "saved", 1); !errors.Is(err, ErrUpstreamContract) {
			t.Errorf("payload %s: err = %v, want ErrUpstreamContract", payload, err)
		}
	}
}

func TestJobTrackerRequiresInitializedClient(t *testing.T) {
	var nilClient *Client
	if _, err := nilClient.JobTracker(context.Background(), "saved", 1); err == nil {
		t.Fatal("expected error on nil client")
	}
	uninit := &Client{}
	if _, err := uninit.JobTracker(context.Background(), "saved", 1); err == nil {
		t.Fatal("expected error on uninitialized client")
	}
}
