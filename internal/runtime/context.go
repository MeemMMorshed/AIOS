package runtime

import (
	"context"
	"encoding/json"
	"errors"

	"github.com/MeemMMorshed/AIOS/internal/contextmgr"
	"github.com/MeemMMorshed/AIOS/internal/inference"
	"github.com/MeemMMorshed/AIOS/internal/memory"
	"github.com/MeemMMorshed/AIOS/internal/process"
)

// ContextStep persists run context around a centrally accounted inference call.
// Bounds and model configuration come from trusted runtime configuration.
type ContextStep struct {
	Store                              *memory.Store
	Inference                          *inference.Manager
	Context                            contextmgr.Manager
	Options                            contextmgr.Options
	Model                              string
	MaxOutput, TokenBound, CostBound   int64
	RetrievalNamespace, RetrievalQuery string
	Prepare                            func(process.ACB) ([]contextmgr.Group, error)
	Accept                             func(context.Context, process.ACB, inference.Response) (process.Result, error)
}

func (s ContextStep) Step(ctx context.Context, a process.ACB) (process.Result, error) {
	if s.Store == nil || s.Inference == nil || s.Prepare == nil || s.Accept == nil {
		return process.Result{}, errors.New("incomplete context step")
	}
	if s.Context.Count == nil || s.MaxOutput <= 0 || s.MaxOutput > int64(s.Options.OutputReserve) {
		return process.Result{}, errors.New("context counter and sufficient output reserve required")
	}
	session, err := s.Store.ForPrincipal(a.AgentID)
	if err != nil {
		return process.Result{}, err
	}
	conversation, revision, err := contextmgr.Load(ctx, session, a.AgentID, a.RunID)
	if errors.Is(err, memory.ErrUnavailable) {
		conversation = contextmgr.Conversation{RunID: a.RunID}
		err = nil
	}
	if err != nil {
		return process.Result{}, err
	}
	groups, err := s.Prepare(a)
	if err != nil {
		return process.Result{}, err
	}
	conversation.Groups = append(conversation.Groups, groups...)
	revision, err = contextmgr.Save(ctx, session, conversation, revision)
	if err != nil {
		return process.Result{}, err
	}
	if err = s.Inference.RegisterAccount(a.AgentID, a.TokenBudget, a.FinancialBudgetMicros); err != nil {
		return process.Result{}, err
	}
	var selection contextmgr.Selection
	switch s.Options.Strategy {
	case "summary":
		selection, err = s.Context.Summarize(ctx, conversation, s.Options, contextmgr.SummaryConfig{Manager: s.Inference, AgentID: a.AgentID, Model: s.Model, MaxOutput: s.MaxOutput, TokenBound: s.TokenBound, CostBound: s.CostBound})
	case "retrieval":
		selection, err = s.Context.Retrieve(ctx, conversation, s.Options, session, s.RetrievalNamespace, s.RetrievalQuery, 10)
	default:
		selection, err = s.Context.Select(conversation, s.Options)
	}
	if err != nil {
		return process.Result{}, err
	}
	raw, err := json.Marshal(selection.Groups)
	if err != nil {
		return process.Result{}, err
	}
	response, err := s.Inference.Complete(ctx, inference.Request{AgentID: a.AgentID, Model: s.Model, Prompt: string(raw), MaxTokens: s.MaxOutput}, s.TokenBound, s.CostBound)
	if err != nil {
		return process.Result{}, err
	}
	conversation.Groups = append(conversation.Groups, contextmgr.Group{Messages: []contextmgr.Message{{Role: "assistant", Content: response.Text}}})
	if _, err = contextmgr.Save(ctx, session, conversation, revision); err != nil {
		return process.Result{}, err
	}
	return s.Accept(ctx, a, response)
}
