package embedding

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/url"
	"os"
	"strings"
	"time"
)

type OpenAICompatibleEmbedder struct {
	endpoint string
	apiKey   string
	model    string
	client   *http.Client
}

func ConfiguredEmbedderFromEnv() (Embedder, error) {
	key := strings.TrimSpace(os.Getenv("AI_AGENT_EMBEDDING_API_KEY"))
	model := strings.TrimSpace(os.Getenv("AI_AGENT_EMBEDDING_MODEL"))
	endpoint := strings.TrimSpace(os.Getenv("AI_AGENT_EMBEDDING_ENDPOINT"))
	if key == "" && model == "" && endpoint == "" {
		return nil, nil
	}
	if key == "" || model == "" {
		return nil, errors.New("embedding provider requires AI_AGENT_EMBEDDING_API_KEY and AI_AGENT_EMBEDDING_MODEL")
	}
	if endpoint == "" {
		endpoint = "https://api.openai.com/v1/embeddings"
	}
	parsed, err := url.Parse(endpoint)
	if err != nil || (parsed.Scheme != "https" && parsed.Scheme != "http") || parsed.Host == "" || parsed.User != nil || parsed.RawQuery != "" || parsed.Fragment != "" {
		return nil, errors.New("AI_AGENT_EMBEDDING_ENDPOINT must be an absolute HTTP URL")
	}
	return &OpenAICompatibleEmbedder{endpoint: endpoint, apiKey: key, model: model, client: &http.Client{Timeout: 8 * time.Second}}, nil
}

func (e *OpenAICompatibleEmbedder) ModelVersion() string { return "openai-compatible/" + e.model }
func (e *OpenAICompatibleEmbedder) External() bool       { return true }

func (e *OpenAICompatibleEmbedder) Embed(ctx context.Context, text string) ([]float64, error) {
	values, err := e.EmbedBatch(ctx, []string{text})
	if err != nil {
		return nil, err
	}
	if len(values) != 1 {
		return nil, errors.New("embedding provider returned the wrong number of vectors")
	}
	return values[0], nil
}

func (e *OpenAICompatibleEmbedder) EmbedBatch(ctx context.Context, texts []string) ([][]float64, error) {
	encoded, err := json.Marshal(struct {
		Model string   `json:"model"`
		Input []string `json:"input"`
	}{Model: e.model, Input: texts})
	if err != nil {
		return nil, errors.New("could not encode embedding request")
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, e.endpoint, bytes.NewReader(encoded))
	if err != nil {
		return nil, errors.New("could not create embedding request")
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Bearer "+e.apiKey)
	response, err := e.client.Do(req)
	if err != nil {
		return nil, errors.New("embedding provider request failed")
	}
	defer response.Body.Close()
	if response.StatusCode < 200 || response.StatusCode >= 300 {
		return nil, errors.New("embedding provider returned an error")
	}
	var envelope struct {
		Data []struct {
			Index     int       `json:"index"`
			Embedding []float64 `json:"embedding"`
		} `json:"data"`
	}
	if err := json.NewDecoder(io.LimitReader(response.Body, 8<<20)).Decode(&envelope); err != nil || len(envelope.Data) != len(texts) {
		return nil, errors.New("embedding provider returned malformed output")
	}
	result := make([][]float64, len(texts))
	for _, item := range envelope.Data {
		if item.Index < 0 || item.Index >= len(result) || len(item.Embedding) == 0 {
			return nil, errors.New("embedding provider returned malformed vectors")
		}
		result[item.Index] = item.Embedding
	}
	for _, vector := range result {
		if len(vector) == 0 {
			return nil, errors.New("embedding provider omitted a vector")
		}
	}
	if _, err := ValidateVectors(result, 0); err != nil {
		return nil, errors.New("embedding provider returned invalid vectors")
	}
	return result, nil
}
