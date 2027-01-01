package agent

import (
	"io"
	"log/slog"
	"testing"
)

func BenchmarkServiceAnswer(b *testing.B) {
	service, err := NewWithProvider(nil)
	if err != nil {
		b.Fatal(err)
	}
	previousLogger := slog.Default()
	slog.SetDefault(slog.New(slog.NewTextHandler(io.Discard, nil)))
	b.Cleanup(func() { slog.SetDefault(previousLogger) })
	question := "Where did João use Kafka?"
	b.ReportAllocs()

	for b.Loop() {
		if _, err := service.Answer(question); err != nil {
			b.Fatal(err)
		}
	}
}
