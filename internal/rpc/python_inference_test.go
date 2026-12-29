package rpc

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/MeemMMorshed/AIOS/internal/inference"
	"github.com/MeemMMorshed/AIOS/internal/process"
)

type pythonProviderFunc func(context.Context, inference.Request) (inference.Response, error)

func (f pythonProviderFunc) Complete(ctx context.Context, r inference.Request) (inference.Response, error) {
	return f(ctx, r)
}

func pythonPolicy() PythonInferencePolicy {
	return PythonInferencePolicy{Model: "host-model", MaxPromptBytes: 128, MaxOutputTokens: 8, TokenBound: 32, CostBound: 4, AgentTokens: 64, AgentCost: 8, TotalTokens: 128, TotalCost: 16, Concurrency: 1, TimeoutSeconds: 1}
}

func TestPythonInferenceBudgetAndIdentity(t *testing.T) {
	var calls atomic.Int32
	p, err := NewPythonInference(pythonPolicy(), pythonProviderFunc(func(_ context.Context, r inference.Request) (inference.Response, error) {
		calls.Add(1)
		if r.AgentID != "stable-agent" || r.Model != "host-model" || r.MaxTokens != 8 || r.Prompt != "prompt" {
			t.Error("host authority changed", r.Model, r.MaxTokens)
		}
		return inference.Response{Text: "answer"}, nil // Unknown usage retains each full reservation.
	}))
	if err != nil {
		t.Fatal(err)
	}
	for range 2 {
		out, err := p.complete(context.Background(), "stable-agent", "prompt")
		if err != nil || out.Text != "answer" || out.UsageKnown {
			t.Fatal(out, err)
		}
	}
	if _, err = p.complete(context.Background(), "stable-agent", "prompt"); err == nil {
		t.Fatal("allowance replenished")
	}
	if calls.Load() != 2 {
		t.Fatal("over-budget call reached provider")
	}
	account, _ := p.manager.Account("stable-agent")
	if account.RemainingTokens != 0 || account.RemainingCost != 0 {
		t.Fatal(account)
	}
	for _, prompt := range []string{"", strings.Repeat("x", 129)} {
		if _, err = p.complete(context.Background(), "other", prompt); err == nil {
			t.Fatal("invalid prompt accepted")
		}
	}
	if calls.Load() != 2 {
		t.Fatal("invalid prompt reached provider")
	}
}

func TestPythonInferenceConcurrencyAndCancellation(t *testing.T) {
	entered := make(chan struct{})
	p, err := NewPythonInference(pythonPolicy(), pythonProviderFunc(func(ctx context.Context, _ inference.Request) (inference.Response, error) {
		close(entered)
		<-ctx.Done()
		return inference.Response{}, ctx.Err()
	}))
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	done := make(chan error, 1)
	go func() { _, err := p.complete(ctx, "first", "prompt"); done <- err }()
	<-entered
	if _, err = p.complete(context.Background(), "second", "prompt"); err == nil {
		t.Fatal("capacity limit bypassed")
	}
	cancel()
	if err = <-done; err == nil {
		t.Fatal("cancellation ignored")
	}
	a, _ := p.manager.Account("first")
	b, _ := p.manager.Account("second")
	if a.RemainingTokens != 32 || b.RemainingTokens != 64 || p.manager.Stats().Active != 0 {
		t.Fatal(a, b, p.manager.Stats())
	}
}

func TestPythonInferenceResponseFailureKeepsAccounting(t *testing.T) {
	for _, test := range []struct {
		name string
		out  inference.Response
		err  error
	}{
		{"private-error", inference.Response{}, errors.New("credential-secret")},
		{"oversized", inference.Response{Text: strings.Repeat("x", 16385), Tokens: 12, Cost: 2, UsageKnown: true}, nil},
	} {
		t.Run(test.name, func(t *testing.T) {
			p, _ := NewPythonInference(pythonPolicy(), pythonProviderFunc(func(context.Context, inference.Request) (inference.Response, error) { return test.out, test.err }))
			_, err := p.complete(context.Background(), "agent", "prompt")
			if err == nil || strings.Contains(err.Error(), "credential-secret") {
				t.Fatal("failure exposed or accepted")
			}
			a, _ := p.manager.Account("agent")
			want := int64(32)
			if test.out.UsageKnown {
				want = 52
			}
			if a.RemainingTokens != want {
				t.Fatal("accounting lost", a)
			}
		})
	}
}

func TestPythonInferenceRoundTripAndActionBounds(t *testing.T) {
	interpreter, err := exec.LookPath("python3")
	if err != nil {
		t.Skip("python3 required")
	}
	interpreter, _ = filepath.Abs(interpreter)
	for _, test := range []struct {
		name, code string
		wantCalls  int32
		success    bool
	}{
		{"observation", `import json,sys,os
r=json.load(sys.stdin)
assert "AIOS_PROVIDER_API_KEY" not in os.environ
if "inference" not in r:
 print('{"version":1,"action":"infer","inference":{"prompt":"prompt"}}')
else:
 assert r["step"] == 7 and r["inference"]["text"] == "answer"
 print('{"version":1,"action":"complete"}')`, 1, true},
		{"repeat", `print('{"version":1,"action":"infer","inference":{"prompt":"prompt"}}')`, 1, false},
		{"override", `print('{"version":1,"action":"infer","inference":{"prompt":"prompt","model":"other"}}')`, 0, false},
		{"extra-payload", `print('{"version":1,"action":"complete","inference":{"prompt":"prompt"}}')`, 0, false},
		{"missing-payload", `print('{"version":1,"action":"infer"}')`, 0, false},
	} {
		t.Run(test.name, func(t *testing.T) {
			t.Setenv("AIOS_PROVIDER_API_KEY", "credential-secret")
			var calls atomic.Int32
			p, _ := NewPythonInference(pythonPolicy(), pythonProviderFunc(func(context.Context, inference.Request) (inference.Response, error) {
				calls.Add(1)
				return inference.Response{Text: "answer", Tokens: 12, Cost: 2, UsageKnown: true}, nil
			}))
			path := filepath.Join(t.TempDir(), "agent.py")
			if err := os.WriteFile(path, []byte(test.code), 0600); err != nil {
				t.Fatal(err)
			}
			stepper := PythonStepper{Interpreter: interpreter, Program: path, Inference: p}
			a := process.ACB{AgentID: "agent", RunID: "run", Step: 7, Spec: process.Spec{Type: "python"}}
			out, err := stepper.Step(context.Background(), a)
			if (err == nil) != test.success || (test.success && out.Next != process.Completed) || calls.Load() != test.wantCalls {
				t.Fatal(out, err, calls.Load())
			}
			if test.wantCalls == 1 {
				account, _ := p.manager.Account("agent")
				if account.RemainingTokens != 52 || account.RemainingCost != 6 {
					t.Fatal("follow-up changed completed inference accounting", account)
				}
			}
			stepper.Inference = nil
			if _, err = stepper.Step(context.Background(), a); err == nil {
				t.Fatal("disabled inference accepted")
			}
		})
	}
}
