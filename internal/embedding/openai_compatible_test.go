package embedding

import "testing"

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
}
