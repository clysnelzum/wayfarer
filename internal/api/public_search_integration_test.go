package api

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/clysnelzum/wayfarer/internal/chrome"
	"github.com/clysnelzum/wayfarer/internal/linkedin"
	"github.com/gorilla/websocket"
)

func TestPublicSearchHTTPThroughCDP(t *testing.T) {
	for _, tc := range []struct {
		name, path, upstreamURL, value, want string
	}{
		{"people", "/v1/search/people?q=Fixture+Query&page=2", "https://www.linkedin.com/search/results/people/?keywords=Fixture+Query&page=2",
			`{"query":"Fixture Query","page":2,"empty":false,"has_next":false,"people":[{"name":"Fixture Person","slug":"fixture-person","url":"https://www.linkedin.com/in/fixture-person/"}]}`,
			`"slug":"fixture-person"`},
		{"people current company", "/v1/search/people?q=Fixture+Query&page=2&current_company_id=12345",
			"https://www.linkedin.com/search/results/people/?currentCompany=%5B%2212345%22%5D&keywords=Fixture+Query&origin=FACETED_SEARCH&page=2",
			`{"query":"Fixture Query","page":2,"empty":false,"has_next":false,"current_company_id":"12345","people":[{"name":"Fixture Person","slug":"fixture-person","url":"https://www.linkedin.com/in/fixture-person/"}]}`,
			`"slug":"fixture-person"`},
		{"people geo and current company", "/v1/search/people?q=Fixture+Query&page=2&current_company_id=12345&geo_id=90009870",
			"https://www.linkedin.com/search/results/people/?currentCompany=%5B%2212345%22%5D&geoUrn=%5B%2290009870%22%5D&keywords=Fixture+Query&origin=FACETED_SEARCH&page=2",
			`{"query":"Fixture Query","page":2,"empty":false,"has_next":false,"current_company_id":"12345","geo_id":"90009870","people":[{"name":"Fixture Person","slug":"fixture-person","url":"https://www.linkedin.com/in/fixture-person/"}]}`,
			`"slug":"fixture-person"`},
		{"company", "/v1/search/companies?q=Fixture", "https://www.linkedin.com/search/results/companies/?keywords=Fixture&page=1",
			`{"query":"Fixture","page":1,"empty":false,"has_next":false,"companies":[{"name":"Fixture Org","slug":"fixture-org","url":"https://www.linkedin.com/company/fixture-org/"}]}`,
			`"slug":"fixture-org"`},
		{"explicit company empty", "/v1/search/companies?q=Fixture", "https://www.linkedin.com/search/results/companies/?keywords=Fixture&page=1",
			`{"query":"Fixture","page":1,"empty":true,"has_next":false,"companies":[]}`, `"empty":true`},
		{"unproven empty fails", "/v1/search/companies?q=Fixture", "https://www.linkedin.com/search/results/companies/?keywords=Fixture&page=1",
			`{"query":"Fixture","page":1,"has_next":false,"companies":[]}`, `"code":"upstream_error"`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			closed := make(chan struct{}, 1)
			upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				upgrader := websocket.Upgrader{}
				ws, err := upgrader.Upgrade(w, r, nil)
				if err != nil {
					t.Errorf("CDP handshake: %v", err)
					return
				}
				defer ws.Close()
				_ = ws.SetReadDeadline(time.Now().Add(5 * time.Second))
				methods := []string{"Target.createTarget", "Target.attachToTarget", "Page.navigate", "Runtime.evaluate", "Target.closeTarget"}
				for _, method := range methods {
					var req struct {
						ID     int                            `json:"id"`
						Method string                         `json:"method"`
						Params struct{ URL, TargetID string } `json:"params"`
					}
					if err := ws.ReadJSON(&req); err != nil || req.Method != method {
						t.Errorf("expected %s, got %s (%v)", method, req.Method, err)
						return
					}
					var result any = map[string]any{}
					switch method {
					case "Target.createTarget":
						result = map[string]string{"targetId": "target"}
					case "Target.attachToTarget":
						result = map[string]string{"sessionId": "session"}
					case "Page.navigate":
						if req.Params.URL != tc.upstreamURL {
							t.Errorf("unexpected URL: %s", req.Params.URL)
						}
						result = map[string]string{"frameId": "frame"}
					case "Runtime.evaluate":
						envelope, _ := json.Marshal(map[string]any{"state": "ok", "value": json.RawMessage(tc.value)})
						result = map[string]any{"result": map[string]any{"value": json.RawMessage(envelope)}}
					case "Target.closeTarget":
						if req.Params.TargetID != "target" {
							t.Error("wrong target closed")
						}
						closed <- struct{}{}
					}
					if err := ws.WriteJSON(map[string]any{"id": req.ID, "result": result}); err != nil {
						t.Errorf("CDP reply: %v", err)
						return
					}
				}
			}))
			defer upstream.Close()
			browser, err := chrome.New("ws" + strings.TrimPrefix(upstream.URL, "http") + "/devtools/browser/test")
			if err != nil {
				t.Fatal(err)
			}
			defer browser.Close()
			client, err := linkedin.NewClient(browser)
			if err != nil {
				t.Fatal(err)
			}
			req := httptest.NewRequest(http.MethodGet, tc.path, nil)
			req.Header.Set("Authorization", "Bearer local")
			recorder := httptest.NewRecorder()
			New("local", client).ServeHTTP(recorder, req)
			if recorder.Code != map[bool]int{true: 200, false: 502}[!strings.Contains(tc.want, `"code":"upstream_error"`)] ||
				!strings.Contains(recorder.Body.String(), tc.want) {
				t.Fatalf("unexpected response %d: %s", recorder.Code, recorder.Body)
			}
			select {
			case <-closed:
			case <-time.After(5 * time.Second):
				t.Fatal("temporary tab not closed")
			}
		})
	}
}
