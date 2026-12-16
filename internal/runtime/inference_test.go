package runtime

import (
	"context"
	"github.com/MeemMMorshed/AIOS/internal/config"
	"github.com/MeemMMorshed/AIOS/internal/inference"
	"github.com/MeemMMorshed/AIOS/internal/process"
	"testing"
	"time"
)

type fakeInference struct{}

func (fakeInference) Complete(context.Context, inference.Request) (inference.Response, error) {
	return inference.Response{Text: "ok", Tokens: 3, UsageKnown: true}, nil
}
func TestInferenceLifecycleAndBudget(t *testing.T) {
	m, _ := inference.New(inference.Config{Tokens: 100, Concurrency: 1, Attempts: 1, Timeout: time.Second}, fakeInference{})
	step := InferenceStep{Manager: m, Prepare: func(process.ACB) (inference.Request, int64, int64, error) {
		return inference.Request{Model: "fake", MaxTokens: 2}, 4, 0, nil
	}, Accept: func(_ context.Context, a process.ACB, r inference.Response) (process.Result, error) {
		if r.Text != "ok" {
			t.Error(r)
		}
		return process.Result{Next: process.Ready}, nil
	}}
	r := newRuntime(t, config.Defaults(), step)
	a, e := r.Register(process.Spec{Name: "inference", Type: "text", TokenBudget: 6})
	if e != nil {
		t.Fatal(e)
	}
	startRun(t, r, a.RunID)
	out := waitRun(t, r, a.RunID)
	if out.State != process.Failed || out.Step != 1 {
		t.Fatal(out.State, out.Step)
	}
	account, ok := m.Account(a.AgentID)
	if !ok || account.RemainingTokens != 3 || account.Active != 0 {
		t.Fatal(account)
	}
	if m.Stats().RemainingTokens != 97 {
		t.Fatal(m.Stats())
	}
}
