package main

import (
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"os"
	"path/filepath"

	"ai-agent/internal/agent"
	"ai-agent/internal/evaluation"
	"ai-agent/internal/ranking"
)

type commandReport struct {
	Experiment evaluation.RerankerExperiment `json:"experiment"`
	Artifact   artifactSummary               `json:"artifact"`
}

type artifactSummary struct {
	Path                string `json:"path"`
	ModelType           string `json:"model_type"`
	TrainingFingerprint string `json:"training_data_fingerprint"`
	Checksum            string `json:"checksum"`
}

func main() {
	folds := flag.Int("folds", 4, "grouped development cross-validation folds")
	artifactPath := flag.String("artifact", "/tmp/ai-agent-reranker-v1.json", "path for the versioned development-trained artifact")
	flag.Parse()
	if flag.NArg() != 0 {
		fail(errors.New("reranker command accepts no positional arguments; it always loads development data only"))
	}
	cases, err := evaluation.LoadBenchmarkCases("dev")
	if err != nil {
		fail(err)
	}
	service, err := agent.NewWithProvider(nil)
	if err != nil {
		fail(err)
	}
	experiment, artifact, err := evaluation.RunRerankerExperiment(cases, service, *folds)
	if err != nil {
		fail(err)
	}
	if err := os.MkdirAll(filepath.Dir(*artifactPath), 0o700); err != nil {
		fail(err)
	}
	if err := ranking.WriteLearnedArtifact(*artifactPath, artifact); err != nil {
		fail(err)
	}
	report := commandReport{Experiment: experiment, Artifact: artifactSummary{Path: *artifactPath, ModelType: artifact.ModelType, TrainingFingerprint: artifact.TrainingFingerprint, Checksum: artifact.Checksum}}
	encoder := json.NewEncoder(os.Stdout)
	encoder.SetIndent("", "  ")
	if err := encoder.Encode(report); err != nil {
		fail(err)
	}
}

func fail(err error) {
	fmt.Fprintln(os.Stderr, err)
	os.Exit(1)
}
