package main

import (
	"os"
	"path/filepath"
	"testing"
)

func TestNextReportPathPreservesEarlierReports(t *testing.T) {
	base := filepath.Join(t.TempDir(), "human-review-v1-dev.json")
	if got := nextReportPath(base); got != base {
		t.Fatalf("first report path = %q, want %q", got, base)
	}
	if err := os.WriteFile(base, []byte("historical"), 0o600); err != nil {
		t.Fatal(err)
	}
	want := filepath.Join(filepath.Dir(base), "human-review-v1-dev-run-2.json")
	if got := nextReportPath(base); got != want {
		t.Fatalf("next report path = %q, want %q", got, want)
	}
	data, err := os.ReadFile(base)
	if err != nil {
		t.Fatal(err)
	}
	if string(data) != "historical" {
		t.Fatalf("existing report was changed: %q", data)
	}
}
