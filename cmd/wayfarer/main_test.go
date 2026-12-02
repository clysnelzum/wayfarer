package main

import (
	"context"
	"encoding/json"
	"net/http"
	"reflect"
	"testing"
	"time"
)

const (
	testWorkerSecret = "0123456789abcdef0123456789abcdef" // 32 chars
	testWorkerURL    = "http://127.0.0.1:9001"
)

func mapGetenv(env map[string]string) func(string) string {
	return func(key string) string {
		return env[key]
	}
}

func TestParseConfig(t *testing.T) {
	baseEnv := map[string]string{
		"WAYFARER_WORKERS":       testWorkerURL,
		"WAYFARER_WORKER_SECRET": testWorkerSecret,
	}

	tests := []struct {
		name    string
		args    []string
		env     map[string]string
		want    config
		wantErr bool
	}{
		{
			name: "defaults with required worker config",
			args: nil,
			env:  baseEnv,
			want: config{
				ListenAddr:   "127.0.0.1:8765",
				Workers:      []string{testWorkerURL},
				WorkerSecret: testWorkerSecret,
				CacheSize:    defaultCacheSize,
				RateLimit:    defaultRateLimit,
			},
		},
		{
			name: "custom loopback ipv4 ephemeral port",
			args: []string{"-listen", "127.0.0.1:0"},
			env:  baseEnv,
			want: config{
				ListenAddr:   "127.0.0.1:0",
				Workers:      []string{testWorkerURL},
				WorkerSecret: testWorkerSecret,
				CacheSize:    defaultCacheSize,
				RateLimit:    defaultRateLimit,
			},
		},
		{
			name: "custom loopback ipv6",
			args: []string{"-listen", "[::1]:9999"},
			env:  baseEnv,
			want: config{
				ListenAddr:   "[::1]:9999",
				Workers:      []string{testWorkerURL},
				WorkerSecret: testWorkerSecret,
				CacheSize:    defaultCacheSize,
				RateLimit:    defaultRateLimit,
			},
		},
		{
			name: "WAYFARER_LISTEN env fallback and flag override",
			args: []string{"-listen", "127.0.0.1:8888"},
			env: map[string]string{
				"WAYFARER_LISTEN":        "127.0.0.1:7777",
				"WAYFARER_WORKERS":       testWorkerURL,
				"WAYFARER_WORKER_SECRET": testWorkerSecret,
			},
			want: config{
				ListenAddr:   "127.0.0.1:8888",
				Workers:      []string{testWorkerURL},
				WorkerSecret: testWorkerSecret,
				CacheSize:    defaultCacheSize,
				RateLimit:    defaultRateLimit,
			},
		},
		{
			name:    "non-loopback 0.0.0.0 rejected by default",
			args:    []string{"-listen", "0.0.0.0:8765"},
			env:     baseEnv,
			wantErr: true,
		},
		{
			name:    "non-loopback lan ip rejected by default",
			args:    []string{"-listen", "192.168.1.10:8765"},
			env:     baseEnv,
			wantErr: true,
		},
		{
			name:    "hostname rejected by default",
			args:    []string{"-listen", "localhost:8765"},
			env:     baseEnv,
			wantErr: true,
		},
		{
			name: "non-loopback allowed with flag",
			args: []string{"-allow-non-loopback", "-listen", "0.0.0.0:8765"},
			env:  baseEnv,
			want: config{
				ListenAddr:       "0.0.0.0:8765",
				AllowNonLoopback: true,
				Workers:          []string{testWorkerURL},
				WorkerSecret:     testWorkerSecret,
				CacheSize:        defaultCacheSize,
				RateLimit:        defaultRateLimit,
			},
		},
		{
			name: "non-loopback allowed with env",
			args: nil,
			env: map[string]string{
				"WAYFARER_LISTEN":             "0.0.0.0:8765",
				"WAYFARER_ALLOW_NON_LOOPBACK": "1",
				"WAYFARER_WORKERS":            testWorkerURL,
				"WAYFARER_WORKER_SECRET":      testWorkerSecret,
			},
			want: config{
				ListenAddr:       "0.0.0.0:8765",
				AllowNonLoopback: true,
				Workers:          []string{testWorkerURL},
				WorkerSecret:     testWorkerSecret,
				CacheSize:        defaultCacheSize,
				RateLimit:        defaultRateLimit,
			},
		},
		{
			name:    "missing port rejected",
			args:    []string{"-listen", "127.0.0.1"},
			env:     baseEnv,
			wantErr: true,
		},
		{
			name:    "empty port rejected",
			args:    []string{"-listen", "127.0.0.1:"},
			env:     baseEnv,
			wantErr: true,
		},
		{
			name:    "non-numeric port rejected",
			args:    []string{"-listen", "127.0.0.1:http"},
			env:     baseEnv,
			wantErr: true,
		},
		{
			name:    "negative port rejected",
			args:    []string{"-listen", "127.0.0.1:-1"},
			env:     baseEnv,
			wantErr: true,
		},
		{
			name:    "port above 65535 rejected",
			args:    []string{"-listen", "127.0.0.1:65536"},
			env:     baseEnv,
			wantErr: true,
		},
		{
			name: "multiple workers across http https and unix",
			args: []string{"-workers", "http://127.0.0.1:9001, https://worker.internal:9443, unix:///run/worker.sock"},
			env: map[string]string{
				"WAYFARER_WORKER_SECRET": testWorkerSecret,
			},
			want: config{
				ListenAddr:   "127.0.0.1:8765",
				Workers:      []string{"http://127.0.0.1:9001", "https://worker.internal:9443", "unix:///run/worker.sock"},
				WorkerSecret: testWorkerSecret,
				CacheSize:    defaultCacheSize,
				RateLimit:    defaultRateLimit,
			},
		},
		{
			name: "workers flag overrides env",
			args: []string{"-workers", "unix:///tmp/w1.sock"},
			env:  baseEnv,
			want: config{
				ListenAddr:   "127.0.0.1:8765",
				Workers:      []string{"unix:///tmp/w1.sock"},
				WorkerSecret: testWorkerSecret,
				CacheSize:    defaultCacheSize,
				RateLimit:    defaultRateLimit,
			},
		},
		{
			name: "missing workers rejected",
			args: nil,
			env: map[string]string{
				"WAYFARER_WORKER_SECRET": testWorkerSecret,
			},
			wantErr: true,
		},
		{
			name:    "invalid worker scheme rejected",
			args:    []string{"-workers", "ftp://127.0.0.1:9001"},
			env:     baseEnv,
			wantErr: true,
		},
		{
			name:    "empty unix socket worker rejected",
			args:    []string{"-workers", "unix://"},
			env:     baseEnv,
			wantErr: true,
		},
		{
			name: "missing worker secret rejected",
			args: nil,
			env: map[string]string{
				"WAYFARER_WORKERS": testWorkerURL,
			},
			wantErr: true,
		},
		{
			name: "short worker secret rejected",
			args: nil,
			env: map[string]string{
				"WAYFARER_WORKERS":       testWorkerURL,
				"WAYFARER_WORKER_SECRET": "short-secret-31-chars-012345678",
			},
			wantErr: true,
		},
		{
			name: "trimmed short worker secret rejected",
			args: nil,
			env: map[string]string{
				"WAYFARER_WORKERS":       testWorkerURL,
				"WAYFARER_WORKER_SECRET": "   short   ",
			},
			wantErr: true,
		},
		{
			name: "trimmed valid worker secret accepted",
			args: nil,
			env: map[string]string{
				"WAYFARER_WORKERS":       testWorkerURL,
				"WAYFARER_WORKER_SECRET": "  " + testWorkerSecret + "  ",
			},
			want: config{
				ListenAddr:   "127.0.0.1:8765",
				Workers:      []string{testWorkerURL},
				WorkerSecret: testWorkerSecret,
				CacheSize:    defaultCacheSize,
				RateLimit:    defaultRateLimit,
			},
		},
		{
			name: "cors-origins env fallback",
			args: nil,
			env: map[string]string{
				"WAYFARER_WORKERS":       testWorkerURL,
				"WAYFARER_WORKER_SECRET": testWorkerSecret,
				"WAYFARER_CORS_ORIGINS":  "http://localhost:3000, https://app.example.com",
			},
			want: config{
				ListenAddr:   "127.0.0.1:8765",
				Workers:      []string{testWorkerURL},
				WorkerSecret: testWorkerSecret,
				CORSOrigins:  []string{"http://localhost:3000", "https://app.example.com"},
				CacheSize:    defaultCacheSize,
				RateLimit:    defaultRateLimit,
			},
		},
		{
			name: "cors-origins flag overrides env",
			args: []string{"-cors-origins", "http://127.0.0.1:5173,http://localhost:5173"},
			env: map[string]string{
				"WAYFARER_WORKERS":       testWorkerURL,
				"WAYFARER_WORKER_SECRET": testWorkerSecret,
				"WAYFARER_CORS_ORIGINS":  "http://localhost:3000",
			},
			want: config{
				ListenAddr:   "127.0.0.1:8765",
				Workers:      []string{testWorkerURL},
				WorkerSecret: testWorkerSecret,
				CORSOrigins:  []string{"http://127.0.0.1:5173", "http://localhost:5173"},
				CacheSize:    defaultCacheSize,
				RateLimit:    defaultRateLimit,
			},
		},
		{
			name: "cache-size and rate-limit from env",
			args: nil,
			env: map[string]string{
				"WAYFARER_WORKERS":       testWorkerURL,
				"WAYFARER_WORKER_SECRET": testWorkerSecret,
				"WAYFARER_CACHE_SIZE":    "4096",
				"WAYFARER_RATE_LIMIT":    "240",
				"WAYFARER_MEDIA_SECRET":  "  media-hmac-secret  ",
			},
			want: config{
				ListenAddr:   "127.0.0.1:8765",
				Workers:      []string{testWorkerURL},
				WorkerSecret: testWorkerSecret,
				CacheSize:    4096,
				RateLimit:    240,
				MediaSecret:  "media-hmac-secret",
			},
		},
		{
			name: "cache-size and rate-limit flags override env",
			args: []string{"-cache-size", "512", "-rate-limit", "60"},
			env: map[string]string{
				"WAYFARER_WORKERS":       testWorkerURL,
				"WAYFARER_WORKER_SECRET": testWorkerSecret,
				"WAYFARER_CACHE_SIZE":    "4096",
				"WAYFARER_RATE_LIMIT":    "240",
			},
			want: config{
				ListenAddr:   "127.0.0.1:8765",
				Workers:      []string{testWorkerURL},
				WorkerSecret: testWorkerSecret,
				CacheSize:    512,
				RateLimit:    60,
			},
		},
		{
			name: "invalid cache-size env rejected",
			args: nil,
			env: map[string]string{
				"WAYFARER_WORKERS":       testWorkerURL,
				"WAYFARER_WORKER_SECRET": testWorkerSecret,
				"WAYFARER_CACHE_SIZE":    "abc",
			},
			wantErr: true,
		},
		{
			name:    "non-positive cache-size flag rejected",
			args:    []string{"-cache-size", "0"},
			env:     baseEnv,
			wantErr: true,
		},
		{
			name: "invalid rate-limit env rejected",
			args: nil,
			env: map[string]string{
				"WAYFARER_WORKERS":       testWorkerURL,
				"WAYFARER_WORKER_SECRET": testWorkerSecret,
				"WAYFARER_RATE_LIMIT":    "-10",
			},
			wantErr: true,
		},
		{
			name:    "non-positive rate-limit flag rejected",
			args:    []string{"-rate-limit", "0"},
			env:     baseEnv,
			wantErr: true,
		},
		{
			name:    "unknown flag rejected",
			args:    []string{"-unknown-flag"},
			env:     baseEnv,
			wantErr: true,
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got, err := parseConfig(tc.args, mapGetenv(tc.env))
			if tc.wantErr {
				if err == nil {
					t.Fatalf("parseConfig(%v) succeeded with %+v, want error", tc.args, got)
				}
				return
			}
			if err != nil {
				t.Fatalf("parseConfig(%v) error = %v, want nil", tc.args, err)
			}
			if !reflect.DeepEqual(got, tc.want) {
				t.Fatalf("parseConfig(%v) = %+v, want %+v", tc.args, got, tc.want)
			}
		})
	}
}

func TestRunCanceledContext(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()

	cfg := config{
		ListenAddr:   "127.0.0.1:0",
		Workers:      []string{testWorkerURL},
		WorkerSecret: testWorkerSecret,
		CacheSize:    defaultCacheSize,
		RateLimit:    defaultRateLimit,
	}
	if err := run(ctx, cfg, nil); err != nil {
		t.Fatalf("run with canceled context returned error: %v", err)
	}
}

func TestRunEndpointsAndGracefulShutdown(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	cfg := config{
		ListenAddr:   "127.0.0.1:0",
		Workers:      []string{testWorkerURL},
		WorkerSecret: testWorkerSecret,
		CacheSize:    defaultCacheSize,
		RateLimit:    defaultRateLimit,
	}

	addrCh := make(chan string, 1)
	errCh := make(chan error, 1)
	go func() {
		errCh <- runWithReady(ctx, cfg, nil, func(addr string) {
			addrCh <- addr
		})
	}()

	var addr string
	select {
	case addr = <-addrCh:
	case err := <-errCh:
		t.Fatalf("runWithReady exited early with error: %v", err)
	case <-time.After(3 * time.Second):
		t.Fatal("timed out waiting for server to listen")
	}

	client := &http.Client{Timeout: 2 * time.Second}

	t.Run("GET /healthz", func(t *testing.T) {
		resp, err := client.Get("http://" + addr + "/healthz")
		if err != nil {
			t.Fatalf("GET /healthz failed: %v", err)
		}
		defer resp.Body.Close()

		if resp.StatusCode != http.StatusOK {
			t.Fatalf("GET /healthz status = %d, want %d", resp.StatusCode, http.StatusOK)
		}
		var payload map[string]any
		if err := json.NewDecoder(resp.Body).Decode(&payload); err != nil {
			t.Fatalf("decode /healthz response: %v", err)
		}
		if payload["status"] != "ok" {
			t.Fatalf("GET /healthz payload = %v, want status=ok", payload)
		}
	})

	t.Run("GET /v2/status", func(t *testing.T) {
		resp, err := client.Get("http://" + addr + "/v2/status")
		if err != nil {
			t.Fatalf("GET /v2/status failed: %v", err)
		}
		defer resp.Body.Close()

		if resp.StatusCode != http.StatusOK {
			t.Fatalf("GET /v2/status status = %d, want %d", resp.StatusCode, http.StatusOK)
		}
		var payload struct {
			Data struct {
				Workers []any          `json:"workers"`
				Cache   map[string]any `json:"cache"`
			} `json:"data"`
			Meta struct {
				FetchedAt string `json:"fetched_at"`
			} `json:"meta"`
		}
		if err := json.NewDecoder(resp.Body).Decode(&payload); err != nil {
			t.Fatalf("decode /v2/status response: %v", err)
		}
		if len(payload.Data.Workers) != 1 {
			t.Fatalf("GET /v2/status workers count = %d, want 1", len(payload.Data.Workers))
		}
		if payload.Data.Cache == nil || payload.Meta.FetchedAt == "" {
			t.Fatalf("GET /v2/status payload missing cache or meta.fetched_at: %+v", payload)
		}
	})

	t.Run("GET /v2/openapi.json", func(t *testing.T) {
		resp, err := client.Get("http://" + addr + "/v2/openapi.json")
		if err != nil {
			t.Fatalf("GET /v2/openapi.json failed: %v", err)
		}
		defer resp.Body.Close()

		if resp.StatusCode != http.StatusOK {
			t.Fatalf("GET /v2/openapi.json status = %d, want %d", resp.StatusCode, http.StatusOK)
		}
		var spec struct {
			OpenAPI string `json:"openapi"`
			Info    struct {
				Version string `json:"version"`
			} `json:"info"`
		}
		if err := json.NewDecoder(resp.Body).Decode(&spec); err != nil {
			t.Fatalf("decode /v2/openapi.json response: %v", err)
		}
		if spec.OpenAPI != "3.1.0" {
			t.Fatalf("openapi version = %q, want 3.1.0", spec.OpenAPI)
		}
		if spec.Info.Version != "2.0.0" {
			t.Fatalf("info.version = %q, want 2.0.0", spec.Info.Version)
		}
	})

	cancel()
	select {
	case err := <-errCh:
		if err != nil {
			t.Fatalf("runWithReady shutdown returned error: %v", err)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("timed out waiting for graceful shutdown")
	}
}
