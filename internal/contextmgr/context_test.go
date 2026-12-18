package contextmgr

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/MeemMMorshed/AIOS/internal/inference"
)

func conversation() Conversation {
	return Conversation{RunID: "run", Groups: []Group{
		{Pinned: true, Messages: []Message{{Role: "system", Content: "rules"}}},
		{Messages: []Message{{Role: "assistant", ToolCalls: []string{"call"}}, {Role: "tool", ToolCallID: "call", Content: "answer"}}},
		{Messages: []Message{{Role: "user", Content: "question"}}},
	}}
}
func countMessages(groups []Group) (int, error) {
	n := 0
	for _, g := range groups {
		n += len(g.Messages)
	}
	return n, nil
}
func TestSelectionInvariants(t *testing.T) {
	m := Manager{Count: countMessages}
	for _, strategy := range []string{"window", "tokens"} {
		original := conversation()
		selected, err := m.Select(original, Options{Strategy: strategy, Window: 1, InputBudget: 3, OutputReserve: 1})
		if err != nil || len(selected.Groups) != 2 || !selected.Groups[0].Pinned {
			t.Fatal(selected, err)
		}
		selected.Groups[0].Messages[0].Content = "changed"
		if original.Groups[0].Messages[0].Content != "rules" {
			t.Fatal("aliased snapshot")
		}
	}
	if _, err := m.Select(conversation(), Options{Strategy: "tokens", InputBudget: 2, OutputReserve: 1}); !errors.Is(err, ErrBudget) {
		t.Fatal(err)
	}
	if _, err := m.Select(conversation(), Options{Strategy: "full", InputBudget: 3}); !errors.Is(err, ErrBudget) {
		t.Fatal(err)
	}
	broken := conversation()
	broken.Groups[1].Messages = broken.Groups[1].Messages[:1]
	if Validate(broken) == nil {
		t.Fatal("accepted split tool group")
	}
	broken = conversation()
	broken.Groups[0].Pinned = false
	if Validate(broken) == nil {
		t.Fatal("accepted unpinned system")
	}
}

type summaryProvider struct{}

func (summaryProvider) Complete(context.Context, inference.Request) (inference.Response, error) {
	return inference.Response{Text: "summary", Tokens: 5, UsageKnown: true}, nil
}
func TestSummaryAccountingAndFailure(t *testing.T) {
	ledger, _ := inference.New(inference.Config{Tokens: 100, Concurrency: 1, Attempts: 1, Timeout: time.Second}, summaryProvider{})
	ledger.RegisterAccount("owner", 10, 0)
	cfg := SummaryConfig{Manager: ledger, AgentID: "owner", Model: "fake", MaxOutput: 5, TokenBound: 10}
	m := Manager{Count: countMessages}
	selected, err := m.Summarize(context.Background(), conversation(), Options{InputBudget: 5}, cfg)
	if err != nil || selected.Strategy != "summary" || selected.Groups[1].Messages[0].Role != "user" {
		t.Fatal(selected, err)
	}
	account, _ := ledger.Account("owner")
	if account.RemainingTokens != 5 {
		t.Fatal(account)
	}
	if _, err = m.Summarize(context.Background(), conversation(), Options{InputBudget: 5}, cfg); !errors.Is(err, inference.ErrBudget) {
		t.Fatal(err)
	}
}
