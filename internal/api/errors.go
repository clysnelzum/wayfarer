package api

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"strconv"

	"github.com/clysnelzum/wayfarer/internal/worker"
)

// Problem represents an RFC 9457 application/problem+json error response.
type Problem struct {
	Type       string `json:"type"`
	Title      string `json:"title"`
	Status     int    `json:"status"`
	Code       string `json:"code"`
	Detail     string `json:"detail"`
	Retryable  bool   `json:"retryable"`
	LoginURL   string `json:"login_url,omitempty"`
	RetryAfter int    `json:"retry_after,omitempty"`
}

func writeProblem(w http.ResponseWriter, p Problem) {
	if p.Status == 0 {
		p.Status = http.StatusInternalServerError
	}
	if p.Type == "" {
		p.Type = "about:blank"
	}
	if p.Title == "" {
		p.Title = http.StatusText(p.Status)
	}

	w.Header().Set("Content-Type", "application/problem+json; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	if p.RetryAfter > 0 {
		w.Header().Set("Retry-After", strconv.Itoa(p.RetryAfter))
	}
	w.WriteHeader(p.Status)
	_ = json.NewEncoder(w).Encode(p)
}

func writeWorkerError(w http.ResponseWriter, err error) {
	var remoteErr *worker.RemoteError
	if errors.As(err, &remoteErr) {
		status := remoteErr.Status
		if status < 400 || status > 599 {
			status = http.StatusBadGateway
		}
		code := remoteErr.Code
		if code == "" {
			code = "upstream_error"
		}
		detail := remoteErr.Message
		if detail == "" {
			detail = remoteErr.Error()
		}
		writeProblem(w, Problem{
			Type:      "about:blank",
			Title:     http.StatusText(status),
			Status:    status,
			Code:      code,
			Detail:    detail,
			Retryable: remoteErr.Retryable,
		})
		return
	}

	if errors.Is(err, worker.ErrNoHealthyWorker) {
		writeProblem(w, Problem{
			Type:      "about:blank",
			Title:     http.StatusText(http.StatusServiceUnavailable),
			Status:    http.StatusServiceUnavailable,
			Code:      "no_healthy_worker",
			Detail:    "no healthy upstream worker available",
			Retryable: true,
		})
		return
	}

	if errors.Is(err, context.DeadlineExceeded) {
		writeProblem(w, Problem{
			Type:      "about:blank",
			Title:     http.StatusText(http.StatusGatewayTimeout),
			Status:    http.StatusGatewayTimeout,
			Code:      "upstream_timeout",
			Detail:    "upstream worker request timed out",
			Retryable: true,
		})
		return
	}

	detail := "upstream worker error"
	if err != nil {
		detail = err.Error()
	}
	writeProblem(w, Problem{
		Type:      "about:blank",
		Title:     http.StatusText(http.StatusBadGateway),
		Status:    http.StatusBadGateway,
		Code:      "upstream_error",
		Detail:    detail,
		Retryable: true,
	})
}
