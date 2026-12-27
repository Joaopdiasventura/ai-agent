package generation

import "testing"

func TestConfiguredProviderHandlesMissingAndPartialConfiguration(t *testing.T) {
	t.Setenv("AI_AGENT_LLM_API_KEY", "")
	t.Setenv("AI_AGENT_LLM_MODEL", "")
	t.Setenv("AI_AGENT_LLM_ENDPOINT", "")
	provider, err := ConfiguredProviderFromEnv()
	if err != nil || provider != nil {
		t.Fatalf("empty configuration should disable provider, provider=%v err=%v", provider, err)
	}

	t.Setenv("AI_AGENT_LLM_API_KEY", "test-secret")
	provider, err = ConfiguredProviderFromEnv()
	if err == nil || provider != nil {
		t.Fatal("partial configuration should safely disable provider with an actionable error")
	}
	if err.Error() == "test-secret" {
		t.Fatal("provider configuration error exposed credential")
	}
}
