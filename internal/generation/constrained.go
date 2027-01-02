package generation

import (
	"context"
	"errors"
	"strings"
	"time"

	"ai-agent/internal/domain"
	textlanguage "ai-agent/internal/language"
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
		evidence = append(evidence, Evidence{FactID: id, Text: providerEvidenceText(fact, outputLanguage(plan.Language))})
	}
	ctx, cancel := context.WithTimeout(context.Background(), g.timeout)
	defer cancel()
	output, err := g.provider.Generate(ctx, ProviderRequest{Question: question, Language: outputLanguage(plan.Language), Evidence: evidence})
	fallbackCode := ""
	if err == nil {
		if validationErr := ValidateOutput(output, outputLanguage(plan.Language), evidence); validationErr == nil {
			ids := make([]domain.FactID, 0)
			for _, claim := range output.Claims {
				for _, id := range claim.FactIDs {
					ids = appendFactID(ids, id)
				}
			}
			return Answer{Text: strings.TrimSpace(output.Answer), Language: output.Language, FactIDs: ids, Claims: append([]Claim(nil), output.Claims...), Provider: g.provider.Name() + "/" + g.provider.Version()}, nil
		} else {
			fallbackCode = "invalid_provider_output"
		}
	} else if errors.Is(err, context.DeadlineExceeded) {
		fallbackCode = "provider_timeout"
	} else {
		fallbackCode = "provider_error"
	}
	answer, fallbackErr := g.fallback.Generate(plan, material)
	if fallbackErr != nil {
		return Answer{}, fallbackErr
	}
	answer.FallbackCode = fallbackCode
	return answer, nil
}

// ValidateAnswerClaims checks claim structure and that every citation belongs
// to the evidence selected for this request. It checks provenance, not semantic
// entailment; provider output also passes ValidateOutput's lexical support test.
func ValidateAnswerClaims(answer Answer, selected []domain.FactID) error {
	if len(answer.Claims) == 0 {
		if len(answer.FactIDs) != 0 {
			return errors.New("answer citations have no claim mapping")
		}
		if strings.TrimSpace(answer.Text) != "" {
			return errors.New("non-empty answer has no factual claim mapping")
		}
		return nil
	}
	allowed := make(map[domain.FactID]struct{}, len(selected))
	for _, id := range selected {
		allowed[id] = struct{}{}
	}
	seen := make(map[domain.FactID]struct{}, len(answer.FactIDs))
	var parts []string
	for _, claim := range answer.Claims {
		if strings.TrimSpace(claim.Text) == "" || len(claim.FactIDs) == 0 {
			return errors.New("each answer claim needs text and evidence IDs")
		}
		parts = append(parts, strings.TrimSpace(claim.Text))
		claimSeen := make(map[domain.FactID]struct{}, len(claim.FactIDs))
		for _, id := range claim.FactIDs {
			if _, ok := allowed[id]; !ok {
				return errors.New("answer claim cites evidence outside the selected set")
			}
			if _, duplicate := claimSeen[id]; duplicate {
				return errors.New("answer claim contains duplicate evidence IDs")
			}
			claimSeen[id] = struct{}{}
			seen[id] = struct{}{}
		}
	}
	if strings.TrimSpace(answer.Text) != strings.Join(parts, " ") {
		return errors.New("answer text does not match its structured claims")
	}
	if len(seen) != len(answer.FactIDs) {
		return errors.New("answer citation summary does not match its claims")
	}
	for _, id := range answer.FactIDs {
		if _, ok := seen[id]; !ok {
			return errors.New("answer citation summary does not match its claims")
		}
	}
	return nil
}

func providerEvidenceText(fact domain.Fact, language domain.Language) string {
	statement := strings.TrimSpace(fact.Statement.For(language))
	if fact.ExperienceKind == "" {
		return statement
	}
	kind, found := experienceKindLabel(fact.ExperienceKind, language)
	if !found {
		return statement
	}
	if language == domain.LanguagePortuguese {
		return "Classificação do perfil: " + kind + ". " + statement
	}
	return "Profile classification: " + kind + ". " + statement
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
		if detected := textlanguage.DetectLanguage(claim.Text); detected.IsSupported() && detected != language {
			return errors.New("claim text does not match the requested language")
		}
		claimTerms := textlanguage.ContentTerms(textlanguage.Tokenize(claim.Text), language)
		if len(claimTerms) == 0 {
			return errors.New("claim has no factual content terms")
		}
		support := make(map[string]struct{})
		seenIDs := make(map[domain.FactID]struct{}, len(claim.FactIDs))
		citedTerms := make(map[domain.FactID]map[string]struct{}, len(claim.FactIDs))
		for _, id := range claim.FactIDs {
			text, exists := allowed[id]
			if !exists {
				return errors.New("claim cites evidence outside the selected set")
			}
			if _, duplicate := seenIDs[id]; duplicate {
				return errors.New("claim contains duplicate evidence IDs")
			}
			seenIDs[id] = struct{}{}
			factTerms := make(map[string]struct{})
			for _, term := range textlanguage.ContentTerms(textlanguage.Tokenize(text), language) {
				canonical := canonicalSupportTerm(term)
				support[canonical] = struct{}{}
				factTerms[canonical] = struct{}{}
			}
			citedTerms[id] = factTerms
		}
		claimSet := make(map[string]struct{}, len(claimTerms))
		for _, term := range claimTerms {
			canonical := canonicalSupportTerm(term)
			if _, exists := support[canonical]; !exists {
				return errors.New("claim contains factual terms absent from cited evidence")
			}
			claimSet[canonical] = struct{}{}
		}
		for id, factTerms := range citedTerms {
			contributes := false
			for term := range factTerms {
				if _, exists := claimSet[term]; !exists {
					continue
				}
				uniqueToFact := true
				for otherID, otherTerms := range citedTerms {
					if otherID == id {
						continue
					}
					if _, shared := otherTerms[term]; shared {
						uniqueToFact = false
						break
					}
				}
				if uniqueToFact || len(citedTerms) == 1 {
					contributes = true
					break
				}
			}
			if !contributes {
				return errors.New("each cited fact must contribute distinct claim evidence")
			}
		}
		parts = append(parts, strings.TrimSpace(claim.Text))
	}
	if strings.TrimSpace(output.Answer) != strings.Join(parts, " ") {
		return errors.New("answer contains text outside the cited claims")
	}
	return nil
}

func canonicalSupportTerm(term string) string {
	switch term {
	case "know", "knows", "knowing", "skill", "skills", "use", "uses", "used", "work", "works", "worked", "experienced", "trabalha", "trabalhou", "tem", "possui", "sabe", "conhece", "usou", "usa", "utiliza", "experiencia", "experience":
		return "experience"
	default:
		return term
	}
}
