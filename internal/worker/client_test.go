package worker

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"
)

const testSecret = "wayfarer-v2-upstream-worker-secret-0123456789"

func verifyHMAC(t *testing.T, r *http.Request, body []byte) {
	t.Helper()
	ts := r.Header.Get(headerTimestamp)
	sig := r.Header.Get(headerSignature)
	if ts == "" || sig == "" {
		t.Fatalf("missing HMAC headers: ts=%q sig=%q", ts, sig)
	}
	sum := sha256.Sum256(body)
	canonical := r.Method + "\n" + r.URL.Path + "\n" + ts + "\n" + hex.EncodeToString(sum[:])
	mac := hmac.New(sha256.New, []byte(testSecret))
	_, _ = mac.Write([]byte(canonical))
	want := "sha256=" + hex.EncodeToString(mac.Sum(nil))
	if !hmac.Equal([]byte(sig), []byte(want)) {
		t.Fatalf("HMAC mismatch: got %q, want %q", sig, want)
	}
}

func TestPoolExecuteFailoverAndCircuitBreaker(t *testing.T) {
	var w1Hits, w2Hits atomic.Int32

	w1 := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		verifyHMAC(t, r, body)
		w1Hits.Add(1)
		w.WriteHeader(http.StatusServiceUnavailable)
		_, _ = w.Write([]byte(`{"error":{"code":"no_available_session","message":"busy","retryable":true}}`))
	}))
	defer w1.Close()

	w2 := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		verifyHMAC(t, r, body)
		w2Hits.Add(1)
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(ExecuteResult{
			Operation: "profile.get",
			Data:      json.RawMessage(`{"slug":"ada"}`),
		})
	}))
	defer w2.Close()

	now := time.Date(2026, 12, 2, 12, 0, 0, 0, time.UTC)
	p, err := NewPool([]string{w1.URL, w2.URL}, testSecret, WithClock(func() time.Time { return now }))
	if err != nil {
		t.Fatal(err)
	}

	res, err := p.Execute(context.Background(), ExecuteRequest{Operation: "profile.get", Params: map[string]any{"slug": "ada"}}, "")
	if err != nil {
		t.Fatalf("Execute failed: %v", err)
	}
	if string(res.Data) != `{"slug":"ada"}` {
		t.Fatalf("unexpected data: %s", string(res.Data))
	}
	if w1Hits.Load() != 1 || w2Hits.Load() != 1 {
		t.Fatalf("expected failover w1=1 w2=1, got w1=%d w2=%d", w1Hits.Load(), w2Hits.Load())
	}

	// Next call should skip tripped w1 and hit w2 directly.
	if _, err := p.Execute(context.Background(), ExecuteRequest{Operation: "profile.get"}, ""); err != nil {
		t.Fatalf("second Execute failed: %v", err)
	}
	if w1Hits.Load() != 1 || w2Hits.Load() != 2 {
		t.Fatalf("expected w1 skipped during cooldown, got w1=%d w2=%d", w1Hits.Load(), w2Hits.Load())
	}

	statuses := p.Status()
	if statuses[0].State != "cooldown" || statuses[1].State != "healthy" {
		t.Fatalf("unexpected statuses: %+v", statuses)
	}
}

func TestPoolSessionAffinityAndMedia(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		verifyHMAC(t, r, body)
		switch r.URL.Path {
		case "/v1/sessions":
			w.WriteHeader(http.StatusCreated)
			_, _ = w.Write([]byte(`{"session_id":"usr_abc","account":{"authenticated":true,"fsd_profile_urn":"urn:li:fsd_profile:1"}}`))
		case "/v1/sessions/usr_abc":
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write([]byte(`{"deleted":true}`))
		case "/v1/media":
			w.Header().Set("Content-Type", "image/png")
			_, _ = w.Write([]byte("PNGDATA"))
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer srv.Close()

	p, err := NewPool([]string{srv.URL}, testSecret)
	if err != nil {
		t.Fatal(err)
	}

	sess, err := p.CreateSession(context.Background(), CreateSessionRequest{LiAt: "a", JSESSIONID: "b"})
	if err != nil || sess.SessionID != "usr_abc" || sess.WorkerID != "worker-1" {
		t.Fatalf("CreateSession = (%+v, %v)", sess, err)
	}
	if err := p.DeleteSession(context.Background(), sess.SessionID, sess.WorkerID); err != nil {
		t.Fatalf("DeleteSession failed: %v", err)
	}

	media, err := p.FetchMedia(context.Background(), "https://media.licdn.com/pic.png")
	if err != nil || media.ContentType != "image/png" || string(media.Body) != "PNGDATA" {
		t.Fatalf("FetchMedia = (%+v, %v)", media, err)
	}
}
