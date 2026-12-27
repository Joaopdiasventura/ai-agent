package api

import (
	"bytes"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"
)

func TestHandlerCachesServiceForConcurrentCalls(t *testing.T) {
	t.Setenv("AI_AGENT_LLM_API_KEY", "")
	t.Setenv("AI_AGENT_LLM_MODEL", "")
	t.Setenv("AI_AGENT_LLM_ENDPOINT", "")
	t.Setenv("AI_AGENT_EMBEDDING_API_KEY", "")
	t.Setenv("AI_AGENT_EMBEDDING_MODEL", "")
	t.Setenv("AI_AGENT_EMBEDDING_ENDPOINT", "")
	const requests = 24
	var group sync.WaitGroup
	group.Add(requests)
	for i := 0; i < requests; i++ {
		go func() {
			defer group.Done()
			request := httptest.NewRequest(http.MethodPost, "/ask", bytes.NewBufferString(`{"content":"Ele sabe Go?"}`))
			response := httptest.NewRecorder()
			Handler(response, request)
			if response.Code != http.StatusOK {
				t.Errorf("status = %d: %s", response.Code, response.Body.String())
			}
		}()
	}
	group.Wait()
}
