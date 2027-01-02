package agent

import (
	"fmt"
	"log/slog"
	"strings"
	"time"

	"ai-agent/internal/confidence"
	"ai-agent/internal/domain"
	"ai-agent/internal/embedding"
	"ai-agent/internal/generation"
	"ai-agent/internal/index"
	"ai-agent/internal/knowledge"
	"ai-agent/internal/ontology"
	"ai-agent/internal/planning"
	"ai-agent/internal/query"
	"ai-agent/internal/ranking"
	"ai-agent/internal/reasoning"
	"ai-agent/internal/retrieval"
)

type Service struct {
	base                  *knowledge.Knowledge
	analyzer              *query.Analyzer
	retriever             *retrieval.HybridRetriever
	ranker                *ranking.Ranker
	reasoner              *reasoning.Reasoner
	planner               *planning.Planner
	constrained           *generation.ConstrainedGenerator
	confidence            *confidence.Calculator
	retrievalFallbackCode string
}

func (s *Service) VectorMetadata() (string, string) {
	vector := s.retriever.Vector()
	if vector == nil {
		return "", ""
	}
	return vector.ModelVersion(), vector.IndexVersion()
}

func (s *Service) GenerationMetadata() (string, string) {
	return s.constrained.ProviderMetadata()
}

func (s *Service) EmbeddingExternal() bool {
	return s.retriever.Vector() != nil && s.retriever.Vector().External()
}

func (s *Service) RetrievalFallbackCode() string { return s.retrievalFallbackCode }

func New() (*Service, error) {
	provider, err := generation.ConfiguredProviderFromEnv()
	if err != nil {
		return nil, fmt.Errorf("configure generation provider: %w", err)
	}
	embedder, err := embedding.ConfiguredEmbedderFromEnv()
	if err != nil {
		return nil, fmt.Errorf("configure embedding provider: %w", err)
	}
	if embedder == nil {
		embedder = embedding.HashEmbedder{Dimensions: 256}
	}
	return NewWithComponents(provider, embedder)
}

func NewWithProvider(provider generation.Provider) (*Service, error) {
	return NewWithComponents(provider, embedding.HashEmbedder{Dimensions: 256})
}

func NewWithComponents(provider generation.Provider, embedder embedding.Embedder) (*Service, error) {
	base, err :=
		knowledge.New()

	if err != nil {
		return nil, err
	}

	currentOntology, err :=
		ontology.New()

	if err != nil {
		return nil, err
	}

	currentIndex, err :=
		index.New(
			base,
			currentOntology,
		)

	if err != nil {
		return nil, err
	}

	analyzer, err :=
		query.NewAnalyzer(
			base,
			currentOntology,
		)

	if err != nil {
		return nil, err
	}

	retriever, err :=
		retrieval.NewHybridRetrieverWithEmbedder(
			base,
			currentIndex,
			embedder,
		)

	retrievalFallbackCode := ""
	if err != nil {
		if !isExternalEmbedder(embedder) {
			return nil, err
		}
		retriever, err = retrieval.NewHybridRetrieverWithEmbedder(base, currentIndex, embedding.HashEmbedder{Dimensions: 256})
		if err != nil {
			return nil, fmt.Errorf("initialize deterministic retrieval fallback: %w", err)
		}
		retrievalFallbackCode = "embedding_index_unavailable"
	}

	ranker, err :=
		ranking.New(base)

	if err != nil {
		return nil, err
	}

	reasoner, err :=
		reasoning.New(base)

	if err != nil {
		return nil, err
	}

	planner, err :=
		planning.New(base)

	if err != nil {
		return nil, err
	}

	return &Service{
		base:                  base,
		analyzer:              analyzer,
		retriever:             retriever,
		ranker:                ranker,
		reasoner:              reasoner,
		planner:               planner,
		constrained:           generation.NewConstrainedGenerator(provider, generation.New()),
		confidence:            confidence.New(),
		retrievalFallbackCode: retrievalFallbackCode,
	}, nil
}

func (s *Service) Answer(
	question string,
) (Result, error) {
	currentExecution, err :=
		s.execute(question)

	if err != nil {
		return Result{}, err
	}

	hasResponse :=
		executionHasResponse(
			currentExecution,
		)

	response := ""

	if hasResponse {
		response =
			currentExecution.answer.Text
	}

	return Result{
		Response:        response,
		HasResponse:     hasResponse,
		Language:        currentExecution.answer.Language,
		Confidence:      currentExecution.confidence.Score,
		ConfidenceLevel: currentExecution.confidence.Level,
		Evidence:        s.evidenceFor(currentExecution.answer.FactIDs, currentExecution.answer.Language),
		Claims:          currentExecution.answer.Claims,
	}, nil
}

func (s *Service) execute(
	question string,
) (execution, error) {
	return s.executeMode(question, retrieval.ModeHybrid)
}

func (s *Service) executeMode(question string, mode retrieval.Mode) (current execution, resultErr error) {
	return s.executeModeWithReranker(question, mode, nil)
}

func (s *Service) executeModeWithReranker(question string, mode retrieval.Mode, learned *ranking.LearnedArtifact) (current execution, resultErr error) {
	started := time.Now()
	var retrievalFallbacks []string
	generationFallback := ""
	providerUsed := false
	embeddingExternal := s.EmbeddingExternal()
	providerName, _ := s.GenerationMetadata()
	defer func() {
		errorCode := ""
		if resultErr != nil {
			errorCode = "execution_error"
			if resultErr == ErrEmptyQuestion {
				errorCode = "empty_question"
			}
		}
		slog.Info("agent request completed",
			"retrieval_mode", mode,
			"embedding_external", embeddingExternal,
			"generation_mode", generationMode(providerName, providerUsed, generationFallback),
			"provider_configured", providerName != "",
			"provider_name", providerName,
			"retrieval_fallbacks", retrievalFallbacks,
			"generation_fallback", generationFallback,
			"latency_ms", time.Since(started).Milliseconds(),
			"error_code", errorCode,
		)
	}()
	question =
		strings.TrimSpace(
			question,
		)

	if question == "" {
		return execution{},
			ErrEmptyQuestion
	}

	currentQuery :=
		s.analyzer.Analyze(
			question,
		)

	retrieved :=
		s.retriever.SearchMode(
			currentQuery,
			80,
			mode,
		)
	if mode != retrieval.ModeLexical && s.retrievalFallbackCode != "" {
		retrieved.Fallbacks = append(retrieved.Fallbacks, s.retrievalFallbackCode)
	}
	retrievalFallbacks = retrieved.Fallbacks

	ranked :=
		s.ranker.Rank(
			retrieved,
			40,
		)
	if learned != nil {
		var err error
		ranked, err = learned.Rerank(ranked)
		if err != nil {
			return execution{}, fmt.Errorf("apply learned reranker: %w", err)
		}
	}

	reasoned :=
		s.reasoner.Reason(
			currentQuery,
			ranked,
		)

	plan :=
		s.planner.Plan(
			reasoned,
		)

	material, err :=
		generation.Materialize(
			plan,
			s.base,
		)

	if err != nil {
		return execution{}, err
	}

	answer, err := s.constrained.Generate(question, plan, material)

	if err != nil {
		return execution{}, err
	}
	if plan.Status == planning.PlanStatusReady {
		if err := generation.ValidateAnswerClaims(answer, plan.FactIDs()); err != nil {
			return execution{}, fmt.Errorf("validate answer claims: %w", err)
		}
	}
	generationFallback = answer.FallbackCode
	providerUsed = answer.Provider != ""

	confidenceInput :=
		confidence.Input{
			Query:     currentQuery,
			Retrieval: retrieved,
			Ranking:   ranked,
			Reasoning: reasoned,
			Plan:      plan,
			Answer:    answer,
		}

	if err :=
		s.confidence.Validate(
			confidenceInput,
		); err != nil {
		return execution{}, err
	}

	confidenceResult :=
		s.confidence.Assess(
			confidenceInput,
		)

	return execution{
		question:   question,
		query:      currentQuery,
		retrieval:  retrieved,
		ranking:    ranked,
		reasoning:  reasoned,
		plan:       plan,
		answer:     answer,
		confidence: confidenceResult,
	}, nil
}

func isExternalEmbedder(embedder embedding.Embedder) bool {
	external, ok := embedder.(interface{ External() bool })
	return ok && external.External()
}

func generationMode(provider string, used bool, fallbackCode string) string {
	if provider == "" {
		return "deterministic"
	}
	if used {
		return "provider"
	}
	if fallbackCode != "" {
		return "deterministic_fallback"
	}
	return "not_invoked"
}

func (s *Service) evidenceFor(ids []domain.FactID, lang domain.Language) []Evidence {
	result := make([]Evidence, 0, len(ids))
	for _, id := range ids {
		fact, found := s.base.Fact(id)
		if !found {
			continue
		}
		result = append(result, Evidence{FactID: id, Statement: fact.Statement.For(lang), Source: fact.Source, ExperienceKind: fact.ExperienceKind})
	}
	return result
}

func executionHasResponse(
	current execution,
) bool {
	if current.plan.Status !=
		planning.PlanStatusReady {
		return false
	}

	if current.reasoning.
		Conclusion.
		Status !=
		reasoning.SupportSupported {
		return false
	}

	if current.answer.Empty() {
		return false
	}

	if current.confidence.Mode !=
		confidence.ModeClaim {
		return false
	}

	return true
}
