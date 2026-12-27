package embedding

import (
	"strings"
	"testing"
)

func TestConfiguredEmbedderHandlesMissingAndPartialConfiguration(t *testing.T) {
	t.Setenv("AI_AGENT_EMBEDDING_API_KEY", "")
	t.Setenv("AI_AGENT_EMBEDDING_MODEL", "")
	t.Setenv("AI_AGENT_EMBEDDING_ENDPOINT", "")
	embedder, err := ConfiguredEmbedderFromEnv()
	if err != nil || embedder != nil {
		t.Fatalf("empty configuration should disable remote embeddings: %v", err)
	}
	t.Setenv("AI_AGENT_EMBEDDING_MODEL", "test-model")
	embedder, err = ConfiguredEmbedderFromEnv()
	if err == nil || embedder != nil {
		t.Fatal("partial embedding configuration should safely disable remote embeddings")
	}
	t.Setenv("AI_AGENT_EMBEDDING_API_KEY", "test-secret")
	t.Setenv("AI_AGENT_EMBEDDING_ENDPOINT", "not-a-url")
	embedder, err = ConfiguredEmbedderFromEnv()
	if err == nil || embedder != nil || strings.Contains(err.Error(), "test-secret") {
		t.Fatalf("malformed endpoint was not rejected safely: embedder=%v err=%v", embedder, err)
	}
}
