package server

import (
	"bytes"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"
	"time"

	"ai-agent/internal/agent"
)

func TestTokenBucketRateLimitRefillsAtConfiguredRate(t *testing.T) {
	now := time.Unix(100, 0)
	limiter := newRequestLimiter(func() time.Time { return now })
	for i := 0; i < 60; i++ {
		if !limiter.allow() {
			t.Fatalf("request %d was rejected before the initial bucket was empty", i+1)
		}
	}
	if limiter.allow() {
		t.Fatal("expected empty bucket to reject a request")
	}
	now = now.Add(500 * time.Millisecond)
	for i := 0; i < 30; i++ {
		if !limiter.allow() {
			t.Fatalf("refilled request %d was rejected", i+1)
		}
	}
	if limiter.allow() {
		t.Fatal("expected bucket to reject beyond its refill")
	}
}

func TestConcurrentRequestsReuseServiceSafely(t *testing.T) {
	service, err := agent.NewWithProvider(nil)
	if err != nil {
		t.Fatal(err)
	}
	handler := NewHandler(service.Answer)
	const requests = 48
	var group sync.WaitGroup
	group.Add(requests)
	errors := make(chan string, requests)
	for i := 0; i < requests; i++ {
		go func() {
			defer group.Done()
			request := httptest.NewRequest(http.MethodPost, "/ask", bytes.NewBufferString(`{"content":"Ele sabe Go?"}`))
			response := httptest.NewRecorder()
			handler.ServeHTTP(response, request)
			if response.Code != http.StatusOK {
				errors <- response.Body.String()
			}
		}()
	}
	group.Wait()
	close(errors)
	for message := range errors {
		t.Fatalf("concurrent request failed: %s", message)
	}
}

func TestDebugInternalsAreNotExposedByDefault(t *testing.T) {
	handler := NewHandler(func(string) (agent.Result, error) { return agent.Result{HasResponse: true, Response: "ok"}, nil })
	response := httptest.NewRecorder()
	handler.ServeHTTP(response, httptest.NewRequest(http.MethodGet, "/debug", nil))
	if response.Code != http.StatusNotFound {
		t.Fatalf("status = %d, want 404", response.Code)
	}
}
