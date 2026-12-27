package generation

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"strings"
	"time"
)

type OpenAICompatibleProvider struct {
	endpoint string
	apiKey   string
	model    string
	client   *http.Client
}

func ConfiguredProviderFromEnv() (Provider, error) {
	key := strings.TrimSpace(os.Getenv("AI_AGENT_LLM_API_KEY"))
	model := strings.TrimSpace(os.Getenv("AI_AGENT_LLM_MODEL"))
	endpoint := strings.TrimSpace(os.Getenv("AI_AGENT_LLM_ENDPOINT"))
	if key == "" && model == "" && endpoint == "" {
		return nil, nil
	}
	if key == "" || model == "" {
		return nil, errors.New("LLM provider requires AI_AGENT_LLM_API_KEY and AI_AGENT_LLM_MODEL")
	}
	if endpoint == "" {
		endpoint = "https://api.openai.com/v1/chat/completions"
	}
	parsed, err := url.Parse(endpoint)
	if err != nil || (parsed.Scheme != "https" && parsed.Scheme != "http") || parsed.Host == "" || parsed.User != nil || parsed.RawQuery != "" || parsed.Fragment != "" {
		return nil, errors.New("AI_AGENT_LLM_ENDPOINT must be an absolute HTTP URL")
	}
	return &OpenAICompatibleProvider{endpoint: endpoint, apiKey: key, model: model, client: &http.Client{Timeout: 8 * time.Second}}, nil
}

func (p *OpenAICompatibleProvider) Name() string    { return "openai-compatible" }
func (p *OpenAICompatibleProvider) Version() string { return p.model }

func (p *OpenAICompatibleProvider) Generate(ctx context.Context, request ProviderRequest) (StructuredOutput, error) {
	userData, err := json.Marshal(request)
	if err != nil {
		return StructuredOutput{}, errors.New("could not encode provider request")
	}
	body := struct {
		Model          string  `json:"model"`
		Temperature    float64 `json:"temperature"`
		ResponseFormat struct {
			Type string `json:"type"`
		} `json:"response_format"`
		Messages []struct {
			Role    string `json:"role"`
			Content string `json:"content"`
		} `json:"messages"`
	}{Model: p.model, Temperature: 0, ResponseFormat: struct {
		Type string `json:"type"`
	}{Type: "json_object"}}
	body.Messages = []struct {
		Role    string `json:"role"`
		Content string `json:"content"`
	}{
		{Role: "system", Content: "Answer only from the supplied evidence. Return JSON with answer, language, and claims; each claim has text and supporting fact_ids that are present in the supplied evidence. Claims may be concise grammatical paraphrases, but every factual term and value must be supported by the cited evidence. Do not add an uncited introduction or conclusion; the answer must contain only the claim texts in order. If evidence is insufficient, return an empty answer and no claims."},
		{Role: "user", Content: string(userData)},
	}
	encoded, err := json.Marshal(body)
	if err != nil {
		return StructuredOutput{}, errors.New("could not encode provider request")
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, p.endpoint, bytes.NewReader(encoded))
	if err != nil {
		return StructuredOutput{}, errors.New("could not create provider request")
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Bearer "+p.apiKey)
	response, err := p.client.Do(req)
	if err != nil {
		return StructuredOutput{}, errors.New("generation provider request failed")
	}
	defer response.Body.Close()
	if response.StatusCode < 200 || response.StatusCode >= 300 {
		return StructuredOutput{}, fmt.Errorf("generation provider returned HTTP %d", response.StatusCode)
	}
	limited := io.LimitReader(response.Body, 2<<20)
	var envelope struct {
		Choices []struct {
			Message struct {
				Content string `json:"content"`
			} `json:"message"`
		} `json:"choices"`
	}
	if err := json.NewDecoder(limited).Decode(&envelope); err != nil || len(envelope.Choices) != 1 {
		return StructuredOutput{}, errors.New("generation provider returned malformed output")
	}
	var output StructuredOutput
	decoder := json.NewDecoder(strings.NewReader(envelope.Choices[0].Message.Content))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&output); err != nil {
		return StructuredOutput{}, errors.New("generation provider returned malformed structured answer")
	}
	if err := decoder.Decode(&struct{}{}); !errors.Is(err, io.EOF) {
		return StructuredOutput{}, errors.New("generation provider returned trailing answer data")
	}
	return output, nil
}
