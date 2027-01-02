package evaluation

import (
	"bytes"
	"encoding/json"
	"math"
	"reflect"
	"testing"

	"ai-agent/internal/domain"
)

func TestHumanReviewSetKeepsDraftsOutOfScoredCases(t *testing.T) {
	set, err := LoadHumanReviewSet("../../evaluation/human-review/reviewed-v1.json")
	if err != nil {
		t.Fatal(err)
	}
	if set.SchemaVersion != HumanReviewSchemaVersion || len(set.Cases) != 0 {
		t.Fatalf("expected an empty human-reviewed set, got %#v", set)
	}
	drafts, err := LoadCandidateDrafts("../../evaluation/human-review/candidates-v1.json")
	if err != nil {
		t.Fatal(err)
	}
	if len(drafts.Cases) != 48 {
		t.Fatalf("expected 48 unreviewed candidate questions, got %d", len(drafts.Cases))
	}
	for _, draft := range drafts.Cases {
		if draft.ReviewStatus != "draft" || draft.Answerability != "unreviewed" || draft.RelevantIDs != nil || draft.Category != nil || draft.Split != "unassigned" {
			t.Fatalf("draft %s contains scored labels or review state: %#v", draft.ID, draft)
		}
	}
}

func TestHumanReviewValidationRejectsUnapprovedAndCrossSplitGroups(t *testing.T) {
	if err := ValidateHumanReviewSet(HumanReviewSet{SchemaVersion: HumanReviewSchemaVersion, Cases: []HumanReviewedCase{{ID: "case-a", GroupID: "family", Split: "dev", Language: domain.LanguageEnglish, Category: CategoryDirect, Question: "draft", Answerability: "unreviewed", ReviewStatus: "draft"}}}); err == nil {
		t.Fatal("unapproved labels must not enter the scored set")
	}
	// Use the existing format and split rules without adding a scored record.
	validEmpty := HumanReviewSet{SchemaVersion: HumanReviewSchemaVersion, Cases: []HumanReviewedCase{}}
	if err := ValidateHumanReviewSet(validEmpty); err != nil {
		t.Fatalf("empty reviewed set should be valid: %v", err)
	}
	crossSplit := []HumanReviewedCase{{GroupID: "family", Split: "dev"}, {GroupID: "family", Split: "heldout"}}
	if err := validateReviewedGroupSplits(crossSplit); err == nil {
		t.Fatal("paraphrase families must not cross development and held-out splits")
	}
}

func TestCandidateValidationRejectsPromotedDraftLabels(t *testing.T) {
	drafts, err := LoadCandidateDrafts("../../evaluation/human-review/candidates-v1.json")
	if err != nil {
		t.Fatal(err)
	}
	drafts.Cases[0].Answerability = "answerable"
	drafts.Cases[0].RelevantIDs = []domain.FactID{"skill-go"}
	if err := ValidateCandidateDrafts(drafts); err == nil {
		t.Fatal("candidate drafts with assigned labels must not be scored")
	}
}

func TestGroupedPartitionDoesNotSplitParaphraseFamilies(t *testing.T) {
	items := []rerankerCase{
		{benchmark: BenchmarkCase{ID: "a-en", GroupID: "family-a"}},
		{benchmark: BenchmarkCase{ID: "a-pt", GroupID: "family-a"}},
		{benchmark: BenchmarkCase{ID: "b-en", GroupID: "family-b"}},
		{benchmark: BenchmarkCase{ID: "b-pt", GroupID: "family-b"}},
	}
	groupForCase := map[string]string{"a-en": "family-a", "a-pt": "family-a", "b-en": "family-b", "b-pt": "family-b"}
	foldFor := map[string]int{"family-a": 0, "family-b": 1}
	for fold := 0; fold < 2; fold++ {
		train, validation := partitionByGroup(items, foldFor, groupForCase, fold)
		trainGroups := make(map[string]struct{})
		for _, item := range train {
			trainGroups[groupForCase[item.benchmark.ID]] = struct{}{}
		}
		for _, item := range validation {
			if _, leaked := trainGroups[groupForCase[item.benchmark.ID]]; leaked {
				t.Fatalf("group %s leaked across fold %d", groupForCase[item.benchmark.ID], fold)
			}
		}
		if len(train)+len(validation) != len(items) || len(validation) != 2 {
			t.Fatalf("fold %d did not preserve family membership: train=%d validation=%d", fold, len(train), len(validation))
		}
	}
}

func TestClaimFingerprintIsStableAcrossWhitespaceAndCitationOrder(t *testing.T) {
	first := ClaimFingerprint("  Go   is used.", []domain.FactID{"skill-go", "project-ggcompress"})
	second := ClaimFingerprint("go is used.", []domain.FactID{"project-ggcompress", "skill-go"})
	if first != second {
		t.Fatalf("fingerprint changed with canonical-equivalent text or ID order: %s != %s", first, second)
	}
}

func TestPairedGroupBootstrapIsDeterministic(t *testing.T) {
	groups := []groupClaimCounts{
		{groupID: "a", baseClaims: ClaimJudgmentCounts{Entailed: 4, Unsupported: 1}, candidateClaims: ClaimJudgmentCounts{Entailed: 5}},
		{groupID: "b", baseClaims: ClaimJudgmentCounts{Entailed: 2, Partial: 1}, candidateClaims: ClaimJudgmentCounts{Entailed: 2, Partial: 1}},
		{groupID: "c", baseClaims: ClaimJudgmentCounts{Entailed: 2, Unsupported: 2}, candidateClaims: ClaimJudgmentCounts{Entailed: 3, Unsupported: 1}},
	}
	firstLow, firstHigh := pairedGroupBootstrap(groups, 1000, 17)
	secondLow, secondHigh := pairedGroupBootstrap(groups, 1000, 17)
	if firstLow != secondLow || firstHigh != secondHigh || math.IsNaN(firstLow) || math.IsNaN(firstHigh) {
		t.Fatalf("bootstrap interval is not deterministic: (%v,%v) vs (%v,%v)", firstLow, firstHigh, secondLow, secondHigh)
	}
}

func TestHumanMetricHelpersDoNotInventJudgments(t *testing.T) {
	metrics := ScoreHumanClaims(nil, nil, "hybrid")
	if metrics.ProducedClaims != 0 || metrics.ReviewedClaims != 0 || metrics.EntailmentRate != 0 {
		t.Fatalf("empty human review produced claim judgments: %#v", metrics)
	}
	answers := SummarizeHumanAnswers(nil, nil)
	if len(answers) != 0 {
		t.Fatalf("empty reviewed data produced answer metrics: %#v", answers)
	}
}

func TestEmptyHumanReportJSONIsDeterministic(t *testing.T) {
	report := HumanEvaluationReport{SchemaVersion: HumanReviewSchemaVersion, Status: "incomplete", Split: "dev", ReviewSetVersion: HumanReviewSchemaVersion, ReviewedCases: 0, UnreviewedDrafts: 48, PrimaryMetric: "human claim entailment rate", Guardrail: "false answers and unsupported claims", Notes: []string{"No reviewed labels."}}
	first, err := json.Marshal(report)
	if err != nil {
		t.Fatal(err)
	}
	second, err := json.Marshal(report)
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(first, second) {
		t.Fatal("report JSON changed between equivalent serializations")
	}
}

func TestReviewPacketIsExplicitAndExcludedFromScoredReportJSON(t *testing.T) {
	output := ReviewedSystemOutput{
		CaseID: "case-demo", SystemVariant: "hybrid",
		Claims:       []ReviewedClaimOutput{{Text: "private claim text", Fingerprint: "fingerprint"}},
		ReviewPacket: []ClaimReviewPacket{{CaseID: "case-demo", SystemVariant: "hybrid", ClaimText: "private claim text", FactIDs: []domain.FactID{"skill-go"}, Evidence: []HumanReviewEvidence{{FactID: "skill-go", Statement: "private evidence statement"}}}},
	}
	data, err := json.Marshal(output)
	if err != nil {
		t.Fatal(err)
	}
	if len(data) == 0 || bytes.Contains(data, []byte("private claim text")) || bytes.Contains(data, []byte("private evidence statement")) {
		t.Fatalf("scored output JSON persisted human review text: %s", data)
	}
	packets := ReviewPackets([]ReviewedSystemOutput{output})
	if len(packets) != 1 || packets[0].ClaimText != "private claim text" || len(packets[0].Evidence) != 1 {
		t.Fatalf("explicit review packet is incomplete: %#v", packets)
	}
}
