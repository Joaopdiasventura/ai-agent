package handlers

import (
	"ai-agent/internal/agent"
	"ai-agent/internal/domain"
	"ai-agent/internal/generation"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestHandleSupportedAnswerReturnsClaimLevelCitations(t *testing.T) {
	request := httptest.NewRequest(http.MethodPost, "/ask", strings.NewReader(`{"content":"Does João know Go?"}`))
	response := httptest.NewRecorder()
	Answer(func(string) (agent.Result, error) {
		return agent.Result{
			Response: "João has experience with Go.", HasResponse: true,
			Claims: []generation.Claim{{Text: "João has experience with Go.", FactIDs: []domain.FactID{"skill-go"}}},
		}, nil
	}).ServeHTTP(response, request)
	if response.Code != http.StatusOK {
		t.Fatalf("status = %d, body = %s", response.Code, response.Body.String())
	}
	var body map[string]any
	if err := json.Unmarshal(response.Body.Bytes(), &body); err != nil {
		t.Fatal(err)
	}
	claims, ok := body["claims"].([]any)
	if !ok || len(claims) != 1 {
		t.Fatalf("claim citations missing from HTTP response: %s", response.Body.String())
	}
	claim, ok := claims[0].(map[string]any)
	if !ok || claim["text"] != "João has experience with Go." {
		t.Fatalf("unexpected claim wire shape: %#v", claims[0])
	}
	factIDs, ok := claim["fact_ids"].([]any)
	if !ok || len(factIDs) != 1 || factIDs[0] != "skill-go" {
		t.Fatalf("unexpected claim citations: %#v", claim["fact_ids"])
	}
}

func TestHandleValidQuestionReturnsResponse(t *testing.T) {
	response := performAskRequest(t, `{"content":"Me fale sobre o auronix"}`)

	if response.Code != http.StatusOK {
		t.Fatalf("status = %d, want %d; body: %s", response.Code, http.StatusOK, response.Body.String())
	}

	body := decodeAskResponse(t, response)
	if !strings.Contains(body.Response, "Auronix") {
		t.Fatalf("response %q does not mention Auronix", body.Response)
	}
}

func TestHandleRejectsInvalidRequests(t *testing.T) {
	tests := []struct {
		name       string
		body       string
		wantStatus int
		wantText   string
	}{
		{
			name:       "empty content",
			body:       `{"content":"   "}`,
			wantStatus: http.StatusBadRequest,
			wantText:   "O campo content é obrigatório.",
		},
		{
			name:       "invalid json",
			body:       `{"content":}`,
			wantStatus: http.StatusBadRequest,
			wantText:   "JSON inválido.",
		},
		{
			name:       "unknown field",
			body:       `{"content":"oi","extra":true}`,
			wantStatus: http.StatusBadRequest,
			wantText:   "Body da requisição inválido.",
		},
		{
			name:       "body too large",
			body:       `{"content":"` + strings.Repeat("a", maxRequestBodyBytes) + `"}`,
			wantStatus: http.StatusRequestEntityTooLarge,
			wantText:   "Body da requisição excede o limite permitido.",
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			response := performAskRequest(t, test.body)

			if response.Code != test.wantStatus {
				t.Fatalf("status = %d, want %d; body: %s", response.Code, test.wantStatus, response.Body.String())
			}

			body := decodeAskResponse(t, response)
			if body.Response != test.wantText {
				t.Fatalf("response = %q, want %q", body.Response, test.wantText)
			}
		})
	}
}

func TestHandleUnknownQuestionReturnsLocalizedAbstention(t *testing.T) {
	response := performAskRequest(t, `{"content":"Unrelated question"}`)

	if response.Code != http.StatusOK {
		t.Fatalf("status = %d, want %d; body: %s", response.Code, http.StatusOK, response.Body.String())
	}

	body := decodeAskResponse(t, response)
	if body.HasResponse || !strings.Contains(body.Response, "I can only answer questions about João's profile") {
		t.Fatalf("response = %q, want english not found message", body.Response)
	}
}

func TestHandlePortugueseOutOfScopeExplainsProfileLimit(t *testing.T) {
	request := httptest.NewRequest(http.MethodPost, "/ask", strings.NewReader(`{"content":"Qual é a capital da França?"}`))
	response := httptest.NewRecorder()
	Answer(func(string) (agent.Result, error) {
		return agent.Result{Language: "pt", HasResponse: false}, nil
	}).ServeHTTP(response, request)

	if response.Code != http.StatusOK {
		t.Fatalf("status = %d, want %d", response.Code, http.StatusOK)
	}
	body := decodeAskResponse(t, response)
	if body.HasResponse || !strings.Contains(body.Response, "apenas sobre o perfil do João") {
		t.Fatalf("response = %q, want a Portuguese profile-scope abstention", body.Response)
	}
}

func TestHandleServiceFailureDoesNotExposeInternalError(t *testing.T) {
	request := httptest.NewRequest(http.MethodPost, "/ask", strings.NewReader(`{"content":"question"}`))
	response := httptest.NewRecorder()
	Answer(func(string) (agent.Result, error) {
		return agent.Result{}, errors.New("private profile evidence in internal error")
	}).ServeHTTP(response, request)
	if response.Code != http.StatusServiceUnavailable {
		t.Fatalf("status = %d", response.Code)
	}
	if strings.Contains(response.Body.String(), "private profile evidence") {
		t.Fatalf("internal error leaked: %s", response.Body.String())
	}
}

func performAskRequest(t *testing.T, body string) *httptest.ResponseRecorder {
	t.Helper()

	answer := func(question string) (agent.Result, error) {
		switch question {
		case "Me fale sobre o auronix":
			return agent.Result{
				Response: "Auronix é um projeto de banco digital.", HasResponse: true,
			}, nil
		case "Unrelated question":
			return agent.Result{Language: "en", HasResponse: false}, nil
		default:
			return agent.Result{
				Response: "Resposta de teste.", HasResponse: true,
			}, nil
		}
	}

	request := httptest.NewRequest(http.MethodPost, "/api/ask", strings.NewReader(body))
	response := httptest.NewRecorder()

	Answer(answer).ServeHTTP(response, request)

	return response
}

func decodeAskResponse(t *testing.T, response *httptest.ResponseRecorder) AskResponse {
	t.Helper()

	var body AskResponse
	if err := json.Unmarshal(response.Body.Bytes(), &body); err != nil {
		t.Fatalf("failed to decode response %q: %v", response.Body.String(), err)
	}

	return body
}
