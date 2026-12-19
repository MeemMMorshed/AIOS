package runtime

import (
	"context"
	"encoding/json"
	"errors"

	"github.com/MeemMMorshed/AIOS/internal/process"
	"github.com/MeemMMorshed/AIOS/internal/tools"
)

// ToolStep derives identity from the runtime ACB. Host code provisions grants before
// Start and approves exact requests while the run is Waiting, then calls Wake.
type ToolStep struct {
	Executor *tools.Executor
	Prepare  func(process.ACB) (tools.Request, error)
	Accept   func(context.Context, process.ACB, json.RawMessage) (process.Result, error)
}

func (s ToolStep) Step(ctx context.Context, a process.ACB) (process.Result, error) {
	if s.Executor == nil || s.Prepare == nil || s.Accept == nil {
		return process.Result{}, errors.New("incomplete tool step")
	}
	session, err := s.Executor.ForPrincipal(a.AgentID, a.RunID)
	if err != nil {
		return process.Result{}, err
	}
	req, err := s.Prepare(a)
	if err != nil {
		return process.Result{}, err
	}
	out, err := session.Execute(ctx, req)
	if errors.Is(err, tools.ErrApproval) {
		return process.Result{Next: process.Waiting, WaitingReason: "tool approval required"}, nil
	}
	if err != nil {
		return process.Result{}, err
	}
	return s.Accept(ctx, a, out)
}
