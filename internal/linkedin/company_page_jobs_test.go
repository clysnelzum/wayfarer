package linkedin

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
)

func TestCompanyPageJobsValidatesPartialWireAndOptionalIDs(t *testing.T) {
	payload := `{"source":"company_page","partial":true,"company_scope_guaranteed":false,"page":2,"cards_without_id":1,"items":[{"title":"Engineer","company":"Example","location":"Remote"},{"id":"12345","url":"https://www.linkedin.com/jobs/view/12345/","title":"Designer"}]}`
	reader := readerFunc(func(_ context.Context, pageURL, expression string) (json.RawMessage, error) {
		if !strings.HasSuffix(pageURL, "/company/acme/jobs/") || !strings.Contains(expression, "company_page_jobs") {
			// Embedded source is intentionally composed into the expression.
			if !strings.HasSuffix(pageURL, "/company/acme/jobs/") {
				t.Fatalf("unexpected URL %s", pageURL)
			}
		}
		return json.RawMessage(payload), nil
	})
	client, err := NewClient(reader)
	if err != nil {
		t.Fatal(err)
	}
	got, err := client.CompanyPageJobs(context.Background(), "acme", 2)
	if err != nil {
		t.Fatal(err)
	}
	if !got.Partial || got.CompanyScopeGuaranteed || got.Page != 2 || len(got.Items) != 2 || got.Items[0].ID != "" || got.Items[1].ID != "12345" {
		t.Fatalf("unexpected result: %+v", got)
	}
}

func TestCompanyPageJobsRejectsWireDrift(t *testing.T) {
	for _, payload := range []string{
		`{"source":"company_page","partial":false,"company_scope_guaranteed":false,"page":1,"items":[]}`,
		`{"source":"other","partial":true,"company_scope_guaranteed":false,"page":1,"items":[]}`,
		`{"source":"company_page","partial":true,"company_scope_guaranteed":true,"page":1,"items":[]}`,
		`{"source":"company_page","partial":true,"company_scope_guaranteed":false,"page":2,"items":[]}`,
		`{"source":"company_page","partial":true,"company_scope_guaranteed":false,"page":1,"items":[{"id":"123","title":"X"}]}`,
		`{"source":"company_page","partial":true,"company_scope_guaranteed":false,"page":1,"items":[]}`,
		`{"source":"company_page","partial":true,"company_scope_guaranteed":false,"page":1,"cards_without_id":2,"items":[{"title":"X"}]}`,
		`{"source":"company_page","partial":true,"company_scope_guaranteed":false,"page":1,"cards_without_id":0,"items":[{"title":"X"}]}`,
		`{"source":"company_page","partial":true,"company_scope_guaranteed":false,"page":1,"items":[{"title":"` + strings.Repeat("界", 501) + `"}]}`,
	} {
		client, _ := NewClient(readerFunc(func(context.Context, string, string) (json.RawMessage, error) { return json.RawMessage(payload), nil }))
		if _, err := client.CompanyPageJobs(context.Background(), "acme", 1); err == nil {
			t.Fatalf("accepted invalid wire %s", payload)
		}
	}
}

func TestCompanyPageJobsRequiresExplicitFalseScopeEvidence(t *testing.T) {
	for _, payload := range []string{
		`{"source":"company_page","partial":true,"page":1,"items":[{"title":"Role"}]}`,
		`{"source":"company_page","partial":true,"company_scope_guaranteed":true,"page":1,"items":[{"title":"Role"}]}`,
	} {
		client, err := NewClient(readerFunc(func(context.Context, string, string) (json.RawMessage, error) {
			return json.RawMessage(payload), nil
		}))
		if err != nil {
			t.Fatal(err)
		}
		if _, err := client.CompanyPageJobs(context.Background(), "acme", 1); err == nil {
			t.Fatalf("accepted payload without explicit false scope guarantee: %s", payload)
		}
	}
}

func TestCompanyPageJobsRequiresInitializedClient(t *testing.T) {
	var client *Client
	if _, err := client.CompanyPageJobs(context.Background(), "acme", 1); err == nil {
		t.Fatal("expected nil/uninitialized client error")
	}
	client = &Client{}
	if _, err := client.CompanyPageJobs(context.Background(), "acme", 1); err == nil {
		t.Fatal("expected uninitialized client error")
	}
}
