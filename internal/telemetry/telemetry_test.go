package telemetry

import (
	"bytes"
	"context"
	"log/slog"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestBoundedNestedSpansAndMetrics(t *testing.T) {
	var logs bytes.Buffer
	h := New(slog.New(slog.NewJSONHandler(&logs, nil)), nil)
	defer h.Close(context.Background())
	ctx, end := Begin(h.Context(context.Background(), "run-a", "root-a"), "step")
	_, child := Begin(ctx, "provider")
	child("ok")
	end("ok")
	end("failed")
	spans := h.Spans("run-a")
	if len(spans) != 2 || spans[0].TraceID != spans[1].TraceID || spans[0].ParentID != spans[1].SpanID {
		t.Fatal(spans)
	}
	for range 520 {
		_, end := Begin(ctx, "untrusted-name")
		end("untrusted-result")
	}
	if len(h.Spans("")) != 512 || h.Totals().Evicted != 10 {
		t.Fatal(h.Totals())
	}
	h.Usage(3, 5, true)
	h.Usage(0, 0, false)
	h.Event("permission_denied")
	rec := httptest.NewRecorder()
	h.Handler().ServeHTTP(rec, httptest.NewRequest("GET", "/metrics", nil))
	raw := rec.Body.String()
	for _, want := range []string{"aios_inference_tokens_total 3", "aios_inference_cost_units_total 5", "aios_inference_unknown_usage_total 1", "go_goroutines"} {
		if !strings.Contains(raw, want) {
			t.Fatal(want)
		}
	}
	for _, private := range []string{"run-a", "root-a", "untrusted-name", "untrusted-result"} {
		if strings.Contains(raw, private) {
			t.Fatal("unbounded metric label", private)
		}
	}
	if strings.Contains(logs.String(), "untrusted-name") {
		t.Fatal("untrusted span name logged")
	}
}
func TestOTLPEndpointValidation(t *testing.T) {
	for _, endpoint := range []string{"http://example.com", "http://localhost:4318", "https://user:secret@example.com", "ftp://127.0.0.1", "https://example.com?key=secret"} {
		if _, err := OTLP(context.Background(), endpoint); err == nil {
			t.Fatal(endpoint)
		}
	}
}
