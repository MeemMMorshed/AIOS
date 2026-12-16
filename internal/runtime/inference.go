package runtime

import (
	"context"
	"errors"
	"github.com/MeemMMorshed/AIOS/internal/inference"
	"github.com/MeemMMorshed/AIOS/internal/process"
)

// InferenceStep executes one trusted text request through the central manager.
// Prepare and Accept run outside runtime locks and must honor context cancellation.
// Provider credentials and allowance bounds belong to trusted host code.
type InferenceStep struct {
	Manager *inference.Manager
	Prepare func(process.ACB) (inference.Request, int64, int64, error)
	Accept  func(context.Context, process.ACB, inference.Response) (process.Result, error)
}

func (s InferenceStep) Step(ctx context.Context, a process.ACB) (process.Result, error) {
	if s.Manager == nil || s.Prepare == nil || s.Accept == nil {
		return process.Result{}, errors.New("incomplete inference step")
	}
	if e := s.Manager.RegisterAccount(a.AgentID, a.TokenBudget, a.FinancialBudgetMicros); e != nil {
		return process.Result{}, e
	}
	req, tokens, cost, e := s.Prepare(a)
	if e != nil {
		return process.Result{}, e
	}
	req.AgentID = a.AgentID
	out, e := s.Manager.Complete(ctx, req, tokens, cost)
	if e != nil {
		return process.Result{}, e
	}
	return s.Accept(ctx, a, out)
}
