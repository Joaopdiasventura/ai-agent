package server

import (
	"ai-agent/internal/agent"
	handlers "ai-agent/internal/handlers/ask"
	"encoding/json"
	"net/http"
	"slices"
	"sync"
	"time"
)

var allowedOrigins = []string{
	"https://joaopdias.dev.br",
	"http://localhost:4200",
}

func Handler() (http.Handler, error) {
	service, err := agent.New()
	if err != nil {
		return nil, err
	}

	return NewHandler(service.Answer), nil
}

func NewHandler(
	answer func(question string) (agent.Result, error),
) http.Handler {
	mux := http.NewServeMux()

	askHandler := handlers.Aswer(answer)
	mux.HandleFunc("/ask", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			WriteJSON(w, http.StatusMethodNotAllowed, handlers.AskResponse{Response: "Method not allowed.", Error: "method_not_allowed"})
			return
		}
		askHandler(w, r)
	})
	mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		status := http.StatusNotFound
		code, message := "not_found", "Endpoint not found."
		WriteJSON(w, status, handlers.AskResponse{Response: message, Error: code})
	})

	timeout := http.TimeoutHandler(mux, 10*time.Second, `{"response":"Service temporarily unavailable.","has_response":false,"error":"request_timeout"}`)
	return CORS(rateLimit(jsonContentType(timeout)))
}

type jsonWriter struct{ http.ResponseWriter }

func (w jsonWriter) WriteHeader(status int) {
	w.Header().Set("Content-Type", "application/json")
	w.ResponseWriter.WriteHeader(status)
}

func (w jsonWriter) Write(data []byte) (int, error) {
	w.Header().Set("Content-Type", "application/json")
	return w.ResponseWriter.Write(data)
}

func jsonContentType(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { next.ServeHTTP(jsonWriter{w}, r) })
}

type requestLimiter struct {
	mu     sync.Mutex
	window time.Time
	count  int
}

func rateLimit(next http.Handler) http.Handler {
	limiter := &requestLimiter{}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		limiter.mu.Lock()
		now := time.Now()
		if limiter.window.IsZero() || now.Sub(limiter.window) >= time.Second {
			limiter.window, limiter.count = now, 0
		}
		limiter.count++
		allowed := limiter.count <= 60
		limiter.mu.Unlock()
		if !allowed {
			WriteJSON(w, http.StatusTooManyRequests, handlers.AskResponse{Response: "Too many requests.", Error: "rate_limited"})
			return
		}
		next.ServeHTTP(w, r)
	})
}

func CORS(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		origin := r.Header.Get("Origin")

		if origin != "" && !isAllowedOrigin(origin) {
			WriteJSON(w, http.StatusForbidden, handlers.AskResponse{
				Response: "Forbidden origin.",
				Error:    "forbidden_origin",
			})
			return
		}

		if origin != "" {
			w.Header().Set("Access-Control-Allow-Origin", origin)
			w.Header().Set("Vary", "Origin")
			w.Header().Set("Access-Control-Allow-Methods", "POST, OPTIONS")
			w.Header().Set("Access-Control-Allow-Headers", "Content-Type")
		}

		if r.Method == http.MethodOptions {
			w.WriteHeader(http.StatusNoContent)
			return
		}

		next.ServeHTTP(w, r)
	})
}

func isAllowedOrigin(origin string) bool {
	return slices.Contains(allowedOrigins, origin)
}

func WriteJSON(
	w http.ResponseWriter,
	statusCode int,
	response handlers.AskResponse,
) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(statusCode)
	json.NewEncoder(w).Encode(response)
}

func WriteServiceUnavailable(w http.ResponseWriter) {
	WriteJSON(w, http.StatusServiceUnavailable, handlers.AskResponse{
		Response: "Service temporarily unavailable.",
	})
}
