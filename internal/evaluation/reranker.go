package evaluation

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"math"
	"sort"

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
	Fold              int             `json:"fold"`
	TrainingCaseIDs   []string        `json:"training_case_ids"`
	ValidationCaseIDs []string        `json:"validation_case_ids"`
	TrainingPairs     int             `json:"training_pairs"`
	Baseline          RerankerMetrics `json:"baseline"`
	Learned           RerankerMetrics `json:"learned"`
	Wins              int             `json:"wins"`
	Regressions       int             `json:"regressions"`
	Ties              int             `json:"ties"`
}

type RerankerExperiment struct {
	Split             string          `json:"split"`
	ModelType         string          `json:"model_type"`
	FeatureNames      []string        `json:"feature_names"`
	FoldCount         int             `json:"fold_count"`
	QuestionCount     int             `json:"question_count"`
	TrainingPairCount int             `json:"training_pair_count_all_dev"`
	Baseline          RerankerMetrics `json:"baseline_out_of_fold"`
	Learned           RerankerMetrics `json:"learned_out_of_fold"`
	Wins              int             `json:"wins"`
	Regressions       int             `json:"regressions"`
	Ties              int             `json:"ties"`
	Limitation        string          `json:"limitation"`
	Folds             []RerankerFold  `json:"folds"`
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
	if foldCount < 2 {
		return RerankerExperiment{}, ranking.LearnedArtifact{}, fmt.Errorf("fold count must be at least two")
	}
	foldCount = min(foldCount, len(cases))
	items := make([]rerankerCase, 0, len(cases))
	for _, current := range cases {
		debug, err := service.DebugWithMode(current.Question, retrieval.ModeHybrid)
		if err != nil {
			return RerankerExperiment{}, ranking.LearnedArtifact{}, fmt.Errorf("collect candidates for %s: %w", current.ID, err)
		}
		items = append(items, rerankerCase{benchmark: current, baseline: debug.Ranking})
	}
	sort.Slice(items, func(i, j int) bool { return items[i].benchmark.ID < items[j].benchmark.ID })
	foldFor := make(map[string]int, len(items))
	for i, item := range items {
		foldFor[item.benchmark.ID] = i % foldCount
	}

	result := RerankerExperiment{
		Split: "dev", ModelType: ranking.LearnedModelType,
		FeatureNames: ranking.LearnedFeatureNames(), FoldCount: foldCount,
		QuestionCount: len(items),
		Limitation:    "Grouped out-of-fold development results are a small-data experiment, not held-out evidence of generalization. Groups use case IDs because no reviewed paraphrase-family labels exist.",
		Folds:         make([]RerankerFold, 0, foldCount),
	}
	allBaseline := make([]metricRow, 0, len(items))
	allLearned := make([]metricRow, 0, len(items))
	for fold := 0; fold < foldCount; fold++ {
		train, validation := partition(items, foldFor, fold)
		pairs := pairsFor(train)
		if len(pairs) == 0 {
			return RerankerExperiment{}, ranking.LearnedArtifact{}, fmt.Errorf("fold %d has no labeled positive-negative candidate pairs", fold)
		}
		trainCases := make([]BenchmarkCase, 0, len(train))
		trainingIDs := make([]string, 0, len(train))
		validationIDs := make([]string, 0, len(validation))
		for _, item := range train {
			trainCases = append(trainCases, item.benchmark)
			trainingIDs = append(trainingIDs, item.benchmark.ID)
		}
		for _, item := range validation {
			validationIDs = append(validationIDs, item.benchmark.ID)
		}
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
		result.Folds = append(result.Folds, RerankerFold{Fold: fold, TrainingCaseIDs: trainingIDs, ValidationCaseIDs: validationIDs, TrainingPairs: len(pairs), Baseline: summarizeRows(foldBaselineRows), Learned: summarizeRows(foldLearnedRows), Wins: wins, Regressions: regressions, Ties: ties})
		result.Wins += wins
		result.Regressions += regressions
		result.Ties += ties
	}
	result.Baseline = summarizeRows(allBaseline)
	result.Learned = summarizeRows(allLearned)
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
	return result, artifact, nil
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
