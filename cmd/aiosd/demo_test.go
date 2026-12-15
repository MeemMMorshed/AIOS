package main

import (
	"bytes"
	"context"
	"encoding/json"
	"testing"

	"github.com/MeemMMorshed/AIOS/internal/process"
)

func TestMockDemoWithBackpressure(t *testing.T) {
	t.Parallel()
	var out, stderr bytes.Buffer
	code := run([]string{"--demo-mock", "--agents", "12", "--steps", "3", "--step-delay", "0s"}, &out, &stderr, func(key string) (string, bool) {
		if key == "AIOS_QUEUE_CAPACITY" || key == "AIOS_WORKERS" {
			return "1", true
		}
		return "", false
	})
	var report demoReport
	if code != 0 || json.Unmarshal(out.Bytes(), &report) != nil {
		t.Fatalf("demo failed: code=%d stderr=%s out=%s", code, &stderr, &out)
	}
	if report.Mode != "mock" || report.Workers != 1 || len(report.Runs) != 12 {
		t.Fatalf("invalid report: %+v", report)
	}
	ids := make(map[string]bool)
	for _, run := range report.Runs {
		if run.State != process.Completed || run.Steps != 3 || run.HistoryEvents != 8 || run.RunID == "" || ids[run.RunID] {
			t.Fatalf("invalid run: %+v", run)
		}
		ids[run.RunID] = true
	}
}

func TestCancelledDemo(t *testing.T) {
	t.Parallel()
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	var out, stderr bytes.Buffer
	code := runContext(ctx, []string{"--demo-mock"}, &out, &stderr, func(string) (string, bool) { return "", false })
	if code != 1 || out.Len() != 0 {
		t.Fatalf("cancelled demo reported success: %d %s", code, &out)
	}
}
