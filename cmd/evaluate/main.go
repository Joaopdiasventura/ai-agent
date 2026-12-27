package main

import (
	"encoding/json"
	"flag"
	"fmt"
	"os"

	"ai-agent/internal/agent"
	"ai-agent/internal/embedding"
	"ai-agent/internal/evaluation"
	"ai-agent/internal/generation"
)

func main() {
	split := flag.String("split", "dev", "evaluation split: dev or test")
	output := flag.String("out", "", "write machine-readable JSON report to this file")
	flag.Parse()
	cases, err := evaluation.LoadBenchmarkCases(*split)
	if err != nil {
		fail(err)
	}
	embedder, err := embedding.ConfiguredEmbedderFromEnv()
	if err != nil {
		fail(fmt.Errorf("configure embedding provider: %w", err))
	}
	if embedder == nil {
		embedder = embedding.HashEmbedder{Dimensions: 256}
	}
	deterministic, err := agent.NewWithComponents(nil, embedder)
	if err != nil {
		fail(err)
	}
	provider, err := generation.ConfiguredProviderFromEnv()
	if err != nil {
		fail(fmt.Errorf("configure generation provider: %w", err))
	}
	var configured *agent.Service
	if provider != nil {
		configured, err = agent.NewWithComponents(provider, embedder)
		if err != nil {
			fail(err)
		}
	}
	report, err := evaluation.RunBenchmark(*split, cases, deterministic, configured, provider != nil)
	if err != nil {
		fail(err)
	}
	fmt.Print(evaluation.FormatBenchmarkSummary(report))
	if *output == "" {
		return
	}
	data, err := json.MarshalIndent(report, "", "  ")
	if err != nil {
		fail(err)
	}
	if err := os.WriteFile(*output, append(data, '\n'), 0644); err != nil {
		fail(err)
	}
	fmt.Fprintf(os.Stdout, "json_report=%s\n", *output)
}

func fail(err error) {
	fmt.Fprintln(os.Stderr, err)
	os.Exit(1)
}
