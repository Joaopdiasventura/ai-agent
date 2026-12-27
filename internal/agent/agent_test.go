package agent

import (
	"context"
	"errors"
	"strings"
	"sync"
	"testing"

	"ai-agent/internal/confidence"
	"ai-agent/internal/domain"
	"ai-agent/internal/embedding"
	"ai-agent/internal/knowledge"
	"ai-agent/internal/planning"
	"ai-agent/internal/reasoning"
)

type failedExternalEmbedder struct{}

func (failedExternalEmbedder) ModelVersion() string { return "test-remote-v1" }
func (failedExternalEmbedder) External() bool       { return true }
func (failedExternalEmbedder) Embed(context.Context, string) ([]float64, error) {
	return nil, errors.New("remote embedding unavailable")
}

func TestExternalEmbeddingIndexFailureFallsBackToLocalIndex(t *testing.T) {
	service, err := NewWithComponents(nil, failedExternalEmbedder{})
	if err != nil {
		t.Fatal(err)
	}
	if service.EmbeddingExternal() {
		t.Fatal("failed external embedder should not be reported as active")
	}
	model, version := service.VectorMetadata()
	if model != (embedding.HashEmbedder{Dimensions: 256}).ModelVersion() || version == "" {
		t.Fatalf("expected local fallback metadata, got model=%q index=%q", model, version)
	}
	if service.RetrievalFallbackCode() != "embedding_index_unavailable" {
		t.Fatalf("unexpected startup fallback code %q", service.RetrievalFallbackCode())
	}
	debug, err := service.Debug("Does João know Go?")
	if err != nil {
		t.Fatal(err)
	}
	if len(debug.Retrieval.Fallbacks) != 1 || debug.Retrieval.Fallbacks[0] != "embedding_index_unavailable" {
		t.Fatalf("startup fallback missing from request diagnostics: %v", debug.Retrieval.Fallbacks)
	}
}

func createService(
	t *testing.T,
) *Service {
	t.Helper()

	service, err :=
		NewWithProvider(nil)

	if err != nil {
		t.Fatal(err)
	}

	return service
}

func TestServiceBuilds(
	t *testing.T,
) {
	for _, key := range []string{"AI_AGENT_LLM_API_KEY", "AI_AGENT_LLM_MODEL", "AI_AGENT_LLM_ENDPOINT", "AI_AGENT_EMBEDDING_API_KEY", "AI_AGENT_EMBEDDING_MODEL", "AI_AGENT_EMBEDDING_ENDPOINT"} {
		t.Setenv(key, "")
	}
	service :=
		createService(t)

	if service == nil {
		t.Fatal(
			"expected service",
		)
	}
}

func TestGenerationModeDiagnosticsDistinguishFallbackFromAbstention(t *testing.T) {
	if got := generationMode("", false, ""); got != "deterministic" {
		t.Fatalf("unset provider mode = %q", got)
	}
	if got := generationMode("fake", true, ""); got != "provider" {
		t.Fatalf("successful provider mode = %q", got)
	}
	if got := generationMode("fake", false, "provider_error"); got != "deterministic_fallback" {
		t.Fatalf("provider failure mode = %q", got)
	}
	if got := generationMode("fake", false, ""); got != "not_invoked" {
		t.Fatalf("provider not invoked mode = %q", got)
	}
}

func TestServiceRejectsInvalidExplicitProviderConfiguration(t *testing.T) {
	t.Setenv("AI_AGENT_LLM_API_KEY", "test-secret")
	t.Setenv("AI_AGENT_LLM_MODEL", "")
	t.Setenv("AI_AGENT_LLM_ENDPOINT", "")
	t.Setenv("AI_AGENT_EMBEDDING_API_KEY", "")
	t.Setenv("AI_AGENT_EMBEDDING_MODEL", "")
	t.Setenv("AI_AGENT_EMBEDDING_ENDPOINT", "")
	service, err := New()
	if err == nil || service != nil {
		t.Fatal("expected invalid partial LLM configuration to fail initialization")
	}
	if strings.Contains(err.Error(), "test-secret") {
		t.Fatalf("initialization error exposed credential: %v", err)
	}
	t.Setenv("AI_AGENT_LLM_API_KEY", "")
	t.Setenv("AI_AGENT_EMBEDDING_API_KEY", "")
	t.Setenv("AI_AGENT_EMBEDDING_MODEL", "partial-model")
	service, err = New()
	if err == nil || service != nil {
		t.Fatal("expected invalid partial embedding configuration to fail initialization")
	}
	t.Setenv("AI_AGENT_EMBEDDING_API_KEY", "test-secret")
	t.Setenv("AI_AGENT_EMBEDDING_ENDPOINT", "https://user:test-secret@invalid.example/v1/embeddings")
	service, err = New()
	if err == nil || service != nil || strings.Contains(err.Error(), "test-secret") {
		t.Fatalf("expected malformed embedding endpoint to fail without exposing credentials: service=%v err=%v", service, err)
	}
}

func TestEmptyQuestionFails(
	t *testing.T,
) {
	service :=
		createService(t)

	_, err :=
		service.Answer("   ")

	if !errors.Is(
		err,
		ErrEmptyQuestion,
	) {
		t.Fatalf(
			"expected ErrEmptyQuestion, got %v",
			err,
		)
	}
}

func TestEmailAnswer(
	t *testing.T,
) {
	service :=
		createService(t)

	result, err :=
		service.Answer(
			"Qual o email do João?",
		)

	if err != nil {
		t.Fatal(err)
	}

	if !result.HasResponse {
		t.Fatal(
			"expected response",
		)
	}

	if result.Language !=
		domain.LanguagePortuguese {
		t.Fatalf(
			"expected portuguese, got %s",
			result.Language,
		)
	}

	if !strings.Contains(
		strings.ToLower(
			result.Response,
		),
		"@",
	) {
		t.Fatalf(
			"expected email, got %q",
			result.Response,
		)
	}
}

func TestRoleParaphraseAndCompoundAnswerKeepRequestedEvidence(t *testing.T) {
	service := createService(t)
	role, err := service.Debug("What position did João hold at uFind Tecnologia?")
	if err != nil {
		t.Fatal(err)
	}
	if !containsEvidenceID(role.Result.EvidenceIDs(), "experience-ufind-role") {
		t.Fatalf("role paraphrase omitted the role fact: %v", role.Result.EvidenceIDs())
	}
	compound, err := service.Debug("Qual cargo ele teve na uFind e que tecnologia Go aparece no projeto GGCompress?")
	if err != nil {
		t.Fatal(err)
	}
	for _, expected := range []domain.FactID{"experience-ufind-role", "project-ggcompress-go"} {
		if !containsEvidenceID(compound.Result.EvidenceIDs(), expected) {
			t.Errorf("compound answer omitted %s: %v", expected, compound.Result.EvidenceIDs())
		}
	}
}

func TestBroadSkillQuestionUsesExplicitSkillFacts(t *testing.T) {
	service := createService(t)
	debug, err := service.Debug("Quais linguagens de programação aparecem entre as habilidades do João?")
	if err != nil {
		t.Fatal(err)
	}
	if len(debug.Result.Evidence) == 0 {
		t.Fatal("expected explicit skill evidence")
	}
	for _, evidence := range debug.Result.Evidence {
		fact, found := service.base.Fact(evidence.FactID)
		if !found || fact.Category != domain.FactCategorySkill {
			t.Errorf("broad skill answer included non-skill evidence %s", evidence.FactID)
		}
	}
}

func TestProjectOverviewDoesNotTreatGenericTitleAsRole(t *testing.T) {
	service := createService(t)
	debug, err := service.Debug("What does the Auronix project do?")
	if err != nil {
		t.Fatal(err)
	}
	if !containsEvidenceID(debug.Result.EvidenceIDs(), "project-auronix-description") {
		t.Fatalf("project overview omitted its summary fact: %v", debug.Result.EvidenceIDs())
	}
	title := service.analyzer.Analyze("What is the title of Auronix?")
	if title.Signals.RoleRequested {
		t.Fatal("generic title wording incorrectly requested a profile role")
	}
}

func TestExperienceKindClassificationUsesProfileMetadataInBothLanguages(t *testing.T) {
	service := createService(t)
	cases := []struct {
		question string
		contains string
		kind     domain.ExperienceKind
	}{
		{question: "Is GGCompress a personal project or a job?", contains: "personal project", kind: domain.ExperienceKindPersonalProject},
		{question: "Is ColmeIA professional experience or a personal project?", contains: "professional experience", kind: domain.ExperienceKindProfessional},
		{question: "A Etec de Guarulhos aparece como local de trabalho ou instituição acadêmica?", contains: "experiência acadêmica", kind: domain.ExperienceKindAcademic},
		{question: "Was Etec de Guarulhos a workplace or an academic institution in João's profile?", contains: "academic experience", kind: domain.ExperienceKindAcademic},
	}
	for _, test := range cases {
		debug, err := service.Debug(test.question)
		if err != nil {
			t.Fatalf("question %q: %v", test.question, err)
		}
		if !debug.Result.HasResponse || !strings.Contains(strings.ToLower(debug.Result.Response), test.contains) {
			t.Errorf("question %q got unsupported classification answer %q; query=%#v plan=%#v", test.question, debug.Result.Response, debug.Query, debug.Plan)
		}
		foundKind := false
		for _, evidence := range debug.Result.Evidence {
			if evidence.ExperienceKind == test.kind {
				foundKind = true
			}
		}
		if !foundKind {
			t.Errorf("question %q did not show kind metadata in its source evidence: %#v", test.question, debug.Result.Evidence)
		}
	}
}

func containsEvidenceID(ids []domain.FactID, wanted domain.FactID) bool {
	for _, id := range ids {
		if id == wanted {
			return true
		}
	}
	return false
}

func TestGoCapabilityAnswer(
	t *testing.T,
) {
	service :=
		createService(t)

	result, err :=
		service.Answer(
			"Ele sabe Go?",
		)

	if err != nil {
		t.Fatal(err)
	}

	if !result.HasResponse {
		t.Fatal(
			"expected response",
		)
	}

	if !strings.Contains(
		result.Response,
		"Go",
	) {
		t.Fatalf(
			"expected Go, got %q",
			result.Response,
		)
	}

	if result.Confidence < 0 ||
		result.Confidence > 1 {
		t.Fatalf(
			"invalid confidence %f",
			result.Confidence,
		)
	}
}

func TestCurrentEmployerAndRoleAnswerIncludesBothFacts(t *testing.T) {
	service := createService(t)
	result, err := service.Answer("Where does João work and what is his current role at ColmeIA?")
	if err != nil {
		t.Fatal(err)
	}
	if !result.HasResponse {
		t.Fatal("expected an answer")
	}
	if !strings.Contains(result.Response, "ColmeIA") || !strings.Contains(result.Response, "Senior Integration Analyst") {
		t.Fatalf("response does not contain current employer and role: %q", result.Response)
	}
	for _, expected := range []domain.FactID{"experience-colmeia-company", "experience-colmeia-role"} {
		if !containsAgentEvidence(result.Evidence, expected) {
			t.Errorf("evidence does not contain %s: %#v", expected, result.EvidenceIDs())
		}
	}
}

func TestUnsupportedAndOutOfScopeQuestionsAbstain(t *testing.T) {
	service := createService(t)
	for _, question := range []string{"Does João have a master's degree?", "What is the capital of France?"} {
		result, err := service.Answer(question)
		if err != nil {
			t.Fatalf("Answer(%q): %v", question, err)
		}
		if result.HasResponse || len(result.Evidence) != 0 {
			t.Errorf("Answer(%q) = %#v, want abstention without evidence", question, result)
		}
	}
}

func containsAgentEvidence(evidence []Evidence, want domain.FactID) bool {
	for _, current := range evidence {
		if current.FactID == want {
			return true
		}
	}
	return false
}

func TestUnknownCapabilityHasNoResponse(
	t *testing.T,
) {
	service :=
		createService(t)

	result, err :=
		service.Answer(
			"Ele sabe Rust?",
		)

	if err != nil {
		t.Fatal(err)
	}

	if result.HasResponse {
		t.Fatalf(
			"expected no response, got %q",
			result.Response,
		)
	}

	if result.Response != "" {
		t.Fatalf(
			"expected empty public response, got %q",
			result.Response,
		)
	}
}

func TestUnknownQueryHasNoResponse(
	t *testing.T,
) {
	service :=
		createService(t)

	result, err :=
		service.Answer(
			"xyzabc123",
		)

	if err != nil {
		t.Fatal(err)
	}

	if result.HasResponse {
		t.Fatalf(
			"expected no response, got %q",
			result.Response,
		)
	}
}

func TestEnglishKafkaAnswer(
	t *testing.T,
) {
	service :=
		createService(t)

	result, err :=
		service.Answer(
			"Where did João use Kafka?",
		)

	if err != nil {
		t.Fatal(err)
	}

	if !result.HasResponse {
		t.Fatal(
			"expected response",
		)
	}

	if result.Language !=
		domain.LanguageEnglish {
		t.Fatalf(
			"expected english, got %s",
			result.Language,
		)
	}

	if !strings.Contains(
		result.Response,
		"Kafka",
	) {
		t.Fatalf(
			"expected Kafka, got %q",
			result.Response,
		)
	}

	if !strings.Contains(
		result.Response,
		"X Tube",
	) {
		t.Fatalf(
			"expected X Tube, got %q",
			result.Response,
		)
	}
}

func TestDebugContainsEntirePipeline(
	t *testing.T,
) {
	service :=
		createService(t)

	debug, err :=
		service.Debug(
			"Qual projeto melhor demonstra concorrência?",
		)

	if err != nil {
		t.Fatal(err)
	}

	if debug.Question == "" {
		t.Fatal(
			"expected question",
		)
	}

	if debug.Query.Original == "" {
		t.Fatal(
			"expected analyzed query",
		)
	}

	if len(
		debug.Retrieval.Rankings,
	) == 0 {
		t.Fatal(
			"expected retrieval rankings",
		)
	}

	if len(
		debug.Ranking.Candidates,
	) == 0 {
		t.Fatal(
			"expected ranked candidates",
		)
	}

	if debug.Reasoning.
		Conclusion.
		Type ==
		reasoning.ConclusionUnknown {
		t.Fatal(
			"expected reasoning conclusion",
		)
	}

	if debug.Plan.Type ==
		planning.PlanTypeUnknown {
		t.Fatal(
			"expected answer plan",
		)
	}

	if debug.Generation.Empty() {
		t.Fatal(
			"expected generated answer",
		)
	}

	if len(
		debug.Confidence.Signals,
	) == 0 {
		t.Fatal(
			"expected confidence signals",
		)
	}
}

func TestDebugComparisonChoosesGGCompress(
	t *testing.T,
) {
	service :=
		createService(t)

	debug, err :=
		service.Debug(
			"Qual projeto melhor demonstra concorrência?",
		)

	if err != nil {
		t.Fatal(err)
	}

	group, found :=
		debug.Reasoning.TopGroup()

	if !found {
		t.Fatal(
			"expected project group",
		)
	}

	if group.EntityID !=
		knowledge.EntityGGCompress {
		t.Fatalf(
			"expected ggcompress, got %s",
			group.EntityID,
		)
	}

	lead, found :=
		debug.Plan.Section(
			planning.SectionLead,
		)

	if !found ||
		len(lead.Items) == 0 {
		t.Fatal(
			"expected lead section",
		)
	}

	if lead.Items[0].EntityID !=
		knowledge.EntityGGCompress {
		t.Fatalf(
			"expected ggcompress plan winner, got %s",
			lead.Items[0].EntityID,
		)
	}
}

func TestDebugUnknownCapabilityShowsAbstention(
	t *testing.T,
) {
	service :=
		createService(t)

	debug, err :=
		service.Debug(
			"Ele sabe Rust?",
		)

	if err != nil {
		t.Fatal(err)
	}

	if debug.Result.HasResponse {
		t.Fatal(
			"expected public refusal",
		)
	}

	if debug.Plan.Status !=
		planning.PlanStatusAbstain {
		t.Fatalf(
			"expected abstain plan, got %s",
			debug.Plan.Status,
		)
	}

	if debug.Reasoning.
		Conclusion.
		Status !=
		reasoning.SupportInsufficientEvidence {
		t.Fatalf(
			"expected insufficient evidence, got %s",
			debug.Reasoning.
				Conclusion.
				Status,
		)
	}

	if debug.Confidence.Mode !=
		confidence.ModeAbstention {
		t.Fatalf(
			"expected abstention confidence, got %s",
			debug.Confidence.Mode,
		)
	}

	if debug.Generation.Empty() {
		t.Fatal(
			"debug should preserve generated abstention explanation",
		)
	}

	if len(
		debug.Generation.FactIDs,
	) != 0 {
		t.Fatalf(
			"expected no factual claims, got %v",
			debug.Generation.FactIDs,
		)
	}
}

func TestDebugAndAnswerAreConsistent(
	t *testing.T,
) {
	service :=
		createService(t)

	question :=
		"Ele sabe Go?"

	result, err :=
		service.Answer(
			question,
		)

	if err != nil {
		t.Fatal(err)
	}

	debug, err :=
		service.Debug(
			question,
		)

	if err != nil {
		t.Fatal(err)
	}

	if result.Response !=
		debug.Result.Response {
		t.Fatalf(
			"response mismatch: %q != %q",
			result.Response,
			debug.Result.Response,
		)
	}

	if result.HasResponse !=
		debug.Result.HasResponse {
		t.Fatal(
			"has response mismatch",
		)
	}

	if result.Language !=
		debug.Result.Language {
		t.Fatal(
			"language mismatch",
		)
	}

	if result.Confidence !=
		debug.Result.Confidence {
		t.Fatalf(
			"confidence mismatch: %f != %f",
			result.Confidence,
			debug.Result.Confidence,
		)
	}
}

func TestServiceIsStatelessBetweenRequests(
	t *testing.T,
) {
	service :=
		createService(t)

	first, err :=
		service.Answer(
			"Me fale sobre o GGCompress",
		)

	if err != nil {
		t.Fatal(err)
	}

	if !first.HasResponse {
		t.Fatal(
			"expected first response",
		)
	}

	second, err :=
		service.Answer(
			"Me fale sobre o Auronix",
		)

	if err != nil {
		t.Fatal(err)
	}

	if !second.HasResponse {
		t.Fatal(
			"expected second response",
		)
	}

	if !strings.Contains(
		first.Response,
		"GGCompress",
	) {
		t.Fatalf(
			"expected GGCompress, got %q",
			first.Response,
		)
	}

	if !strings.Contains(
		second.Response,
		"Auronix",
	) {
		t.Fatalf(
			"expected Auronix, got %q",
			second.Response,
		)
	}

	if strings.HasPrefix(
		second.Response,
		"Sobre GGCompress",
	) {
		t.Fatalf(
			"previous request leaked into second response: %q",
			second.Response,
		)
	}
}

func TestRepeatedCallsAreDeterministic(
	t *testing.T,
) {
	service :=
		createService(t)

	question :=
		"Qual projeto melhor demonstra concorrência?"

	first, err :=
		service.Answer(
			question,
		)

	if err != nil {
		t.Fatal(err)
	}

	for index := 0; index < 10; index++ {
		current, err :=
			service.Answer(
				question,
			)

		if err != nil {
			t.Fatal(err)
		}

		if current.Response !=
			first.Response {
			t.Fatalf(
				"non deterministic response at iteration %d",
				index,
			)
		}

		if current.HasResponse !=
			first.HasResponse {
			t.Fatalf(
				"non deterministic support at iteration %d",
				index,
			)
		}

		if current.Confidence !=
			first.Confidence {
			t.Fatalf(
				"non deterministic confidence at iteration %d",
				index,
			)
		}
	}
}

func TestConcurrentCalls(
	t *testing.T,
) {
	service :=
		createService(t)

	questions := []string{
		"Ele sabe Go?",
		"Qual projeto melhor demonstra concorrência?",
		"Where did João use Kafka?",
		"Me fale sobre o GGCompress",
		"Qual o email do João?",
	}

	var waitGroup sync.WaitGroup

	errChannel :=
		make(
			chan error,
			len(questions),
		)

	for _, question := range questions {
		waitGroup.Add(1)

		go func(
			value string,
		) {
			defer waitGroup.Done()

			result, err :=
				service.Answer(value)

			if err != nil {
				errChannel <- err
				return
			}

			if !result.HasResponse {
				errChannel <- errors.New(
					"expected supported response",
				)
			}
		}(question)
	}

	waitGroup.Wait()

	close(errChannel)

	for err := range errChannel {
		t.Fatal(err)
	}
}

func TestResultConfidenceIsNormalized(
	t *testing.T,
) {
	service :=
		createService(t)

	questions := []string{
		"Ele sabe Go?",
		"Ele sabe Rust?",
		"Where did João use Kafka?",
		"Qual projeto melhor demonstra concorrência?",
		"Me fale sobre o GGCompress",
		"xyzabc123",
	}

	for _, question := range questions {
		result, err :=
			service.Answer(
				question,
			)

		if err != nil {
			t.Fatal(err)
		}

		if result.Confidence < 0 ||
			result.Confidence > 1 {
			t.Fatalf(
				"question %q produced invalid confidence %f",
				question,
				result.Confidence,
			)
		}
	}
}

func TestSupportedAnswerUsesClaimConfidence(
	t *testing.T,
) {
	service :=
		createService(t)

	debug, err :=
		service.Debug(
			"Ele sabe Go?",
		)

	if err != nil {
		t.Fatal(err)
	}

	if !debug.Result.HasResponse {
		t.Fatal(
			"expected supported answer",
		)
	}

	if debug.Confidence.Mode !=
		confidence.ModeClaim {
		t.Fatalf(
			"expected claim confidence, got %s",
			debug.Confidence.Mode,
		)
	}
}

func TestUnknownAgeAbstains(
	t *testing.T,
) {
	service := createService(t)

	debug, err := service.Debug("quantos anos tem João?")

	if err != nil {
		t.Fatal(err)
	}

	if debug.Result.HasResponse {
		t.Fatalf("expected no public response, got %q", debug.Result.Response)
	}

	if debug.Reasoning.Conclusion.Status != reasoning.SupportInsufficientEvidence {
		t.Fatalf("expected insufficient evidence, got %s", debug.Reasoning.Conclusion.Status)
	}

	if debug.Plan.Status != planning.PlanStatusAbstain {
		t.Fatalf("expected abstain, got %s", debug.Plan.Status)
	}

	if len(debug.Generation.FactIDs) != 0 {
		t.Fatalf("expected no generated facts, got %v", debug.Generation.FactIDs)
	}
}

func TestUnknownLanguagePreferenceAbstains(
	t *testing.T,
) {
	service := createService(t)

	result, err := service.Answer("João tem preferência de linguagem?")

	if err != nil {
		t.Fatal(err)
	}

	if result.HasResponse {
		t.Fatalf("expected no response, got %q", result.Response)
	}
}

func TestProgrammingLanguageList(
	t *testing.T,
) {
	service := createService(t)

	debug, err := service.Debug("Quais linguagens ele sabe?")

	if err != nil {
		t.Fatal(err)
	}

	if !debug.Result.HasResponse {
		t.Fatal("expected response")
	}

	if debug.Query.Intent != domain.IntentList {
		t.Fatalf("expected list intent, got %s", debug.Query.Intent)
	}

	for _, expected := range []string{"JavaScript", "TypeScript", "Java", "Go"} {
		if !strings.Contains(debug.Result.Response, expected) {
			t.Fatalf("expected %s in %q", expected, debug.Result.Response)
		}
	}

	for _, forbidden := range []string{"Português", "Inglês"} {
		if strings.Contains(debug.Result.Response, forbidden) {
			t.Fatalf("did not expect %s in %q", forbidden, debug.Result.Response)
		}
	}
}

func TestFrameworkList(
	t *testing.T,
) {
	service := createService(t)

	result, err := service.Answer("Quais frameworks ele sabe?")

	if err != nil {
		t.Fatal(err)
	}

	if !result.HasResponse {
		t.Fatal("expected response")
	}

	for _, expected := range []string{"Angular", "React", "Next.js", "Spring Boot", "NestJS"} {
		if !strings.Contains(result.Response, expected) {
			t.Fatalf("expected %s in %q", expected, result.Response)
		}
	}

	for _, forbidden := range []string{"PostgreSQL", "MongoDB", "JavaScript", "TypeScript"} {
		if strings.Contains(result.Response, forbidden) {
			t.Fatalf("did not expect %s in %q", forbidden, result.Response)
		}
	}
}

func TestTechnologyList(
	t *testing.T,
) {
	service := createService(t)

	result, err := service.Answer("quais tecnologias ele sabe?")

	if err != nil {
		t.Fatal(err)
	}

	if !result.HasResponse {
		t.Fatal("expected response")
	}

	for _, expected := range []string{"Java", "Go", "Docker"} {
		if !strings.Contains(result.Response, expected) {
			t.Fatalf("expected %s in %q", expected, result.Response)
		}
	}
}

func TestKnownTechnologyListUsesExplicitSkillFacts(t *testing.T) {
	service := createService(t)
	result, err := service.Answer("Quais tecnologias João sabe?")
	if err != nil {
		t.Fatal(err)
	}
	if !result.HasResponse {
		t.Fatal("expected response")
	}
	for _, expected := range []string{"Java", "Go", "Docker"} {
		if !strings.Contains(result.Response, expected) {
			t.Errorf("expected %s in %q", expected, result.Response)
		}
	}
	for _, evidence := range result.Evidence {
		if !strings.HasPrefix(string(evidence.FactID), "skill-") {
			t.Errorf("broad known-technology list used non-skill evidence %s", evidence.FactID)
		}
	}
}

func TestFuzzyTechnologyCapabilities(
	t *testing.T,
) {
	service := createService(t)

	cases := map[string]string{
		"ele sabe kubernts?":     "Kubernetes",
		"ele sabe dcker?":        "Docker",
		"ele sabe dockr?":        "Docker",
		"ele sabe jva?":          "Java",
		"ele sabe javascrit?":    "JavaScript",
		"ele sabe typescrit?":    "TypeScript",
		"ele sabe nodjs?":        "Node.js",
		"ele sabe postgre?":      "PostgreSQL",
		"Does João know Docker?": "Docker",
	}

	for question, expected := range cases {
		result, err := service.Answer(question)

		if err != nil {
			t.Fatal(err)
		}

		if !result.HasResponse {
			t.Fatalf("question %q expected response", question)
		}

		if !strings.Contains(result.Response, expected) {
			t.Fatalf("question %q expected %s in %q", question, expected, result.Response)
		}
	}
}

func TestAbstractCapabilities(
	t *testing.T,
) {
	service := createService(t)

	for _, question := range []string{"ele sabe backend?", "ele sabe fulstack?"} {
		result, err := service.Answer(question)

		if err != nil {
			t.Fatal(err)
		}

		if !result.HasResponse {
			t.Fatalf("question %q expected response", question)
		}
	}
}

func TestHumanLanguageList(
	t *testing.T,
) {
	service := createService(t)

	result, err := service.Answer("quais idiomas ele fala?")

	if err != nil {
		t.Fatal(err)
	}

	if !result.HasResponse {
		t.Fatal("expected response")
	}

	for _, expected := range []string{"Português", "Inglês"} {
		if !strings.Contains(result.Response, expected) {
			t.Fatalf("expected %s in %q", expected, result.Response)
		}
	}

	for _, forbidden := range []string{"Java", "Go", "JavaScript"} {
		if strings.Contains(result.Response, forbidden) {
			t.Fatalf("did not expect %s in %q", forbidden, result.Response)
		}
	}
}

func TestEnglishListsAndUnknownAge(
	t *testing.T,
) {
	service := createService(t)

	for _, question := range []string{
		"What programming languages does João know?",
		"Which frameworks does João know?",
	} {
		result, err := service.Answer(question)

		if err != nil {
			t.Fatal(err)
		}

		if !result.HasResponse {
			t.Fatalf("question %q expected response", question)
		}
	}

	result, err := service.Answer("How old is João?")

	if err != nil {
		t.Fatal(err)
	}

	if result.HasResponse {
		t.Fatalf("expected no response, got %q", result.Response)
	}
}
