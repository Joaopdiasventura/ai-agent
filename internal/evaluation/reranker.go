package evaluation

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"math"
	"sort"

	"ai-agent/internal/agent"
	"ai-agent/internal/domain"
	"ai-agent/internal/knowledge"
	"ai-agent/internal/ranking"
	"ai-agent/internal/retrieval"
)

type RerankerMetrics struct {
	Cases      int     `json:"cases"`
	Answerable int     `json:"answerable_cases"`
	RecallAt5  float64 `json:"recall_at_5"`
	MRR        float64 `json:"mrr"`
	NDCGAt5    float64 `json:"ndcg_at_5"`
}

type RerankerFold struct {
	Fold               int             `json:"fold"`
	TrainingCaseIDs    []string        `json:"training_case_ids"`
	ValidationCaseIDs  []string        `json:"validation_case_ids"`
	TrainingGroupIDs   []string        `json:"training_group_ids"`
	ValidationGroupIDs []string        `json:"validation_group_ids"`
	TrainingPairs      int             `json:"training_pairs"`
	Baseline           RerankerMetrics `json:"baseline"`
	Learned            RerankerMetrics `json:"learned"`
	Wins               int             `json:"wins"`
	Regressions        int             `json:"regressions"`
	Ties               int             `json:"ties"`
}

type RerankerGroupMetrics struct {
	Key         string          `json:"key"`
	Baseline    RerankerMetrics `json:"baseline"`
	Learned     RerankerMetrics `json:"learned"`
	Wins        int             `json:"wins"`
	Regressions int             `json:"regressions"`
	Ties        int             `json:"ties"`
}

type RerankerExperiment struct {
	Split               string                 `json:"split"`
	ModelType           string                 `json:"model_type"`
	FeatureNames        []string               `json:"feature_names"`
	FoldCount           int                    `json:"fold_count"`
	QuestionCount       int                    `json:"question_count"`
	GroupCount          int                    `json:"group_count"`
	TrainingPairCount   int                    `json:"training_pair_count_all_dev"`
	TrainingFingerprint string                 `json:"training_data_fingerprint"`
	ArtifactChecksum    string                 `json:"artifact_checksum"`
	Baseline            RerankerMetrics        `json:"baseline_out_of_fold"`
	Learned             RerankerMetrics        `json:"learned_out_of_fold"`
	Wins                int                    `json:"wins"`
	Regressions         int                    `json:"regressions"`
	Ties                int                    `json:"ties"`
	Limitation          string                 `json:"limitation"`
	Folds               []RerankerFold         `json:"folds"`
	OutOfFoldCases      []RerankerCaseResult   `json:"out_of_fold_cases"`
	ByCategory          []RerankerGroupMetrics `json:"by_category"`
	ByLanguage          []RerankerGroupMetrics `json:"by_language"`
}

type RerankerCaseResult struct {
	ID                string              `json:"id"`
	GroupID           string              `json:"group_id"`
	Category          Category            `json:"category"`
	Language          domain.Language     `json:"language"`
	ExpectedAnswer    bool                `json:"expected_answer"`
	ActualAnswer      bool                `json:"actual_answer"`
	CitedFactIDs      []domain.FactID     `json:"cited_fact_ids,omitempty"`
	RecallAt5         float64             `json:"recall_at_5"`
	MRR               float64             `json:"mrr"`
	NDCGAt5           float64             `json:"ndcg_at_5"`
	BaselineRecallAt5 float64             `json:"baseline_recall_at_5"`
	BaselineMRR       float64             `json:"baseline_mrr"`
	BaselineNDCGAt5   float64             `json:"baseline_ndcg_at_5"`
	ClaimFingerprints []string            `json:"claim_fingerprints,omitempty"`
	ClaimCount        int                 `json:"claim_count"`
	CitedClaims       int                 `json:"cited_claims"`
	CitationRefs      int                 `json:"citation_references"`
	ValidRefs         int                 `json:"valid_citation_references"`
	Unsupported       int                 `json:"unsupported_claims"`
	ReviewPacket      []ClaimReviewPacket `json:"-"`
}

type rerankerCase struct {
	benchmark BenchmarkCase
	baseline  ranking.Result
}

// RunRerankerExperiment uses only its supplied cases. The command that exposes
// this function loads only the dev split. Every question and its candidates
// remain within one validation fold.
func RunRerankerExperiment(cases []BenchmarkCase, service BenchmarkDebugger, foldCount int) (RerankerExperiment, ranking.LearnedArtifact, error) {
	if len(cases) < 2 {
		return RerankerExperiment{}, ranking.LearnedArtifact{}, fmt.Errorf("grouped cross-validation requires at least two questions")
	}
	if service == nil {
		return RerankerExperiment{}, ranking.LearnedArtifact{}, fmt.Errorf("deterministic service is required")
	}
	base, err := knowledge.New()
	if err != nil {
		return RerankerExperiment{}, ranking.LearnedArtifact{}, err
	}
	if foldCount < 2 {
		return RerankerExperiment{}, ranking.LearnedArtifact{}, fmt.Errorf("fold count must be at least two")
	}
	items := make([]rerankerCase, 0, len(cases))
	for _, current := range cases {
		debug, err := service.DebugWithMode(current.Question, retrieval.ModeHybrid)
		if err != nil {
			return RerankerExperiment{}, ranking.LearnedArtifact{}, fmt.Errorf("collect candidates for %s: %w", current.ID, err)
		}
		items = append(items, rerankerCase{benchmark: current, baseline: debug.Ranking})
	}
	sort.Slice(items, func(i, j int) bool { return items[i].benchmark.ID < items[j].benchmark.ID })
	groups := make([]string, 0, len(items))
	seenGroups := make(map[string]struct{}, len(items))
	groupForCase := make(map[string]string, len(items))
	for _, item := range items {
		groupID := item.benchmark.GroupID
		if groupID == "" {
			groupID = item.benchmark.ID
		}
		groupForCase[item.benchmark.ID] = groupID
		if _, found := seenGroups[groupID]; !found {
			seenGroups[groupID] = struct{}{}
			groups = append(groups, groupID)
		}
	}
	sort.Strings(groups)
	foldCount = min(foldCount, len(groups))
	foldFor := make(map[string]int, len(groups))
	for i, groupID := range groups {
		foldFor[groupID] = i % foldCount
	}

	result := RerankerExperiment{
		Split: "dev", ModelType: ranking.LearnedModelType,
		FeatureNames: ranking.LearnedFeatureNames(), FoldCount: foldCount,
		QuestionCount: len(items), GroupCount: len(groups),
		Limitation: "Grouped out-of-fold development results are a small-data experiment, not held-out evidence of generalization.",
		Folds:      make([]RerankerFold, 0, foldCount),
	}
	for _, item := range items {
		if item.benchmark.GroupID == "" {
			result.Limitation += " Missing group IDs fall back to case IDs, so unrecorded paraphrase families may cross folds."
			break
		}
	}
	allBaseline := make([]metricRow, 0, len(items))
	allLearned := make([]metricRow, 0, len(items))
	for fold := 0; fold < foldCount; fold++ {
		train, validation := partitionByGroup(items, foldFor, groupForCase, fold)
		pairs := pairsFor(train)
		if len(pairs) == 0 {
			return RerankerExperiment{}, ranking.LearnedArtifact{}, fmt.Errorf("fold %d has no labeled positive-negative candidate pairs", fold)
		}
		trainCases := make([]BenchmarkCase, 0, len(train))
		trainingIDs := make([]string, 0, len(train))
		validationIDs := make([]string, 0, len(validation))
		trainingGroups := make(map[string]struct{})
		validationGroups := make(map[string]struct{})
		for _, item := range train {
			trainCases = append(trainCases, item.benchmark)
			trainingIDs = append(trainingIDs, item.benchmark.ID)
			trainingGroups[groupForCase[item.benchmark.ID]] = struct{}{}
		}
		for _, item := range validation {
			validationIDs = append(validationIDs, item.benchmark.ID)
			validationGroups[groupForCase[item.benchmark.ID]] = struct{}{}
		}
		trainingGroupIDs := sortedMapKeys(trainingGroups)
		validationGroupIDs := sortedMapKeys(validationGroups)
		fingerprint, err := dataFingerprint(trainCases)
		if err != nil {
			return RerankerExperiment{}, ranking.LearnedArtifact{}, err
		}
		model, err := ranking.TrainPairwise(pairs, fingerprint, ranking.DefaultPairwiseConfig())
		if err != nil {
			return RerankerExperiment{}, ranking.LearnedArtifact{}, fmt.Errorf("train fold %d: %w", fold, err)
		}
		foldBaselineRows := make([]metricRow, 0, len(validation))
		foldLearnedRows := make([]metricRow, 0, len(validation))
		wins, regressions, ties := 0, 0, 0
		for _, item := range validation {
			baselineRow := measureRanking(item.benchmark, item.baseline.Candidates)
			learnedResult, err := model.Rerank(item.baseline)
			if err != nil {
				return RerankerExperiment{}, ranking.LearnedArtifact{}, err
			}
			learnedRow := measureRanking(item.benchmark, learnedResult.Candidates)
			foldBaselineRows = append(foldBaselineRows, baselineRow)
			foldLearnedRows = append(foldLearnedRows, learnedRow)
			allBaseline = append(allBaseline, baselineRow)
			allLearned = append(allLearned, learnedRow)
			if learnedDebugger, ok := service.(interface {
				DebugWithLearnedReranker(string, retrieval.Mode, ranking.LearnedArtifact) (agent.DebugResult, error)
			}); ok {
				debug, err := learnedDebugger.DebugWithLearnedReranker(item.benchmark.Question, retrieval.ModeHybrid, model)
				if err != nil {
					return RerankerExperiment{}, ranking.LearnedArtifact{}, fmt.Errorf("evaluate learned answer for %s: %w", item.benchmark.ID, err)
				}
				groupID := item.benchmark.GroupID
				if groupID == "" {
					groupID = item.benchmark.ID
				}
				fingerprints := make([]string, 0, len(debug.Result.Claims))
				citedClaims, references, validReferences, unsupported := 0, 0, 0, 0
				selected := debug.Plan.FactIDs()
				returned := debug.Result.EvidenceIDs()
				for _, claim := range debug.Result.Claims {
					fingerprints = append(fingerprints, ClaimFingerprint(claim.Text, claim.FactIDs))
					claimValid := false
					if len(claim.FactIDs) == 0 {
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
				result.OutOfFoldCases = append(result.OutOfFoldCases, RerankerCaseResult{
					ID: item.benchmark.ID, GroupID: groupID, Category: item.benchmark.Category,
					Language: item.benchmark.Language, ExpectedAnswer: item.benchmark.Answerable,
					ActualAnswer: debug.Result.HasResponse, CitedFactIDs: debug.Result.EvidenceIDs(),
					RecallAt5: learnedRow.recall, MRR: learnedRow.rr, NDCGAt5: learnedRow.ndcg,
					BaselineRecallAt5: baselineRow.recall, BaselineMRR: baselineRow.rr, BaselineNDCGAt5: baselineRow.ndcg,
					ClaimFingerprints: fingerprints, ClaimCount: len(debug.Result.Claims), CitedClaims: citedClaims,
					CitationRefs: references, ValidRefs: validReferences, Unsupported: unsupported,
					ReviewPacket: claimReviewPackets(item.benchmark.ID, groupID, item.benchmark.Language, item.benchmark.Category, item.benchmark.Question, "hybrid_learned", debug),
				})
			}
			if item.benchmark.Answerable {
				if learnedRow.rr > baselineRow.rr {
					wins++
				} else if learnedRow.rr < baselineRow.rr {
					regressions++
				} else {
					ties++
				}
			}
		}
		result.Folds = append(result.Folds, RerankerFold{Fold: fold, TrainingCaseIDs: trainingIDs, ValidationCaseIDs: validationIDs, TrainingGroupIDs: trainingGroupIDs, ValidationGroupIDs: validationGroupIDs, TrainingPairs: len(pairs), Baseline: summarizeRows(foldBaselineRows), Learned: summarizeRows(foldLearnedRows), Wins: wins, Regressions: regressions, Ties: ties})
		result.Wins += wins
		result.Regressions += regressions
		result.Ties += ties
	}
	result.Baseline = summarizeRows(allBaseline)
	result.Learned = summarizeRows(allLearned)
	result.ByCategory = groupRerankerCases(result.OutOfFoldCases, true)
	result.ByLanguage = groupRerankerCases(result.OutOfFoldCases, false)
	allPairs := pairsFor(items)
	result.TrainingPairCount = len(allPairs)
	fingerprint, err := dataFingerprint(cases)
	if err != nil {
		return RerankerExperiment{}, ranking.LearnedArtifact{}, err
	}
	artifact, err := ranking.TrainPairwise(allPairs, fingerprint, ranking.DefaultPairwiseConfig())
	if err != nil {
		return RerankerExperiment{}, ranking.LearnedArtifact{}, fmt.Errorf("train final development artifact: %w", err)
	}
	result.TrainingFingerprint = artifact.TrainingFingerprint
	result.ArtifactChecksum = artifact.Checksum
	return result, artifact, nil
}

func groupRerankerCases(cases []RerankerCaseResult, byCategory bool) []RerankerGroupMetrics {
	grouped := make(map[string][]RerankerCaseResult)
	for _, current := range cases {
		key := string(current.Language)
		if byCategory {
			key = string(current.Category)
		}
		grouped[key] = append(grouped[key], current)
	}
	keys := make([]string, 0, len(grouped))
	for key := range grouped {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	result := make([]RerankerGroupMetrics, 0, len(keys))
	for _, key := range keys {
		baselineRows := make([]metricRow, 0, len(grouped[key]))
		learnedRows := make([]metricRow, 0, len(grouped[key]))
		group := RerankerGroupMetrics{Key: key}
		for _, current := range grouped[key] {
			baselineRows = append(baselineRows, metricRow{answerable: current.ExpectedAnswer, recall: current.BaselineRecallAt5, rr: current.BaselineMRR, ndcg: current.BaselineNDCGAt5})
			learnedRows = append(learnedRows, metricRow{answerable: current.ExpectedAnswer, recall: current.RecallAt5, rr: current.MRR, ndcg: current.NDCGAt5})
			if current.ExpectedAnswer {
				if current.MRR > current.BaselineMRR {
					group.Wins++
				} else if current.MRR < current.BaselineMRR {
					group.Regressions++
				} else {
					group.Ties++
				}
			}
		}
		group.Baseline = summarizeRows(baselineRows)
		group.Learned = summarizeRows(learnedRows)
		result = append(result, group)
	}
	return result
}

func partition(items []rerankerCase, foldFor map[string]int, fold int) ([]rerankerCase, []rerankerCase) {
	train := make([]rerankerCase, 0, len(items))
	validation := make([]rerankerCase, 0, len(items))
	for _, item := range items {
		if foldFor[item.benchmark.ID] == fold {
			validation = append(validation, item)
		} else {
			train = append(train, item)
		}
	}
	return train, validation
}

func partitionByGroup(items []rerankerCase, foldFor map[string]int, groupForCase map[string]string, fold int) ([]rerankerCase, []rerankerCase) {
	train := make([]rerankerCase, 0, len(items))
	validation := make([]rerankerCase, 0, len(items))
	for _, item := range items {
		groupID := groupForCase[item.benchmark.ID]
		if foldFor[groupID] == fold {
			validation = append(validation, item)
		} else {
			train = append(train, item)
		}
	}
	return train, validation
}

func sortedMapKeys(values map[string]struct{}) []string {
	keys := make([]string, 0, len(values))
	for key := range values {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	return keys
}

func pairsFor(items []rerankerCase) []ranking.PairExample {
	var pairs []ranking.PairExample
	for _, item := range items {
		var positives, negatives [][]float64
		for _, candidate := range item.baseline.Candidates {
			features := ranking.CandidateFeatures(candidate)
			if containsFact(item.benchmark.RelevantIDs, candidate.FactID) {
				positives = append(positives, features)
			} else {
				negatives = append(negatives, features)
			}
		}
		for _, positive := range positives {
			for _, negative := range negatives {
				pairs = append(pairs, ranking.PairExample{Positive: positive, Negative: negative})
			}
		}
	}
	return pairs
}

type metricRow struct {
	answerable bool
	recall     float64
	rr         float64
	ndcg       float64
}

func measureRanking(current BenchmarkCase, candidates []ranking.Candidate) metricRow {
	row := metricRow{answerable: current.Answerable}
	if !current.Answerable {
		return row
	}
	recovered, first := 0, 0
	actualDCG := 0.0
	for index, candidate := range candidates {
		if !containsFact(current.RelevantIDs, candidate.FactID) {
			continue
		}
		if first == 0 {
			first = index + 1
		}
		if index < 5 {
			recovered++
			actualDCG += 1 / math.Log2(float64(index+2))
		}
	}
	row.recall = float64(recovered) / float64(len(current.RelevantIDs))
	if first > 0 {
		row.rr = 1 / float64(first)
	}
	ideal := 0.0
	for i := 0; i < min(5, len(current.RelevantIDs)); i++ {
		ideal += 1 / math.Log2(float64(i+2))
	}
	if ideal > 0 {
		row.ndcg = actualDCG / ideal
	}
	return row
}

func summarizeRows(rows []metricRow) RerankerMetrics {
	result := RerankerMetrics{Cases: len(rows)}
	for _, row := range rows {
		if row.answerable {
			result.Answerable++
			result.RecallAt5 += row.recall
			result.MRR += row.rr
			result.NDCGAt5 += row.ndcg
		}
	}
	if result.Answerable > 0 {
		result.RecallAt5 /= float64(result.Answerable)
		result.MRR /= float64(result.Answerable)
		result.NDCGAt5 /= float64(result.Answerable)
	}
	return result
}

func dataFingerprint(cases []BenchmarkCase) (string, error) {
	ordered := append([]BenchmarkCase(nil), cases...)
	sort.Slice(ordered, func(i, j int) bool { return ordered[i].ID < ordered[j].ID })
	data, err := json.Marshal(ordered)
	if err != nil {
		return "", err
	}
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:]), nil
}
