package runtime

import (
	"context"
	"os"
	"testing"
	"time"

	"github.com/MeemMMorshed/AIOS/internal/config"
	"github.com/MeemMMorshed/AIOS/internal/contextmgr"
	"github.com/MeemMMorshed/AIOS/internal/inference"
	"github.com/MeemMMorshed/AIOS/internal/memory"
	"github.com/MeemMMorshed/AIOS/internal/process"
)

func TestContextStepPostgres(t *testing.T) {
	dsn := os.Getenv("AIOS_TEST_POSTGRES_DSN")
	if dsn == "" {
		t.Skip("AIOS_TEST_POSTGRES_DSN required")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	store, err := memory.Open(ctx, dsn)
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	if err = store.Migrate(ctx); err != nil {
		t.Fatal(err)
	}
	for _, strategy := range []string{"full", "window", "tokens", "summary", "retrieval"} {
		t.Run(strategy, func(t *testing.T) {
			ledger, _ := inference.New(inference.Config{Tokens: 100, Concurrency: 1, Attempts: 1, Timeout: time.Second}, fakeInference{})
			step := ContextStep{Store: store, Inference: ledger, Context: contextmgr.Manager{Count: contextmgr.EstimateBytes}, Options: contextmgr.Options{Strategy: strategy, Window: 2, InputBudget: 4096, OutputReserve: 5}, Model: "fake", MaxOutput: 5, TokenBound: 10, RetrievalNamespace: "facts", Prepare: func(a process.ACB) ([]contextmgr.Group, error) {
				return []contextmgr.Group{{Messages: []contextmgr.Message{{Role: "user", Content: "old"}}}, {Messages: []contextmgr.Message{{Role: "user", Content: "current"}}}}, nil
			}, Accept: func(context.Context, process.ACB, inference.Response) (process.Result, error) {
				return process.Result{Next: process.Completed}, nil
			}}
			r := newRuntime(t, config.Defaults(), step)
			a, err := r.Register(process.Spec{Name: strategy, Type: "context", TokenBudget: 100})
			if err != nil {
				t.Fatal(err)
			}
			session, _ := store.ForPrincipal(a.AgentID)
			defer session.Delete(context.Background(), "context", a.RunID)
			startRun(t, r, a.RunID)
			finished := waitRun(t, r, a.RunID)
			if finished.State != process.Completed {
				t.Fatal(finished.Failure)
			}
			saved, revision, err := contextmgr.Load(ctx, session, a.AgentID, a.RunID)
			if err != nil || revision != 2 || len(saved.Groups) != 3 || saved.Groups[2].Messages[0].Content != "ok" {
				t.Fatal(saved, revision, err)
			}
			account, _ := ledger.Account(a.AgentID)
			expected := int64(97)
			if strategy == "summary" {
				expected = 94
			}
			if account.RemainingTokens != expected {
				t.Fatal(account)
			}
		})
	}
}
