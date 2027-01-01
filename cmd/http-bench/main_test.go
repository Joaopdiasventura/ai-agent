package main

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"

	handlers "ai-agent/internal/handlers/ask"
)

func TestValidateConfigRequiresConfirmationAndEnforcesHardCaps(t *testing.T) {
	valid := config{requests: maximumProductionRequests, concurrency: 1, rate: 1, confirmed: true}
	if err := validateConfig(valid); err != nil {
		t.Fatalf("valid conservative config rejected: %v", err)
	}
	tests := []struct {
		name   string
		config config
	}{
		{name: "missing confirmation", config: config{requests: 1, concurrency: 1, rate: 1}},
		{name: "too many requests", config: config{requests: 121, concurrency: 1, rate: 1, confirmed: true}},
		{name: "too many workers", config: config{requests: 1, concurrency: 3, rate: 1, confirmed: true}},
		{name: "too fast", config: config{requests: 1, concurrency: 1, rate: 5.01, confirmed: true}},
		{name: "invalid rate", config: config{requests: 1, concurrency: 1, rate: 0, confirmed: true}},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			if err := validateConfig(test.config); err == nil {
				t.Fatal("expected config to be rejected")
			}
		})
	}
}

func TestPerformRequestUsesAskContractAndDiscardsAnswerBody(t *testing.T) {
	var requests atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requests.Add(1)
		if r.Method != http.MethodPost || r.URL.Path != "/ask" {
			t.Errorf("request target = %s %s", r.Method, r.URL.Path)
		}
		if got := r.Header.Get("Content-Type"); got != "application/json" {
			t.Errorf("content type = %q", got)
		}
		var body handlers.AskRequest
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			t.Errorf("decode request: %v", err)
		}
		if body.Content != "Does João know Go?" {
			t.Errorf("content = %q", body.Content)
		}
		_, _ = io.WriteString(w, `{"response":"private test answer","has_response":true}`)
	}))
	defer server.Close()
	client := &http.Client{Timeout: productionRequestTimeout}
	outcome := performRequestAt(client, server.URL+"/ask", 0)
	if outcome.status != http.StatusOK || outcome.transport || outcome.latency <= 0 {
		t.Fatalf("outcome = %#v", outcome)
	}
	if requests.Load() != 1 {
		t.Fatalf("request count = %d, want 1", requests.Load())
	}
}

func TestRunBenchmarkStopsAfterRepeatedRateLimits(t *testing.T) {
	var requests atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		requests.Add(1)
		w.WriteHeader(http.StatusTooManyRequests)
	}))
	defer server.Close()
	client := &http.Client{Timeout: productionRequestTimeout}
	report := runBenchmarkAt(client, server.URL, config{
		requests: 6, concurrency: 1, rate: 5, confirmed: true,
	})
	if !report.StoppedEarly || report.StopReason != "repeated_http_429" {
		t.Fatalf("report stop = %t (%q), want repeated 429", report.StoppedEarly, report.StopReason)
	}
	if report.RequestCount != 2 || report.RateLimitedRequests != 2 {
		t.Fatalf("report requests/rate-limited = %d/%d, want 2/2", report.RequestCount, report.RateLimitedRequests)
	}
	if requests.Load() != 2 {
		t.Fatalf("server request count = %d, want exactly 2 and no retries", requests.Load())
	}
}

func TestPerformRequestDoesNotRetryServerFailure(t *testing.T) {
	var requests atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		requests.Add(1)
		w.WriteHeader(http.StatusServiceUnavailable)
	}))
	defer server.Close()
	client := &http.Client{Timeout: productionRequestTimeout}
	outcome := performRequestAt(client, server.URL, 0)
	if outcome.status != http.StatusServiceUnavailable || outcome.transport {
		t.Fatalf("outcome = %#v", outcome)
	}
	if requests.Load() != 1 {
		t.Fatalf("request count = %d, want exactly 1", requests.Load())
	}
}

func TestPercentileNearestRank(t *testing.T) {
	values := make([]int64, 120)
	for index := range values {
		values[index] = int64(index + 1)
	}
	for _, test := range []struct {
		percentile float64
		want       int64
	}{
		{percentile: 0.50, want: 60},
		{percentile: 0.95, want: 114},
		{percentile: 0.99, want: 119},
	} {
		if got := percentile(values, test.percentile); got != test.want {
			t.Errorf("percentile %.2f = %d, want %d", test.percentile, got, test.want)
		}
	}
	if got := percentile(nil, 0.99); got != 0 {
		t.Fatalf("empty percentile = %d, want 0", got)
	}
}
