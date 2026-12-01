package linkedin

import (
	"encoding/json"
	"testing"
)

func TestCompanyRankingLabelMapsFromWire(t *testing.T) {
	raw := wireCompanyResponse{
		Company: &wireCompany{
			Slug:         "acme",
			Name:         "Acme",
			RankingLabel: "  #1 Top Company in Software  ",
		},
	}
	got, err := raw.toDomain("acme", defaultBaseURL)
	if err != nil {
		t.Fatalf("toDomain returned error: %v", err)
	}
	if got.RankingLabel != "#1 Top Company in Software" {
		t.Fatalf("RankingLabel = %q, want %q", got.RankingLabel, "#1 Top Company in Software")
	}
	encoded, err := json.Marshal(got)
	if err != nil {
		t.Fatalf("marshal company: %v", err)
	}
	var fields map[string]json.RawMessage
	if err := json.Unmarshal(encoded, &fields); err != nil {
		t.Fatalf("unmarshal company: %v", err)
	}
	if string(fields["ranking_label"]) != `"#1 Top Company in Software"` {
		t.Fatalf("ranking_label JSON = %s, want %q", fields["ranking_label"], "#1 Top Company in Software")
	}

	emptyRaw := wireCompanyResponse{Company: &wireCompany{Slug: "acme", Name: "Acme"}}
	emptyGot, err := emptyRaw.toDomain("acme", defaultBaseURL)
	if err != nil {
		t.Fatalf("toDomain empty returned error: %v", err)
	}
	emptyEncoded, err := json.Marshal(emptyGot)
	if err != nil {
		t.Fatalf("marshal empty company: %v", err)
	}
	var emptyFields map[string]json.RawMessage
	if err := json.Unmarshal(emptyEncoded, &emptyFields); err != nil {
		t.Fatalf("unmarshal empty company: %v", err)
	}
	if _, exists := emptyFields["ranking_label"]; exists {
		t.Fatalf("expected empty ranking_label to be omitted: %s", emptyEncoded)
	}
}
