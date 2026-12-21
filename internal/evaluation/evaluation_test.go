package evaluation

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"testing"
	"time"
)

func rows(t *testing.T, b *bytes.Buffer) []map[string]any {
	t.Helper()
	decoder := json.NewDecoder(b)
	var result []map[string]any
	for {
		var row map[string]any
		err := decoder.Decode(&row)
		if errors.Is(err, io.EOF) {
			return result
		}
		if err != nil {
			t.Fatal(err)
		}
		result = append(result, row)
	}
}
func TestFixturesAndRetention(t *testing.T) {
	d, err := Fixtures()
	if err != nil {
		t.Fatal(err)
	}
	var out bytes.Buffer
	if err = Context(context.Background(), NewWriter(&out), d, nil); err != nil {
		t.Fatal(err)
	}
	result := rows(t, &out)
	if len(result) != 54 {
		t.Fatal(len(result))
	}
	for _, row := range result {
		strategy := row["strategy"]
		if strategy == "retrieval" {
			if row["outcome"] != "skipped" {
				t.Fatal(row)
			}
			continue
		}
		if row["selected_bytes"].(float64) > row["budget_bytes"].(float64)-64 {
			t.Fatal("exceeded context budget", row)
		}
		if strategy == "summary" && row["budget_bytes"] == float64(1024) && row["success"] != true {
			t.Fatal("extractive summary lost facts", row)
		}
		if strategy == "summary-lossy" && row["success"] != false {
			t.Fatal("lossy summary scored successful", row)
		}
		if strategy == "full" && row["budget_bytes"] == float64(4096) && row["success"] != true {
			t.Fatal("full context lost facts", row)
		}
		if strategy == "full" && row["budget_bytes"] == float64(512) && row["outcome"] != "budget_rejected" {
			t.Fatal("expected rejection", row)
		}
	}
}
func TestRoutingTradeoffs(t *testing.T) {
	d, err := Fixtures()
	if err != nil {
		t.Fatal(err)
	}
	var out bytes.Buffer
	if err = Routing(NewWriter(&out), d); err != nil {
		t.Fatal(err)
	}
	successes := map[string]int{}
	costs := map[string]float64{}
	for _, row := range rows(t, &out) {
		p := row["policy"].(string)
		if row["success"] == true {
			successes[p]++
		}
		costs[p] += row["simulated_cost_units"].(float64)
	}
	if successes["fixed"] != 6 || successes["cheapest"] != 2 || successes["fastest"] != 4 || successes["cost-qualified"] != 6 || costs["cost-qualified"] >= costs["fixed"] {
		t.Fatal(successes, costs)
	}
}
func TestRuntimeOutcomesAndBounds(t *testing.T) {
	d, err := Fixtures()
	if err != nil {
		t.Fatal(err)
	}
	for _, policy := range []string{"direct", "fcfs", "rr", "priority", "token"} {
		t.Run(policy, func(t *testing.T) {
			var out bytes.Buffer
			ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
			defer cancel()
			c := RuntimeConfig{Agents: 12, Workers: 4, ProviderCapacity: 1, Policy: policy, Distribution: "skewed", Delay: time.Microsecond, Seed: 42}
			if err := Runtime(ctx, NewWriter(&out), d, c, 0); err != nil {
				t.Fatal(err)
			}
			result := rows(t, &out)
			if len(result) != 13 {
				t.Fatal(len(result))
			}
			last := result[12]
			if last["successful"] != float64(12) || last["simulated_tokens"] != float64(24) || last["peak_active_steps"].(float64) > 4 || last["step_busy_fraction"].(float64) > 1 {
				t.Fatal(last)
			}
			for _, row := range result[:12] {
				if row["success"] != true || row["queue_wait_ns"].(float64) < 0 || row["turnaround_ns"].(float64) < row["service_ns"].(float64) {
					t.Fatal(row)
				}
			}
		})
	}
}

type brokenWriter struct{}

func (brokenWriter) Write([]byte) (int, error) { return 0, io.ErrClosedPipe }
func TestOutputErrorsAndInvalidConfig(t *testing.T) {
	d, _ := Fixtures()
	if !errors.Is(Routing(NewWriter(brokenWriter{}), d), io.ErrClosedPipe) {
		t.Fatal("lost writer error")
	}
	if Runtime(context.Background(), NewWriter(io.Discard), d, RuntimeConfig{}, 0) == nil {
		t.Fatal("invalid config accepted")
	}
	c := RuntimeConfig{Agents: 5, Workers: 2, ProviderCapacity: 1, Policy: "direct", Distribution: "uniform", Delay: time.Millisecond}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if !errors.Is(Runtime(ctx, NewWriter(io.Discard), d, c, 0), context.Canceled) {
		t.Fatal("lost cancellation")
	}
}
