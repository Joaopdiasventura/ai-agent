package generation

import (
	"context"
	"errors"
	"strings"
	"time"

	"ai-agent/internal/domain"
	"ai-agent/internal/planning"
)

const PromptVersion = "evidence-json-v1"

type Evidence struct {
	FactID domain.FactID `json:"fact_id"`
	Text   string        `json:"text"`
}

type Claim struct {
	Text    string          `json:"text"`
	FactIDs []domain.FactID `json:"fact_ids"`
}

type StructuredOutput struct {
	Answer   string          `json:"answer"`
	Language domain.Language `json:"language"`
	Claims   []Claim         `json:"claims"`
}

type ProviderRequest struct {
	Question string          `json:"question"`
	Language domain.Language `json:"language"`
	Evidence []Evidence      `json:"evidence"`
}

type Provider interface {
	Name() string
	Version() string
	Generate(context.Context, ProviderRequest) (StructuredOutput, error)
}

type ConstrainedGenerator struct {
	provider Provider
	fallback *Generator
	timeout  time.Duration
}

func (g *ConstrainedGenerator) ProviderMetadata() (string, string) {
	if g.provider == nil {
		return "", ""
	}
	return g.provider.Name(), g.provider.Version()
}

func NewConstrainedGenerator(provider Provider, fallback *Generator) *ConstrainedGenerator {
	return &ConstrainedGenerator{provider: provider, fallback: fallback, timeout: 8 * time.Second}
}

func (g *ConstrainedGenerator) Generate(question string, plan planning.Plan, material Material) (Answer, error) {
	if err := material.Validate(plan); err != nil {
		return Answer{}, err
	}
	if plan.Status == planning.PlanStatusAbstain || g.provider == nil {
		return g.fallback.Generate(plan, material)
	}
	evidence := make([]Evidence, 0, len(plan.FactIDs()))
	for _, id := range plan.FactIDs() {
		fact, found := material.Fact(id)
		if !found {
			return Answer{}, errors.New("selected evidence is incomplete")
		}
		if fact.Sensitive && plan.Intent != domain.IntentContact {
			continue
		}
		evidence = append(evidence, Evidence{FactID: id, Text: fact.Statement.For(outputLanguage(plan.Language))})
	}
	ctx, cancel := context.WithTimeout(context.Background(), g.timeout)
	defer cancel()
	output, err := g.provider.Generate(ctx, ProviderRequest{Question: question, Language: outputLanguage(plan.Language), Evidence: evidence})
	if err == nil {
		if validationErr := ValidateOutput(output, outputLanguage(plan.Language), evidence); validationErr == nil {
			ids := make([]domain.FactID, 0)
			for _, claim := range output.Claims {
				for _, id := range claim.FactIDs {
					ids = appendFactID(ids, id)
				}
			}
			return Answer{Text: strings.TrimSpace(output.Answer), Language: output.Language, FactIDs: ids, Provider: g.provider.Name() + "/" + g.provider.Version()}, nil
		}
	}
	answer, fallbackErr := g.fallback.Generate(plan, material)
	if fallbackErr != nil {
		return Answer{}, fallbackErr
	}
	return answer, nil
}

func ValidateOutput(output StructuredOutput, language domain.Language, selected []Evidence) error {
	if output.Language != language || strings.TrimSpace(output.Answer) == "" || len(output.Claims) == 0 {
		return errors.New("answer language, text, or claims are invalid")
	}
	allowed := make(map[domain.FactID]string, len(selected))
	for _, evidence := range selected {
		allowed[evidence.FactID] = evidence.Text
	}
	var parts []string
	for _, claim := range output.Claims {
		if strings.TrimSpace(claim.Text) == "" || len(claim.FactIDs) == 0 {
			return errors.New("each claim needs text and supporting fact IDs")
		}
		for _, id := range claim.FactIDs {
			text, exists := allowed[id]
			if !exists {
				return errors.New("claim cites evidence outside the selected set")
			}
			if !strings.Contains(normalizeClaim(text), normalizeClaim(claim.Text)) {
				return errors.New("cited evidence does not support the claim")
			}
		}
		parts = append(parts, strings.TrimSpace(claim.Text))
	}
	if strings.TrimSpace(output.Answer) != strings.Join(parts, " ") {
		return errors.New("answer contains text outside the cited claims")
	}
	return nil
}

func normalizeClaim(value string) string {
	return strings.Join(strings.Fields(strings.ToLower(value)), " ")
}
