package linkedin

import (
	"encoding/json"
	"strconv"
	"testing"
)

func TestCompanyLocationsMayBeTruncatedRequiresEvidence(t *testing.T) {
	tests := []struct {
		name          string
		count         *int
		locations     []wireCompanyLocation
		wantTruncated bool
	}{
		{
			name:          "exact count exceeds unique entries",
			count:         intPointer(3),
			locations:     []wireCompanyLocation{{Address: "One Main St"}, {Address: "Two Main St"}},
			wantTruncated: true,
		},
		{
			name:          "duplicate does not count as coverage",
			count:         intPointer(2),
			locations:     []wireCompanyLocation{{Address: "One Main St"}, {Address: " One  Main St "}},
			wantTruncated: true,
		},
		{
			name:          "count equals unique entries",
			count:         intPointer(2),
			locations:     []wireCompanyLocation{{Address: "One Main St"}, {Address: "Two Main St"}},
			wantTruncated: false,
		},
		{
			name:          "no evidence does not imply complete",
			locations:     []wireCompanyLocation{{Address: "One Main St"}},
			wantTruncated: false,
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			raw := wireCompanyResponse{Company: &wireCompany{
				Slug:           "acme",
				Name:           "Acme",
				LocationsCount: tc.count,
				Locations:      tc.locations,
			}}
			got, err := raw.toDomain("acme", defaultBaseURL)
			if err != nil {
				t.Fatalf("toDomain returned error: %v", err)
			}
			if got.LocationsMayBeTruncated != tc.wantTruncated {
				t.Fatalf("locations_may_be_truncated=%t, want %t", got.LocationsMayBeTruncated, tc.wantTruncated)
			}
			if !tc.wantTruncated {
				encoded, err := json.Marshal(got)
				if err != nil {
					t.Fatalf("marshal company: %v", err)
				}
				var fields map[string]json.RawMessage
				if err := json.Unmarshal(encoded, &fields); err != nil {
					t.Fatalf("unmarshal company: %v", err)
				}
				if _, exists := fields["locations_may_be_truncated"]; exists {
					t.Fatalf("signal should be omitted without positive truncation evidence: %s", encoded)
				}
			}
		})
	}
}

func TestCompanyLocationsMayBeTruncatedWhenExtractionCapReached(t *testing.T) {
	locations := make([]wireCompanyLocation, maxCompanyLocations)
	for i := range locations {
		locations[i] = wireCompanyLocation{Address: "Office " + strconv.Itoa(i)}
	}
	raw := wireCompanyResponse{Company: &wireCompany{
		Slug:      "acme",
		Name:      "Acme",
		Locations: locations,
	}}
	got, err := raw.toDomain("acme", defaultBaseURL)
	if err != nil {
		t.Fatalf("toDomain returned error: %v", err)
	}
	if !got.LocationsMayBeTruncated {
		t.Fatal("expected cap reached to signal possible truncation")
	}
}

func intPointer(value int) *int {
	return &value
}
