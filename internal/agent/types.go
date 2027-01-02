package agent

import (
	"ai-agent/internal/confidence"
	"ai-agent/internal/domain"
	"ai-agent/internal/generation"
	"ai-agent/internal/planning"
	"ai-agent/internal/ranking"
	"ai-agent/internal/reasoning"
	"ai-agent/internal/retrieval"
)

type Result struct {
	Response        string             `json:"response"`
	HasResponse     bool               `json:"has_response"`
	Language        domain.Language    `json:"language"`
	Confidence      float64            `json:"confidence"`
	ConfidenceLevel confidence.Level   `json:"confidence_level"`
	Evidence        []Evidence         `json:"evidence,omitempty"`
	Claims          []generation.Claim `json:"claims,omitempty"`
}

type Evidence struct {
	FactID         domain.FactID         `json:"fact_id"`
	Statement      string                `json:"statement"`
	Source         string                `json:"source"`
	ExperienceKind domain.ExperienceKind `json:"experience_kind,omitempty"`
}

func (r Result) EvidenceIDs() []domain.FactID {
	ids := make([]domain.FactID, 0, len(r.Evidence))
	for _, evidence := range r.Evidence {
		ids = append(ids, evidence.FactID)
	}
	return ids
}

type execution struct {
	question   string
	query      domain.Query
	retrieval  retrieval.Result
	ranking    ranking.Result
	reasoning  reasoning.Result
	plan       planning.Plan
	answer     generation.Answer
	confidence confidence.Result
}
