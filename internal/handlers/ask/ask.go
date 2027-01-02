package handlers

import (
	"ai-agent/internal/agent"
	"ai-agent/internal/domain"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strings"
)

const maxRequestBodyBytes = 2048

func Answer(answer func(question string) (agent.Result, error)) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var body AskRequest

		r.Body = http.MaxBytesReader(w, r.Body, maxRequestBodyBytes)

		decoder := json.NewDecoder(r.Body)
		decoder.DisallowUnknownFields()

		if err := decoder.Decode(&body); err != nil {
			var maxBytesError *http.MaxBytesError
			var syntaxError *json.SyntaxError
			var typeError *json.UnmarshalTypeError

			switch {
			case errors.As(err, &maxBytesError):
				writeJSON(w, http.StatusRequestEntityTooLarge, AskResponse{
					Response: "Body da requisição excede o limite permitido.",
					Error:    "request_too_large",
				})
			case errors.As(err, &syntaxError):
				writeJSON(w, http.StatusBadRequest, AskResponse{
					Response: "JSON inválido.",
					Error:    "invalid_json",
				})
			case errors.As(err, &typeError):
				writeJSON(w, http.StatusBadRequest, AskResponse{
					Response: "Tipo de campo inválido.",
					Error:    "invalid_field_type",
				})
			case errors.Is(err, io.EOF):
				writeJSON(w, http.StatusBadRequest, AskResponse{
					Response: "Body da requisição vazio.",
					Error:    "empty_body",
				})
			default:
				writeJSON(w, http.StatusBadRequest, AskResponse{
					Response: "Body da requisição inválido.",
					Error:    "invalid_body",
				})
			}

			return
		}

		if err := decoder.Decode(&struct{}{}); !errors.Is(err, io.EOF) {
			writeJSON(w, http.StatusBadRequest, AskResponse{
				Response: "O body deve conter apenas um objeto JSON.",
				Error:    "multiple_json_values",
			})
			return
		}

		question := strings.TrimSpace(body.Content)

		if question == "" {
			writeJSON(w, http.StatusBadRequest, AskResponse{
				Response: "O campo content é obrigatório.",
				Error:    "missing_content",
			})
			return
		}

		result, err := answer(question)

		if err != nil {
			writeJSON(w, http.StatusServiceUnavailable, AskResponse{
				Response: "Service temporarily unavailable.",
				Error:    "service_unavailable",
			})
			return
		}

		if !result.HasResponse {
			response := "Posso responder apenas sobre o perfil do João, mas não encontrei evidências suficientes para essa pergunta."
			if result.Language == domain.LanguageEnglish {
				response = "I can only answer questions about João's profile, and I couldn't find enough evidence for this question."
			}

			writeJSON(w, http.StatusOK, AskResponse{
				Response:    response,
				HasResponse: false,
			})
			return
		}

		writeJSON(w, http.StatusOK, AskResponse{
			Response:    result.Response,
			HasResponse: true,
			Evidence:    result.Evidence,
			Claims:      result.Claims,
		})
	}
}
