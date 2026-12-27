package agent

import (
	"strings"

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
	base        *knowledge.Knowledge
	analyzer    *query.Analyzer
	retriever   *retrieval.HybridRetriever
	ranker      *ranking.Ranker
	reasoner    *reasoning.Reasoner
	planner     *planning.Planner
	constrained *generation.ConstrainedGenerator
	confidence  *confidence.Calculator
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

func New() (*Service, error) {
	provider, _ := generation.ConfiguredProviderFromEnv()
	embedder, err := embedding.ConfiguredEmbedderFromEnv()
	if err != nil || embedder == nil {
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

	if err != nil {
		return nil, err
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
		base:        base,
		analyzer:    analyzer,
		retriever:   retriever,
		ranker:      ranker,
		reasoner:    reasoner,
		planner:     planner,
		constrained: generation.NewConstrainedGenerator(provider, generation.New()),
		confidence:  confidence.New(),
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
	}, nil
}

func (s *Service) execute(
	question string,
) (execution, error) {
	return s.executeMode(question, retrieval.ModeHybrid)
}

func (s *Service) executeMode(question string, mode retrieval.Mode) (execution, error) {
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

	ranked :=
		s.ranker.Rank(
			retrieved,
			40,
		)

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

func (s *Service) evidenceFor(ids []domain.FactID, lang domain.Language) []Evidence {
	result := make([]Evidence, 0, len(ids))
	for _, id := range ids {
		fact, found := s.base.Fact(id)
		if !found {
			continue
		}
		result = append(result, Evidence{FactID: id, Statement: fact.Statement.For(lang), Source: fact.Source})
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
