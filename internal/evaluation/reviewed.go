package evaluation

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"math/rand"
	"os"
	"sort"
	"strings"
	"time"

	"ai-agent/internal/agent"
	"ai-agent/internal/domain"
	"ai-agent/internal/knowledge"
	"ai-agent/internal/ranking"
	"ai-agent/internal/retrieval"
)

const HumanReviewSchemaVersion = "human-review-v1"

type HumanReviewSet struct {
	SchemaVersion string              `json:"schema_version"`
	Cases         []HumanReviewedCase `json:"cases"`
}

type HumanReviewedCase struct {
	ID            string               `json:"case_id"`
	GroupID       string               `json:"group_id"`
	Split         string               `json:"split"`
	Language      domain.Language      `json:"language"`
	Category      Category             `json:"category"`
	Question      string               `json:"question"`
	Answerability string               `json:"answerability"`
	RelevantIDs   []domain.FactID      `json:"relevant_fact_ids"`
	ReviewStatus  string               `json:"review_status"`
	ReviewerID    string               `json:"reviewer_id"`
	ReviewedAt    string               `json:"reviewed_at"`
	Adjudicated   bool                 `json:"adjudicated"`
	ClaimReviews  []HumanClaimJudgment `json:"claim_reviews"`
}

type HumanClaimJudgment struct {
	SystemVariant string          `json:"system_variant"`
	ClaimText     string          `json:"claim_text"`
	FactIDs       []domain.FactID `json:"fact_ids"`
	Judgment      string          `json:"judgment"`
	ReviewerID    string          `json:"reviewer_id"`
}

type CandidateAnnotationSet struct {
	SchemaVersion string           `json:"schema_version"`
	ReviewStatus  string           `json:"review_status"`
	Cases         []CandidateDraft `json:"cases"`
}

type CandidateDraft struct {
	ID               string               `json:"case_id"`
	GroupID          string               `json:"group_id"`
	Split            string               `json:"split"`
	Language         domain.Language      `json:"language"`
	Category         *Category            `json:"category"`
	ProposedCategory Category             `json:"proposed_category"`
	Question         string               `json:"question"`
	Answerability    string               `json:"answerability"`
	RelevantIDs      []domain.FactID      `json:"relevant_fact_ids"`
	ReviewStatus     string               `json:"review_status"`
	ClaimReviews     []HumanClaimJudgment `json:"claim_reviews"`
	ReviewerID       string               `json:"reviewer_id"`
	ReviewedAt       string               `json:"reviewed_at"`
	Adjudicated      bool                 `json:"adjudicated"`
}

type HumanClaimMetrics struct {
	SystemVariant      string  `json:"system_variant"`
	ProducedClaims     int     `json:"produced_claims"`
	ReviewedClaims     int     `json:"reviewed_claims"`
	UnreviewedClaims   int     `json:"unreviewed_claims"`
	UnmatchedJudgments int     `json:"unmatched_human_judgments"`
	Entailed           int     `json:"entailed"`
	Partial            int     `json:"partial"`
	Contradicted       int     `json:"contradicted"`
	Unsupported        int     `json:"unsupported"`
	EntailmentRate     float64 `json:"human_claim_entailment_rate"`
	ContradictedRate   float64 `json:"human_claim_contradicted_rate"`
	UnsupportedRate    float64 `json:"human_claim_unsupported_rate"`
	ReviewCoverage     float64 `json:"claim_review_coverage"`
}

type ReviewedClaimOutput struct {
	Text        string          `json:"-"`
	FactIDs     []domain.FactID `json:"-"`
	Fingerprint string          `json:"fingerprint"`
}

type HumanReviewEvidence struct {
	FactID    domain.FactID `json:"fact_id"`
	Statement string        `json:"statement"`
}

type ClaimReviewPacket struct {
	CaseID        string                `json:"case_id"`
	GroupID       string                `json:"group_id"`
	Language      domain.Language       `json:"language"`
	Category      Category              `json:"category"`
	Question      string                `json:"question"`
	SystemVariant string                `json:"system_variant"`
	ClaimIndex    int                   `json:"claim_index"`
	ClaimText     string                `json:"claim_text"`
	FactIDs       []domain.FactID       `json:"fact_ids"`
	Evidence      []HumanReviewEvidence `json:"selected_evidence"`
	Judgment      string                `json:"judgment"`
	ReviewerID    string                `json:"reviewer_id"`
}

type ReviewedSystemOutput struct {
	CaseID         string                `json:"case_id"`
	GroupID        string                `json:"group_id"`
	SystemVariant  string                `json:"system_variant"`
	ExpectedAnswer bool                  `json:"expected_answer"`
	ActualAnswer   bool                  `json:"actual_answer"`
	CitedFactIDs   []domain.FactID       `json:"cited_fact_ids,omitempty"`
	Claims         []ReviewedClaimOutput `json:"claims,omitempty"`
	ClaimCount     int                   `json:"claim_count"`
	CitedClaims    int                   `json:"cited_claims"`
	CitationRefs   int                   `json:"citation_references"`
	ValidRefs      int                   `json:"valid_citation_references"`
	Unsupported    int                   `json:"unsupported_claims"`
	ReviewPacket   []ClaimReviewPacket   `json:"-"`
}

type HumanAnswerMetrics struct {
	SystemVariant            string  `json:"system_variant"`
	Cases                    int     `json:"cases"`
	AnswerabilityCorrect     int     `json:"answerability_correct"`
	AnswerabilityAccuracy    float64 `json:"answerability_accuracy"`
	FalseAnswers             int     `json:"false_answers"`
	UnnecessaryAbstentions   int     `json:"unnecessary_abstentions"`
	GoldFactCitationCoverage float64 `json:"gold_fact_citation_coverage"`
	ClaimCitationCoverage    float64 `json:"claim_citation_coverage"`
	CitationValidity         float64 `json:"citation_validity"`
	UnsupportedAnswers       int     `json:"unsupported_answers"`
}

type HumanGroupMetrics struct {
	Key           string               `json:"key"`
	AnswerMetrics []HumanAnswerMetrics `json:"answer_metrics"`
	ClaimMetrics  []HumanClaimMetrics  `json:"human_claim_metrics"`
}

type HumanEvaluationEnvironment struct {
	GoVersion                   string `json:"go_version"`
	OS                          string `json:"os"`
	Architecture                string `json:"architecture"`
	GOMAXPROCS                  int    `json:"gomaxprocs"`
	DefaultEmbedding            string `json:"default_embedding"`
	EmbeddingDimensions         int    `json:"embedding_dimensions"`
	GenerationMode              string `json:"generation_mode"`
	ExternalEmbeddingAuthorized bool   `json:"external_embedding_authorized"`
}

type PairedQualityComparison struct {
	BaselineVariant                string               `json:"baseline_variant"`
	CandidateVariant               string               `json:"candidate_variant"`
	PairedGroups                   int                  `json:"paired_groups_with_reviewed_claims"`
	PrimaryMetric                  string               `json:"primary_metric"`
	EntailmentRateDifference       float64              `json:"entailment_rate_difference"`
	CI95Lower                      float64              `json:"ci95_lower"`
	CI95Upper                      float64              `json:"ci95_upper"`
	FalseAnswerRateDifference      float64              `json:"false_answer_rate_difference"`
	UnsupportedClaimRateDifference float64              `json:"unsupported_or_contradicted_claim_rate_difference"`
	Wins                           int                  `json:"wins_by_group"`
	Regressions                    int                  `json:"regressions_by_group"`
	Ties                           int                  `json:"ties_by_group"`
	CompleteClaimReview            bool                 `json:"all_paired_claims_reviewed"`
	MissingClaimReviews            int                  `json:"missing_or_unmatched_claim_reviews"`
	ByCategory                     []PairedQualitySlice `json:"by_category,omitempty"`
	ByLanguage                     []PairedQualitySlice `json:"by_language,omitempty"`
	ImprovementDemonstrated        bool                 `json:"improvement_demonstrated"`
	Decision                       string               `json:"decision"`
}

type PairedQualitySlice struct {
	Key                 string  `json:"key"`
	PairedGroups        int     `json:"paired_groups"`
	EntailmentDelta     float64 `json:"entailment_rate_difference"`
	Wins                int     `json:"wins"`
	Regressions         int     `json:"regressions"`
	Ties                int     `json:"ties"`
	CompleteClaimReview bool    `json:"all_paired_claims_reviewed"`
	MissingClaimReviews int     `json:"missing_or_unmatched_claim_reviews"`
}

type HumanEvaluationReport struct {
	SchemaVersion           string                     `json:"schema_version"`
	Status                  string                     `json:"status"`
	Reason                  string                     `json:"reason,omitempty"`
	Split                   string                     `json:"split"`
	ReviewSetVersion        string                     `json:"review_set_version"`
	ReviewSetFingerprint    string                     `json:"reviewed_split_fingerprint"`
	Environment             HumanEvaluationEnvironment `json:"environment"`
	ReviewedCases           int                        `json:"reviewed_cases"`
	ReviewedGroups          int                        `json:"reviewed_groups"`
	UnreviewedDrafts        int                        `json:"unreviewed_candidate_drafts_not_scored"`
	PrimaryMetric           string                     `json:"primary_metric"`
	Guardrail               string                     `json:"guardrail"`
	Baseline                *BenchmarkReport           `json:"baseline_metrics,omitempty"`
	HumanClaims             []HumanClaimMetrics        `json:"human_claim_metrics,omitempty"`
	AnswerMetrics           []HumanAnswerMetrics       `json:"answer_metrics,omitempty"`
	Comparisons             []PairedQualityComparison  `json:"paired_comparisons,omitempty"`
	CaseOutputs             []ReviewedSystemOutput     `json:"case_outputs,omitempty"`
	ByCategory              []HumanGroupMetrics        `json:"by_category,omitempty"`
	ByLanguage              []HumanGroupMetrics        `json:"by_language,omitempty"`
	RerankerStatus          string                     `json:"learned_reranker_status"`
	Reranker                *RerankerExperiment        `json:"learned_reranker,omitempty"`
	SemanticEmbeddingStatus string                     `json:"semantic_embedding_status"`
	SemanticEmbeddingModel  string                     `json:"semantic_embedding_model,omitempty"`
	SemanticEmbedding       *BenchmarkReport           `json:"semantic_embedding_metrics,omitempty"`
	Notes                   []string                   `json:"notes"`
}

type ClaimJudgmentCounts struct {
	Entailed     int
	Partial      int
	Contradicted int
	Unsupported  int
}

type groupClaimCounts struct {
	groupID            string
	baseClaims         ClaimJudgmentCounts
	candidateClaims    ClaimJudgmentCounts
	baseAnswers        int
	candidateAnswers   int
	baseFalse          int
	candidateFalse     int
	unanswerable       int
	baseProduced       int
	candidateProduced  int
	baseUnmatched      int
	candidateUnmatched int
}

func LoadHumanReviewSet(path string) (HumanReviewSet, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return HumanReviewSet{}, err
	}
	decoder := json.NewDecoder(bytes.NewReader(data))
	decoder.DisallowUnknownFields()
	var set HumanReviewSet
	if err := decoder.Decode(&set); err != nil {
		return HumanReviewSet{}, fmt.Errorf("decode human review set: %w", err)
	}
	if err := decoder.Decode(&struct{}{}); err != io.EOF {
		return HumanReviewSet{}, errors.New("human review set contains trailing JSON")
	}
	if err := ValidateHumanReviewSet(set); err != nil {
		return HumanReviewSet{}, err
	}
	return set, nil
}

func ValidateHumanReviewSet(set HumanReviewSet) error {
	if set.SchemaVersion != HumanReviewSchemaVersion {
		return fmt.Errorf("review set schema_version must be %q", HumanReviewSchemaVersion)
	}
	if err := validateReviewedGroupSplits(set.Cases); err != nil {
		return err
	}
	base, err := knowledge.New()
	if err != nil {
		return err
	}
	benchmarkCases := make([]BenchmarkCase, 0, len(set.Cases))
	seenIDs := make(map[string]struct{}, len(set.Cases))
	for _, current := range set.Cases {
		if current.ID == "" || current.GroupID == "" || strings.TrimSpace(current.Question) == "" {
			return errors.New("reviewed case requires case_id, group_id, and question")
		}
		if current.Split != "dev" && current.Split != "heldout" {
			return fmt.Errorf("case %s split must be dev or heldout", current.ID)
		}
		if _, found := seenIDs[current.ID]; found {
			return fmt.Errorf("duplicate reviewed case_id %q", current.ID)
		}
		seenIDs[current.ID] = struct{}{}
		if current.ReviewStatus != "approved" || current.ReviewerID == "" || !current.Adjudicated {
			return fmt.Errorf("case %s is not human-approved and adjudicated", current.ID)
		}
		if _, err := time.Parse(time.RFC3339, current.ReviewedAt); err != nil {
			return fmt.Errorf("case %s reviewed_at must be RFC3339", current.ID)
		}
		answerable := current.Answerability == "answerable"
		if !answerable && current.Answerability != "abstain" {
			return fmt.Errorf("case %s answerability must be answerable or abstain", current.ID)
		}
		if answerable != (len(current.RelevantIDs) > 0) {
			return fmt.Errorf("case %s answerability and relevant_fact_ids disagree", current.ID)
		}
		benchmarkCases = append(benchmarkCases, BenchmarkCase{ID: current.ID, GroupID: current.GroupID, Question: current.Question, Category: current.Category, Language: current.Language, Answerable: answerable, RelevantIDs: current.RelevantIDs})
		claimSeen := make(map[string]struct{}, len(current.ClaimReviews))
		for _, claim := range current.ClaimReviews {
			if !validSystemVariant(claim.SystemVariant) || strings.TrimSpace(claim.ClaimText) == "" || claim.ReviewerID == "" {
				return fmt.Errorf("case %s has incomplete claim review", current.ID)
			}
			if !validClaimJudgment(claim.Judgment) {
				return fmt.Errorf("case %s has invalid claim judgment %q", current.ID, claim.Judgment)
			}
			if claim.Judgment != "unsupported" && len(claim.FactIDs) == 0 {
				return fmt.Errorf("case %s judgment %s requires cited fact IDs", current.ID, claim.Judgment)
			}
			for _, id := range claim.FactIDs {
				if _, found := base.Fact(id); !found {
					return fmt.Errorf("case %s claim review references unknown fact %s", current.ID, id)
				}
			}
			key := claim.SystemVariant + "/" + ClaimFingerprint(claim.ClaimText, claim.FactIDs)
			if _, found := claimSeen[key]; found {
				return fmt.Errorf("case %s has duplicate claim review for %s", current.ID, claim.SystemVariant)
			}
			claimSeen[key] = struct{}{}
		}
	}
	return validateBenchmarkCases(benchmarkCases, base)
}

func validateReviewedGroupSplits(cases []HumanReviewedCase) error {
	groupSplit := make(map[string]string)
	for _, current := range cases {
		if current.GroupID == "" || current.Split == "" {
			continue
		}
		if previous, found := groupSplit[current.GroupID]; found && previous != current.Split {
			return fmt.Errorf("paraphrase group %s crosses dev and heldout splits", current.GroupID)
		}
		groupSplit[current.GroupID] = current.Split
	}
	return nil
}

func LoadCandidateDrafts(path string) (CandidateAnnotationSet, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return CandidateAnnotationSet{}, err
	}
	decoder := json.NewDecoder(bytes.NewReader(data))
	decoder.DisallowUnknownFields()
	var set CandidateAnnotationSet
	if err := decoder.Decode(&set); err != nil {
		return CandidateAnnotationSet{}, fmt.Errorf("decode candidate drafts: %w", err)
	}
	if err := decoder.Decode(&struct{}{}); err != io.EOF {
		return CandidateAnnotationSet{}, errors.New("candidate draft set contains trailing JSON")
	}
	if err := ValidateCandidateDrafts(set); err != nil {
		return CandidateAnnotationSet{}, err
	}
	return set, nil
}

func ValidateCandidateDrafts(set CandidateAnnotationSet) error {
	if set.SchemaVersion != "human-review-candidates-v1" || set.ReviewStatus != "unreviewed" {
		return errors.New("candidate set must use human-review-candidates-v1 and remain unreviewed")
	}
	seenIDs := make(map[string]struct{}, len(set.Cases))
	groupSplit := make(map[string]string)
	for _, current := range set.Cases {
		if current.ID == "" || current.GroupID == "" || strings.TrimSpace(current.Question) == "" {
			return errors.New("candidate draft requires case_id, group_id, and question")
		}
		if current.ReviewStatus != "draft" || current.Split != "unassigned" || current.Answerability != "unreviewed" || current.RelevantIDs != nil || current.Category != nil || current.ReviewerID != "" || current.ReviewedAt != "" || current.Adjudicated || len(current.ClaimReviews) != 0 {
			return fmt.Errorf("candidate %s contains labels or review state and must not be scored", current.ID)
		}
		if !current.Language.IsSupported() || !validCategory(current.ProposedCategory) {
			return fmt.Errorf("candidate %s has unsupported draft language or category", current.ID)
		}
		if _, found := seenIDs[current.ID]; found {
			return fmt.Errorf("duplicate candidate case_id %q", current.ID)
		}
		seenIDs[current.ID] = struct{}{}
		if previous, found := groupSplit[current.GroupID]; found && previous != current.Split {
			return fmt.Errorf("candidate group %s has conflicting split assignments", current.GroupID)
		}
		groupSplit[current.GroupID] = current.Split
	}
	return nil
}

func ClaimFingerprint(text string, factIDs []domain.FactID) string {
	canonicalIDs := append([]domain.FactID(nil), factIDs...)
	sort.Slice(canonicalIDs, func(i, j int) bool { return canonicalIDs[i] < canonicalIDs[j] })
	canonical := struct {
		Text    string          `json:"text"`
		FactIDs []domain.FactID `json:"fact_ids"`
	}{Text: strings.Join(strings.Fields(strings.ToLower(strings.TrimSpace(text))), " "), FactIDs: canonicalIDs}
	data, _ := json.Marshal(canonical)
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:])
}

func ScoreHumanClaims(cases []HumanReviewedCase, outputs []ReviewedSystemOutput, variant string) HumanClaimMetrics {
	caseByID := make(map[string]HumanReviewedCase, len(cases))
	for _, current := range cases {
		caseByID[current.ID] = current
	}
	outputByID := make(map[string]ReviewedSystemOutput, len(outputs))
	for _, output := range outputs {
		if output.SystemVariant == variant {
			outputByID[output.CaseID] = output
		}
	}
	metrics := HumanClaimMetrics{SystemVariant: variant}
	for _, current := range cases {
		output, exists := outputByID[current.ID]
		if !exists {
			continue
		}
		judgments := make(map[string]string)
		for _, review := range current.ClaimReviews {
			if review.SystemVariant == variant {
				judgments[ClaimFingerprint(review.ClaimText, review.FactIDs)] = review.Judgment
			}
		}
		for _, claim := range output.Claims {
			metrics.ProducedClaims++
			judgment, found := judgments[claim.Fingerprint]
			if !found {
				metrics.UnreviewedClaims++
				continue
			}
			metrics.ReviewedClaims++
			switch judgment {
			case "entailed":
				metrics.Entailed++
			case "partial":
				metrics.Partial++
			case "contradicted":
				metrics.Contradicted++
			case "unsupported":
				metrics.Unsupported++
			}
			delete(judgments, claim.Fingerprint)
		}
		metrics.UnmatchedJudgments += len(judgments)
	}
	if metrics.ReviewedClaims > 0 {
		metrics.EntailmentRate = float64(metrics.Entailed) / float64(metrics.ReviewedClaims)
		metrics.ContradictedRate = float64(metrics.Contradicted) / float64(metrics.ReviewedClaims)
		metrics.UnsupportedRate = float64(metrics.Unsupported) / float64(metrics.ReviewedClaims)
	}
	if metrics.ProducedClaims > 0 {
		metrics.ReviewCoverage = float64(metrics.ReviewedClaims) / float64(metrics.ProducedClaims)
	}
	return metrics
}

func CompareHumanSystems(cases []HumanReviewedCase, outputs []ReviewedSystemOutput, baselineVariant, candidateVariant string, replicates int) PairedQualityComparison {
	return compareHumanSystems(cases, outputs, baselineVariant, candidateVariant, replicates, true)
}

func compareHumanSystems(cases []HumanReviewedCase, outputs []ReviewedSystemOutput, baselineVariant, candidateVariant string, replicates int, includeSlices bool) PairedQualityComparison {
	comparison := PairedQualityComparison{
		BaselineVariant: baselineVariant, CandidateVariant: candidateVariant,
		PrimaryMetric: "human claim entailment rate (entailed / reviewed claims)",
	}
	byGroup := make(map[string]*groupClaimCounts)
	for _, current := range cases {
		if byGroup[current.GroupID] == nil {
			byGroup[current.GroupID] = &groupClaimCounts{groupID: current.GroupID}
		}
		if current.Answerability == "abstain" {
			byGroup[current.GroupID].unanswerable++
		}
	}
	outputByCase := make(map[string]map[string]ReviewedSystemOutput, len(cases))
	for _, output := range outputs {
		if outputByCase[output.CaseID] == nil {
			outputByCase[output.CaseID] = make(map[string]ReviewedSystemOutput)
		}
		outputByCase[output.CaseID][output.SystemVariant] = output
	}
	for _, current := range cases {
		items := outputByCase[current.ID]
		group := byGroup[current.GroupID]
		for variant, target := range map[string]*ClaimJudgmentCounts{baselineVariant: &group.baseClaims, candidateVariant: &group.candidateClaims} {
			output, found := items[variant]
			if !found {
				continue
			}
			produced := output.ClaimCount
			if produced == 0 {
				produced = len(output.Claims)
			}
			if variant == baselineVariant {
				group.baseProduced += produced
			} else {
				group.candidateProduced += produced
			}
			if output.ActualAnswer {
				if variant == baselineVariant {
					group.baseAnswers++
					if current.Answerability == "abstain" {
						group.baseFalse++
					}
				} else {
					group.candidateAnswers++
					if current.Answerability == "abstain" {
						group.candidateFalse++
					}
				}
			}
			judgments := make(map[string]string)
			for _, review := range current.ClaimReviews {
				if review.SystemVariant == variant {
					judgments[ClaimFingerprint(review.ClaimText, review.FactIDs)] = review.Judgment
				}
			}
			for _, claim := range output.Claims {
				if judgment := judgments[claim.Fingerprint]; judgment != "" {
					switch judgment {
					case "entailed":
						target.Entailed++
					case "partial":
						target.Partial++
					case "contradicted":
						target.Contradicted++
					case "unsupported":
						target.Unsupported++
					}
					delete(judgments, claim.Fingerprint)
				} else if variant == baselineVariant {
					group.baseUnmatched++
				} else {
					group.candidateUnmatched++
				}
			}
			if variant == baselineVariant {
				group.baseUnmatched += len(judgments)
			} else {
				group.candidateUnmatched += len(judgments)
			}
		}
	}
	pairs := make([]groupClaimCounts, 0, len(byGroup))
	for _, group := range byGroup {
		if group.baseClaims.Entailed+group.baseClaims.Partial+group.baseClaims.Contradicted+group.baseClaims.Unsupported == 0 || group.candidateClaims.Entailed+group.candidateClaims.Partial+group.candidateClaims.Contradicted+group.candidateClaims.Unsupported == 0 {
			continue
		}
		pairs = append(pairs, *group)
	}
	sort.Slice(pairs, func(i, j int) bool { return pairs[i].groupID < pairs[j].groupID })
	comparison.PairedGroups = len(pairs)
	if len(pairs) == 0 {
		comparison.Decision = "incomplete: no paraphrase groups have reviewed claims for both variants"
		return comparison
	}
	baseEntailed, baseReviewed, candidateEntailed, candidateReviewed := 0, 0, 0, 0
	baseUnsupported, candidateUnsupported := 0, 0
	baseFalse, candidateFalse, unanswerable := 0, 0, 0
	comparison.CompleteClaimReview = true
	for _, group := range pairs {
		baseReviewed += claimCount(group.baseClaims)
		candidateReviewed += claimCount(group.candidateClaims)
		baseEntailed += group.baseClaims.Entailed
		candidateEntailed += group.candidateClaims.Entailed
		baseUnsupported += group.baseClaims.Contradicted + group.baseClaims.Unsupported
		candidateUnsupported += group.candidateClaims.Contradicted + group.candidateClaims.Unsupported
		baseFalse += group.baseFalse
		candidateFalse += group.candidateFalse
		unanswerable += group.unanswerable
		comparison.MissingClaimReviews += group.baseUnmatched + group.candidateUnmatched
		if group.baseProduced != claimCount(group.baseClaims) || group.candidateProduced != claimCount(group.candidateClaims) || group.baseUnmatched != 0 || group.candidateUnmatched != 0 {
			comparison.CompleteClaimReview = false
		}
		baseRate := safeRate(group.baseClaims.Entailed, claimCount(group.baseClaims))
		candidateRate := safeRate(group.candidateClaims.Entailed, claimCount(group.candidateClaims))
		if candidateRate > baseRate {
			comparison.Wins++
		} else if candidateRate < baseRate {
			comparison.Regressions++
		} else {
			comparison.Ties++
		}
	}
	comparison.EntailmentRateDifference = safeRate(candidateEntailed, candidateReviewed) - safeRate(baseEntailed, baseReviewed)
	comparison.FalseAnswerRateDifference = safeRate(candidateFalse, unanswerable) - safeRate(baseFalse, unanswerable)
	comparison.UnsupportedClaimRateDifference = safeRate(candidateUnsupported, candidateReviewed) - safeRate(baseUnsupported, baseReviewed)
	if replicates <= 0 {
		replicates = 2000
	}
	comparison.CI95Lower, comparison.CI95Upper = pairedGroupBootstrap(pairs, replicates, 1)
	if includeSlices {
		comparison.ByCategory = pairedQualitySlices(cases, outputs, baselineVariant, candidateVariant, replicates, true)
		comparison.ByLanguage = pairedQualitySlices(cases, outputs, baselineVariant, candidateVariant, replicates, false)
	}
	if comparison.MissingClaimReviews > 0 {
		comparison.Decision = "incomplete: every produced baseline and candidate claim in paired groups needs a matching human judgment"
		return comparison
	}
	if comparison.PairedGroups < 5 {
		comparison.Decision = "inconclusive: fewer than five paired paraphrase groups"
		return comparison
	}
	if comparison.CI95Lower > 0 && comparison.FalseAnswerRateDifference <= 0.05 && comparison.UnsupportedClaimRateDifference <= 0.05 {
		comparison.ImprovementDemonstrated = true
		comparison.Decision = "improvement demonstrated by the predeclared primary metric and guardrails"
	} else {
		comparison.Decision = "improvement not demonstrated: the paired interval or guardrails did not meet the predeclared criterion"
	}
	return comparison
}

func pairedQualitySlices(cases []HumanReviewedCase, outputs []ReviewedSystemOutput, baselineVariant, candidateVariant string, replicates int, byCategory bool) []PairedQualitySlice {
	groups := make(map[string][]HumanReviewedCase)
	for _, current := range cases {
		key := string(current.Language)
		if byCategory {
			key = string(current.Category)
		}
		groups[key] = append(groups[key], current)
	}
	keys := make([]string, 0, len(groups))
	for key := range groups {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	result := make([]PairedQualitySlice, 0, len(keys))
	for _, key := range keys {
		caseIDs := make(map[string]struct{}, len(groups[key]))
		for _, current := range groups[key] {
			caseIDs[current.ID] = struct{}{}
		}
		sliceOutputs := make([]ReviewedSystemOutput, 0)
		for _, output := range outputs {
			if _, found := caseIDs[output.CaseID]; found {
				sliceOutputs = append(sliceOutputs, output)
			}
		}
		comparison := compareHumanSystems(groups[key], sliceOutputs, baselineVariant, candidateVariant, replicates, false)
		result = append(result, PairedQualitySlice{Key: key, PairedGroups: comparison.PairedGroups, EntailmentDelta: comparison.EntailmentRateDifference, Wins: comparison.Wins, Regressions: comparison.Regressions, Ties: comparison.Ties, CompleteClaimReview: comparison.CompleteClaimReview, MissingClaimReviews: comparison.MissingClaimReviews})
	}
	return result
}

func pairedGroupBootstrap(pairs []groupClaimCounts, replicates int, seed int64) (float64, float64) {
	random := rand.New(rand.NewSource(seed))
	values := make([]float64, 0, replicates)
	for iteration := 0; iteration < replicates; iteration++ {
		baseEntailed, baseReviewed, candidateEntailed, candidateReviewed := 0, 0, 0, 0
		for sample := 0; sample < len(pairs); sample++ {
			group := pairs[random.Intn(len(pairs))]
			baseEntailed += group.baseClaims.Entailed
			baseReviewed += claimCount(group.baseClaims)
			candidateEntailed += group.candidateClaims.Entailed
			candidateReviewed += claimCount(group.candidateClaims)
		}
		if baseReviewed > 0 && candidateReviewed > 0 {
			values = append(values, safeRate(candidateEntailed, candidateReviewed)-safeRate(baseEntailed, baseReviewed))
		}
	}
	if len(values) == 0 {
		return 0, 0
	}
	sort.Float64s(values)
	return values[int(math.Floor(0.025*float64(len(values))))], values[min(len(values)-1, int(math.Ceil(0.975*float64(len(values)))))]
}

func claimCount(counts ClaimJudgmentCounts) int {
	return counts.Entailed + counts.Partial + counts.Contradicted + counts.Unsupported
}

func safeRate(numerator, denominator int) float64 {
	if denominator == 0 {
		return 0
	}
	return float64(numerator) / float64(denominator)
}

func validClaimJudgment(value string) bool {
	switch value {
	case "entailed", "partial", "contradicted", "unsupported":
		return true
	default:
		return false
	}
}

func validSystemVariant(value string) bool {
	switch value {
	case "lexical", "vector", "hybrid", "hybrid_learned", "semantic_vector", "semantic_hybrid":
		return true
	default:
		return false
	}
}

func validCategory(category Category) bool {
	return map[Category]bool{
		CategoryDirect: true, CategoryOverview: true, CategoryCapability: true,
		CategoryTechnologyUsage: true, CategoryComparison: true, CategoryAbstention: true,
		CategoryTypo: true, CategoryUnknown: true, CategoryExperience: true,
		CategoryEducation: true, CategoryCertification: true, CategoryProject: true,
		CategoryOutOfScope: true, CategoryUnderspecified: true, CategoryTimeline: true,
		CategoryCompound: true, CategoryWork: true, CategoryAcademic: true,
	}[category]
}

func ReviewedCaseToBenchmark(current HumanReviewedCase) BenchmarkCase {
	return BenchmarkCase{
		ID: current.ID, GroupID: current.GroupID, Question: current.Question,
		Category: current.Category, Language: current.Language,
		Answerable: current.Answerability == "answerable", RelevantIDs: append([]domain.FactID(nil), current.RelevantIDs...),
	}
}

func FilterHumanReviewedCases(cases []HumanReviewedCase, split string) []HumanReviewedCase {
	result := make([]HumanReviewedCase, 0)
	for _, current := range cases {
		if current.Split == split {
			result = append(result, current)
		}
	}
	sort.Slice(result, func(i, j int) bool { return result[i].ID < result[j].ID })
	return result
}

func FilterAndBenchmarkCases(cases []HumanReviewedCase, split string) ([]HumanReviewedCase, error) {
	if split != "dev" && split != "heldout" {
		return nil, fmt.Errorf("reviewed split must be dev or heldout")
	}
	return FilterHumanReviewedCases(cases, split), nil
}

func HumanSystemOutputs(cases []HumanReviewedCase, service BenchmarkDebugger, variant string, mode retrieval.Mode) ([]ReviewedSystemOutput, error) {
	base, err := knowledge.New()
	if err != nil {
		return nil, err
	}
	outputs := make([]ReviewedSystemOutput, 0, len(cases))
	for _, current := range cases {
		debug, err := service.DebugWithMode(current.Question, mode)
		if err != nil {
			return nil, fmt.Errorf("evaluate reviewed case %s: %w", current.ID, err)
		}
		outputs = append(outputs, humanOutputFromDebug(current, variant, debug, base))
	}
	return outputs, nil
}

func HumanSystemOutputsWithLearned(cases []HumanReviewedCase, service interface {
	DebugWithLearnedReranker(string, retrieval.Mode, ranking.LearnedArtifact) (agent.DebugResult, error)
}, learned ranking.LearnedArtifact, variant string) ([]ReviewedSystemOutput, error) {
	base, err := knowledge.New()
	if err != nil {
		return nil, err
	}
	outputs := make([]ReviewedSystemOutput, 0, len(cases))
	for _, current := range cases {
		debug, err := service.DebugWithLearnedReranker(current.Question, retrieval.ModeHybrid, learned)
		if err != nil {
			return nil, fmt.Errorf("evaluate learned reranker case %s: %w", current.ID, err)
		}
		outputs = append(outputs, humanOutputFromDebug(current, variant, debug, base))
	}
	return outputs, nil
}

func humanOutputFromDebug(current HumanReviewedCase, variant string, debug agent.DebugResult, base *knowledge.Knowledge) ReviewedSystemOutput {
	claimOutputs := make([]ReviewedClaimOutput, 0, len(debug.Result.Claims))
	citedClaims, references, validReferences, unsupported := 0, 0, 0, 0
	selected := debug.Plan.FactIDs()
	returned := debug.Result.EvidenceIDs()
	for _, claim := range debug.Result.Claims {
		claimOutputs = append(claimOutputs, ReviewedClaimOutput{Text: claim.Text, FactIDs: append([]domain.FactID(nil), claim.FactIDs...), Fingerprint: ClaimFingerprint(claim.Text, claim.FactIDs)})
		claimValid := false
		if strings.TrimSpace(claim.Text) == "" || len(claim.FactIDs) == 0 {
			unsupported++
		}
		for _, id := range claim.FactIDs {
			references++
			fact, known := base.Fact(id)
			if known && containsFact(selected, id) && containsFact(returned, id) && (!fact.Sensitive || debug.Query.Intent == domain.IntentContact) {
				validReferences++
				claimValid = true
			} else {
				unsupported++
			}
		}
		if claimValid {
			citedClaims++
		}
	}
	return ReviewedSystemOutput{CaseID: current.ID, GroupID: current.GroupID, SystemVariant: variant, ExpectedAnswer: current.Answerability == "answerable", ActualAnswer: debug.Result.HasResponse, CitedFactIDs: returned, Claims: claimOutputs, ClaimCount: len(claimOutputs), CitedClaims: citedClaims, CitationRefs: references, ValidRefs: validReferences, Unsupported: unsupported, ReviewPacket: claimReviewPackets(current.ID, current.GroupID, current.Language, current.Category, current.Question, variant, debug)}
}

func claimReviewPackets(caseID, groupID string, language domain.Language, category Category, question, variant string, debug agent.DebugResult) []ClaimReviewPacket {
	evidenceByID := make(map[domain.FactID]string, len(debug.Result.Evidence))
	for _, evidence := range debug.Result.Evidence {
		evidenceByID[evidence.FactID] = evidence.Statement
	}
	result := make([]ClaimReviewPacket, 0, len(debug.Result.Claims))
	for index, claim := range debug.Result.Claims {
		evidence := make([]HumanReviewEvidence, 0, len(claim.FactIDs))
		for _, factID := range claim.FactIDs {
			if statement, found := evidenceByID[factID]; found {
				evidence = append(evidence, HumanReviewEvidence{FactID: factID, Statement: statement})
			}
		}
		result = append(result, ClaimReviewPacket{CaseID: caseID, GroupID: groupID, Language: language, Category: category, Question: question, SystemVariant: variant, ClaimIndex: index + 1, ClaimText: claim.Text, FactIDs: append([]domain.FactID(nil), claim.FactIDs...), Evidence: evidence})
	}
	return result
}

func SummarizeHumanAnswers(cases []HumanReviewedCase, outputs []ReviewedSystemOutput) []HumanAnswerMetrics {
	byVariant := make(map[string][]ReviewedSystemOutput)
	for _, output := range outputs {
		byVariant[output.SystemVariant] = append(byVariant[output.SystemVariant], output)
	}
	caseByID := make(map[string]HumanReviewedCase, len(cases))
	for _, current := range cases {
		caseByID[current.ID] = current
	}
	variants := make([]string, 0, len(byVariant))
	for variant := range byVariant {
		variants = append(variants, variant)
	}
	sort.Strings(variants)
	result := make([]HumanAnswerMetrics, 0, len(variants))
	for _, variant := range variants {
		metrics := HumanAnswerMetrics{SystemVariant: variant}
		goldCoverage := 0.0
		answerable := 0
		claimCount, citedClaims, citationRefs, validRefs := 0, 0, 0, 0
		for _, output := range byVariant[variant] {
			current, exists := caseByID[output.CaseID]
			if !exists {
				continue
			}
			metrics.Cases++
			if output.ExpectedAnswer == output.ActualAnswer {
				metrics.AnswerabilityCorrect++
			}
			if output.ActualAnswer && !output.ExpectedAnswer {
				metrics.FalseAnswers++
			}
			if output.ExpectedAnswer && !output.ActualAnswer {
				metrics.UnnecessaryAbstentions++
			}
			if current.Answerability == "answerable" && len(current.RelevantIDs) > 0 {
				answerable++
				covered := 0
				for _, id := range current.RelevantIDs {
					if containsFact(output.CitedFactIDs, id) {
						covered++
					}
				}
				goldCoverage += float64(covered) / float64(len(current.RelevantIDs))
			}
			claimCount += output.ClaimCount
			citedClaims += output.CitedClaims
			citationRefs += output.CitationRefs
			validRefs += output.ValidRefs
			if output.ActualAnswer && (output.ClaimCount == 0 || output.Unsupported > 0) {
				metrics.UnsupportedAnswers++
			}
		}
		metrics.AnswerabilityAccuracy = safeRate(metrics.AnswerabilityCorrect, metrics.Cases)
		metrics.GoldFactCitationCoverage = safeRateFloat(goldCoverage, answerable)
		metrics.ClaimCitationCoverage = safeRate(citedClaims, claimCount)
		metrics.CitationValidity = safeRate(validRefs, citationRefs)
		result = append(result, metrics)
	}
	return result
}

func safeRateFloat(numerator float64, denominator int) float64 {
	if denominator == 0 {
		return 0
	}
	return numerator / float64(denominator)
}

func SummarizeHumanGroups(cases []HumanReviewedCase, outputs []ReviewedSystemOutput, byCategory bool) []HumanGroupMetrics {
	groupCases := make(map[string][]HumanReviewedCase)
	groupOutputs := make(map[string][]ReviewedSystemOutput)
	caseGroup := make(map[string]string, len(cases))
	for _, current := range cases {
		key := string(current.Language)
		if byCategory {
			key = string(current.Category)
		}
		groupCases[key] = append(groupCases[key], current)
		caseGroup[current.ID] = key
	}
	for _, output := range outputs {
		if key, found := caseGroup[output.CaseID]; found {
			groupOutputs[key] = append(groupOutputs[key], output)
		}
	}
	keys := make([]string, 0, len(groupCases))
	for key := range groupCases {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	variants := make(map[string]struct{})
	for _, output := range outputs {
		variants[output.SystemVariant] = struct{}{}
	}
	variantNames := make([]string, 0, len(variants))
	for variant := range variants {
		variantNames = append(variantNames, variant)
	}
	sort.Strings(variantNames)
	result := make([]HumanGroupMetrics, 0, len(keys))
	for _, key := range keys {
		currentCases := groupCases[key]
		currentOutputs := groupOutputs[key]
		claims := make([]HumanClaimMetrics, 0, len(variantNames))
		for _, variant := range variantNames {
			claims = append(claims, ScoreHumanClaims(currentCases, currentOutputs, variant))
		}
		result = append(result, HumanGroupMetrics{Key: key, AnswerMetrics: SummarizeHumanAnswers(currentCases, currentOutputs), ClaimMetrics: claims})
	}
	return result
}

func HumanSystemOutputsFromReranker(cases []HumanReviewedCase, results []RerankerCaseResult, variant string) []ReviewedSystemOutput {
	outputs := make([]ReviewedSystemOutput, 0, len(results))
	caseByID := make(map[string]HumanReviewedCase, len(cases))
	for _, current := range cases {
		caseByID[current.ID] = current
	}
	for _, result := range results {
		current, found := caseByID[result.ID]
		if !found {
			continue
		}
		claims := make([]ReviewedClaimOutput, 0, len(result.ClaimFingerprints))
		for _, fingerprint := range result.ClaimFingerprints {
			claims = append(claims, ReviewedClaimOutput{Fingerprint: fingerprint})
		}
		outputs = append(outputs, ReviewedSystemOutput{CaseID: result.ID, GroupID: result.GroupID, SystemVariant: variant, ExpectedAnswer: current.Answerability == "answerable", ActualAnswer: result.ActualAnswer, CitedFactIDs: result.CitedFactIDs, Claims: claims, ClaimCount: result.ClaimCount, CitedClaims: result.CitedClaims, CitationRefs: result.CitationRefs, ValidRefs: result.ValidRefs, Unsupported: result.Unsupported, ReviewPacket: result.ReviewPacket})
	}
	return outputs
}

func ReviewPackets(outputs []ReviewedSystemOutput) []ClaimReviewPacket {
	var result []ClaimReviewPacket
	for _, output := range outputs {
		result = append(result, output.ReviewPacket...)
	}
	sort.Slice(result, func(i, j int) bool {
		if result[i].CaseID != result[j].CaseID {
			return result[i].CaseID < result[j].CaseID
		}
		if result[i].SystemVariant != result[j].SystemVariant {
			return result[i].SystemVariant < result[j].SystemVariant
		}
		return result[i].ClaimIndex < result[j].ClaimIndex
	})
	return result
}

func MergeHumanSystemOutputs(values ...[]ReviewedSystemOutput) []ReviewedSystemOutput {
	var result []ReviewedSystemOutput
	for _, current := range values {
		result = append(result, current...)
	}
	sort.Slice(result, func(i, j int) bool {
		if result[i].SystemVariant != result[j].SystemVariant {
			return result[i].SystemVariant < result[j].SystemVariant
		}
		return result[i].CaseID < result[j].CaseID
	})
	return result
}

func BenchmarkCasesFromHuman(cases []HumanReviewedCase) []BenchmarkCase {
	result := make([]BenchmarkCase, 0, len(cases))
	for _, current := range cases {
		result = append(result, ReviewedCaseToBenchmark(current))
	}
	return result
}

func TrainingFingerprint(cases []HumanReviewedCase) (string, error) {
	ordered := append([]HumanReviewedCase(nil), cases...)
	sort.Slice(ordered, func(i, j int) bool { return ordered[i].ID < ordered[j].ID })
	data, err := json.Marshal(ordered)
	if err != nil {
		return "", err
	}
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:]), nil
}
