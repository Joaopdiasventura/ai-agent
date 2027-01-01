package server

import (
	"bytes"
	"io"
	"log/slog"
	"math"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"ai-agent/internal/agent"
)

func BenchmarkHTTPConcurrentRequests(b *testing.B) {
	service, err := agent.NewWithProvider(nil)
	if err != nil {
		b.Fatal(err)
	}
	previousLogger := slog.Default()
	slog.SetDefault(slog.New(slog.NewTextHandler(io.Discard, nil)))
	b.Cleanup(func() { slog.SetDefault(previousLogger) })
	limiter := &requestLimiter{tokens: math.MaxFloat64, now: func() time.Time { return time.Unix(1, 0) }}
	handler := newHandlerWithLimiter(service.Answer, limiter)
	body := []byte(`{"content":"Where did João use Kafka?"}`)
	b.ReportAllocs()
	b.ResetTimer()
	b.RunParallel(func(parallel *testing.PB) {
		for parallel.Next() {
			request := httptest.NewRequest(http.MethodPost, "/ask", bytes.NewReader(body))
			response := httptest.NewRecorder()
			handler.ServeHTTP(response, request)
			if response.Code != http.StatusOK {
				b.Errorf("HTTP status = %d, body = %s", response.Code, response.Body.String())
				return
			}
		}
	})
}
