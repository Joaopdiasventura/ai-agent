package generation

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"ai-agent/internal/domain"
)

type fakeProvider struct {
	output StructuredOutput
	err    error
	build  func(ProviderRequest) StructuredOutput
	seen   ProviderRequest
}

func (p *fakeProvider) Name() string    { return "fake" }
func (p *fakeProvider) Version() string { return "test-v1" }
func (p *fakeProvider) Generate(_ context.Context, request ProviderRequest) (StructuredOutput, error) {
	p.seen = request
	if p.err != nil {
		return StructuredOutput{}, p.err
	}
	if p.build != nil {
		return p.build(request), nil
	}
	return p.output, nil
}

func TestEvidenceOutputValidation(t *testing.T) {
	evidence := []Evidence{{FactID: "skill-go", Text: "João has experience with Go."}}
	valid := StructuredOutput{Answer: evidence[0].Text, Language: domain.LanguageEnglish, Claims: []Claim{{Text: evidence[0].Text, FactIDs: []domain.FactID{"skill-go"}}}}
	if err := ValidateOutput(valid, domain.LanguageEnglish, evidence); err != nil {
		t.Fatalf("expected valid evidence output: %v", err)
	}
	paraphrase := StructuredOutput{Answer: "João has Go experience.", Language: domain.LanguageEnglish, Claims: []Claim{{Text: "João has Go experience.", FactIDs: []domain.FactID{"skill-go"}}}}
	if err := ValidateOutput(paraphrase, domain.LanguageEnglish, evidence); err != nil {
		t.Fatalf("expected supported paraphrase: %v", err)
	}
	portugueseEvidence := []Evidence{{FactID: "skill-go", Text: "João tem experiência com Go."}}
	portuguese := StructuredOutput{Answer: "João possui experiência em Go.", Language: domain.LanguagePortuguese, Claims: []Claim{{Text: "João possui experiência em Go.", FactIDs: []domain.FactID{"skill-go"}}}}
	if err := ValidateOutput(portuguese, domain.LanguagePortuguese, portugueseEvidence); err != nil {
		t.Fatalf("expected Portuguese paraphrase: %v", err)
	}

	tests := []struct {
		name   string
		output StructuredOutput
	}{
		{"unknown citation", StructuredOutput{Answer: evidence[0].Text, Language: domain.LanguageEnglish, Claims: []Claim{{Text: evidence[0].Text, FactIDs: []domain.FactID{"other"}}}}},
		{"unrelated valid citation", StructuredOutput{Answer: evidence[0].Text, Language: domain.LanguageEnglish, Claims: []Claim{{Text: evidence[0].Text, FactIDs: []domain.FactID{"skill-go", "skill-java"}}}}},
		{"unsupported claim", StructuredOutput{Answer: "João is a senior Go architect.", Language: domain.LanguageEnglish, Claims: []Claim{{Text: "João is a senior Go architect.", FactIDs: []domain.FactID{"skill-go"}}}}},
		{"uncited answer suffix", StructuredOutput{Answer: evidence[0].Text + " He is senior.", Language: domain.LanguageEnglish, Claims: []Claim{{Text: evidence[0].Text, FactIDs: []domain.FactID{"skill-go"}}}}},
		{"wrong language", StructuredOutput{Answer: evidence[0].Text, Language: domain.LanguagePortuguese, Claims: []Claim{{Text: evidence[0].Text, FactIDs: []domain.FactID{"skill-go"}}}}},
		{"mixed language", StructuredOutput{Answer: "João sabe Go.", Language: domain.LanguageEnglish, Claims: []Claim{{Text: "João sabe Go.", FactIDs: []domain.FactID{"skill-go"}}}}},
		{"empty claim", StructuredOutput{Answer: " ", Language: domain.LanguageEnglish, Claims: []Claim{{Text: " ", FactIDs: []domain.FactID{"skill-go"}}}}},
		{"duplicate citation", StructuredOutput{Answer: evidence[0].Text, Language: domain.LanguageEnglish, Claims: []Claim{{Text: evidence[0].Text, FactIDs: []domain.FactID{"skill-go", "skill-go"}}}}},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			selected := evidence
			if test.name == "unrelated valid citation" {
				selected = append(selected, Evidence{FactID: "skill-java", Text: "João has experience with Java."})
			}
			if err := ValidateOutput(test.output, domain.LanguageEnglish, selected); err == nil {
				t.Fatal("expected invalid output to be rejected")
			}
		})
	}
}

func TestValidateAnswerClaimsChecksSelectedEvidencePerClaim(t *testing.T) {
	answer := Answer{
		Text:    "João worked at Alpha in 2020. João works at Beta now.",
		FactIDs: []domain.FactID{"job-alpha-2020", "job-beta-current"},
		Claims: []Claim{
			{Text: "João worked at Alpha in 2020.", FactIDs: []domain.FactID{"job-alpha-2020"}},
			{Text: "João works at Beta now.", FactIDs: []domain.FactID{"job-beta-current"}},
		},
	}
	selected := []domain.FactID{"job-alpha-2020", "job-beta-current", "irrelevant-selected-fact"}
	if err := ValidateAnswerClaims(answer, selected); err != nil {
		t.Fatalf("separately cited temporally distinct claims should validate: %v", err)
	}

	tests := []struct {
		name   string
		answer Answer
	}{
		{"unselected fact", Answer{Text: "João worked at Alpha in 2020.", FactIDs: []domain.FactID{"unknown-fact"}, Claims: []Claim{{Text: "João worked at Alpha in 2020.", FactIDs: []domain.FactID{"unknown-fact"}}}}},
		{"missing claim mapping", Answer{Text: "João worked at Alpha in 2020.", FactIDs: []domain.FactID{"job-alpha-2020"}}},
		{"non-empty answer without claims or citations", Answer{Text: "João worked at Alpha in 2020."}},
		{"claim missing evidence", Answer{Text: "João worked at Alpha in 2020.", Claims: []Claim{{Text: "João worked at Alpha in 2020."}}}},
		{"answer differs from claims", Answer{Text: "João worked at Alpha in 2020. This proves seniority.", FactIDs: []domain.FactID{"job-alpha-2020"}, Claims: []Claim{{Text: "João worked at Alpha in 2020.", FactIDs: []domain.FactID{"job-alpha-2020"}}}}},
	}
	for _, current := range tests {
		t.Run(current.name, func(t *testing.T) {
			if err := ValidateAnswerClaims(current.answer, selected); err == nil {
				t.Fatal("expected malformed or out-of-scope claim to fail validation")
			}
		})
	}
}

func TestConstrainedGeneratorUsesSelectedEvidenceAndValidatesProvider(t *testing.T) {
	environment := createEnvironment(t)
	plan := buildPlan(t, environment, "Ele sabe Go?")
	material, err := Materialize(plan, environment.base)
	if err != nil {
		t.Fatal(err)
	}
	provider := &fakeProvider{build: func(request ProviderRequest) StructuredOutput {
		if len(request.Evidence) == 0 {
			return StructuredOutput{}
		}
		text := request.Evidence[0].Text
		return StructuredOutput{Answer: text, Language: request.Language, Claims: []Claim{{Text: text, FactIDs: []domain.FactID{request.Evidence[0].FactID}}}}
	}}
	answer, err := NewConstrainedGenerator(provider, New()).Generate("Ele sabe Go?", plan, material)
	if err != nil {
		t.Fatal(err)
	}
	if answer.Provider != "fake/test-v1" || len(answer.FactIDs) == 0 {
		t.Fatalf("expected provider answer with citations, got %#v", answer)
	}
	if len(provider.seen.Evidence) != len(plan.FactIDs()) {
		t.Fatalf("provider got %d facts, plan selected %d", len(provider.seen.Evidence), len(plan.FactIDs()))
	}
	for _, evidence := range provider.seen.Evidence {
		if _, found := material.Fact(evidence.FactID); !found {
			t.Fatalf("provider received unselected fact %s", evidence.FactID)
		}
	}
}

func TestConstrainedGeneratorOnlySendsAllowedSensitiveContactEvidence(t *testing.T) {
	environment := createEnvironment(t)
	plan := buildPlan(t, environment, "Qual o email do João?")
	material, err := Materialize(plan, environment.base)
	if err != nil {
		t.Fatal(err)
	}
	provider := &fakeProvider{build: func(request ProviderRequest) StructuredOutput {
		claims := make([]Claim, 0, len(request.Evidence))
		parts := make([]string, 0, len(request.Evidence))
		for _, item := range request.Evidence {
			parts = append(parts, item.Text)
			claims = append(claims, Claim{Text: item.Text, FactIDs: []domain.FactID{item.FactID}})
		}
		return StructuredOutput{Answer: strings.Join(parts, " "), Language: request.Language, Claims: claims}
	}}
	if _, err := NewConstrainedGenerator(provider, New()).Generate("Qual o email do João?", plan, material); err != nil {
		t.Fatal(err)
	}
	if len(provider.seen.Evidence) != 1 || provider.seen.Evidence[0].FactID != "profile-email" {
		t.Fatalf("provider received unexpected contact evidence: %#v", provider.seen.Evidence)
	}
	fact, found := material.Fact(provider.seen.Evidence[0].FactID)
	if !found || !fact.Sensitive {
		t.Fatal("expected direct contact intent to allow only its selected sensitive fact")
	}
}

func TestProviderEvidenceIncludesStructuredExperienceKind(t *testing.T) {
	environment := createEnvironment(t)
	question := "Is GGCompress a personal project or a job?"
	plan := buildPlan(t, environment, question)
	material, err := Materialize(plan, environment.base)
	if err != nil {
		t.Fatal(err)
	}
	provider := &fakeProvider{build: func(request ProviderRequest) StructuredOutput {
		item := request.Evidence[0]
		return StructuredOutput{Answer: item.Text, Language: request.Language, Claims: []Claim{{Text: item.Text, FactIDs: []domain.FactID{item.FactID}}}}
	}}
	if _, err := NewConstrainedGenerator(provider, New()).Generate(question, plan, material); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(provider.seen.Evidence[0].Text, "personal project") {
		t.Fatalf("selected provider evidence omitted structured kind: %q", provider.seen.Evidence[0].Text)
	}
}

func TestConstrainedGeneratorFallsBackOnProviderFailureAndUnsupportedOutput(t *testing.T) {
	environment := createEnvironment(t)
	plan := buildPlan(t, environment, "Ele sabe Go?")
	material, err := Materialize(plan, environment.base)
	if err != nil {
		t.Fatal(err)
	}
	fallback, err := New().Generate(plan, material)
	if err != nil {
		t.Fatal(err)
	}
	providers := []*fakeProvider{
		{err: errors.New("provider unavailable")},
		{build: func(request ProviderRequest) StructuredOutput {
			return StructuredOutput{Answer: "João is a senior Go architect.", Language: request.Language, Claims: []Claim{{Text: "João is a senior Go architect.", FactIDs: []domain.FactID{request.Evidence[0].FactID}}}}
		}},
	}
	for i, provider := range providers {
		answer, err := NewConstrainedGenerator(provider, New()).Generate("Ele sabe Go?", plan, material)
		if err != nil {
			t.Fatalf("case %d: %v", i, err)
		}
		wantFallback := "provider_error"
		if i == 1 {
			wantFallback = "invalid_provider_output"
		}
		if answer.Text != fallback.Text || answer.Provider != "" || answer.FallbackCode != wantFallback {
			t.Fatalf("case %d did not use deterministic fallback: %#v", i, answer)
		}
	}
}

type waitingProvider struct{}

func (waitingProvider) Name() string    { return "fake-wait" }
func (waitingProvider) Version() string { return "test-v1" }
func (waitingProvider) Generate(ctx context.Context, _ ProviderRequest) (StructuredOutput, error) {
	<-ctx.Done()
	return StructuredOutput{}, ctx.Err()
}

func TestConstrainedGeneratorBoundsProviderWait(t *testing.T) {
	environment := createEnvironment(t)
	plan := buildPlan(t, environment, "Ele sabe Go?")
	material, err := Materialize(plan, environment.base)
	if err != nil {
		t.Fatal(err)
	}
	generator := NewConstrainedGenerator(waitingProvider{}, New())
	generator.timeout = time.Millisecond
	started := time.Now()
	answer, err := generator.Generate("Ele sabe Go?", plan, material)
	if err != nil {
		t.Fatal(err)
	}
	if time.Since(started) > time.Second {
		t.Fatal("provider timeout was not bounded")
	}
	if strings.TrimSpace(answer.Text) == "" {
		t.Fatal("expected deterministic response after timeout")
	}
	if answer.FallbackCode != "provider_timeout" {
		t.Fatalf("fallback code = %q, want provider_timeout", answer.FallbackCode)
	}
}
