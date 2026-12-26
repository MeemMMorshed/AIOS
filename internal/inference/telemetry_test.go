package inference

import (
	"bytes"
	"context"
	"errors"
	"log/slog"
	"strings"
	"testing"
	"time"

	"github.com/MeemMMorshed/AIOS/internal/telemetry"
)

type observedProvider struct{ calls int }

func (p *observedProvider) Complete(context.Context, Request) (Response, error) {
	p.calls++
	if p.calls == 1 {
		return Response{Text: "private-output-marker", Tokens: 3, UsageKnown: true}, nil
	}
	return Response{}, errors.New("private-error-marker")
}
func TestTelemetryUsageAndPayloadPrivacy(t *testing.T) {
	var logs bytes.Buffer
	h := telemetry.New(slog.New(slog.NewJSONHandler(&logs, nil)), nil)
	defer h.Close(context.Background())
	p := &observedProvider{}
	manager, err := New(Config{Tokens: 20, Concurrency: 1, Attempts: 1, Timeout: time.Second}, p)
	if err != nil {
		t.Fatal(err)
	}
	ctx, end := telemetry.Begin(h.Context(context.Background(), "run", "root"), "step")
	for range 2 {
		_, _ = manager.Complete(ctx, Request{Model: "private-model-marker", Prompt: "private-prompt-marker", MaxTokens: 2}, 5, 0)
	}
	end("failed")
	totals := h.Totals()
	if totals.Tokens != 3 || totals.UnknownUsage != 1 || totals.Operations["provider_failed"] != 1 {
		t.Fatal(totals)
	}
	if strings.Contains(logs.String(), "private-") {
		t.Fatal("payload reached logs")
	}
	spans := h.Spans("run")
	if len(spans) != 5 {
		t.Fatal(spans)
	}
	for _, s := range spans {
		if s.TraceID != spans[0].TraceID {
			t.Fatal("nested correlation lost")
		}
	}
}
