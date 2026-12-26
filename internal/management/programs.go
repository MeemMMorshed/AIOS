package management

import (
	"context"
	"encoding/json"
	"time"

	"github.com/MeemMMorshed/AIOS/internal/inference"
	"github.com/MeemMMorshed/AIOS/internal/process"
	"github.com/MeemMMorshed/AIOS/internal/runtime"
	"github.com/MeemMMorshed/AIOS/internal/tools"
)

// Programs are host-owned demonstrations. Browser clients cannot upload code,
// provider URLs, tool arguments or grants.
type Programs struct {
	Inference *inference.Manager
	Tools     *tools.Executor
}
type syntheticProvider struct{}

func (syntheticProvider) Complete(ctx context.Context, _ inference.Request) (inference.Response, error) {
	timer := time.NewTimer(100 * time.Millisecond)
	defer timer.Stop()
	select {
	case <-ctx.Done():
		return inference.Response{}, ctx.Err()
	case <-timer.C:
	}
	return inference.Response{Text: "5", Tokens: 20, UsageKnown: true}, nil
}
func NewPrograms() (*Programs, error) {
	ledger, err := inference.New(inference.Config{Tokens: 1000000, Concurrency: 4, Attempts: 1, Timeout: time.Second}, syntheticProvider{})
	if err != nil {
		return nil, err
	}
	d := tools.Calculator()
	d.Restricted = true
	executor, err := tools.New([]tools.Definition{d}, 4, 4096)
	if err != nil {
		return nil, err
	}
	return &Programs{ledger, executor}, nil
}
func calculation() tools.Request {
	return tools.Request{OperationID: "add", Tool: "calculator", Arguments: json.RawMessage(`{"operation":"add","a":2,"b":3}`)}
}
func (p *Programs) Step(ctx context.Context, a process.ACB) (process.Result, error) {
	switch a.Type {
	case "inference":
		step := runtime.InferenceStep{Manager: p.Inference, Prepare: func(process.ACB) (inference.Request, int64, int64, error) {
			return inference.Request{Model: "synthetic-arithmetic", Prompt: "2+3", MaxTokens: 20}, 100, 0, nil
		}, Accept: func(context.Context, process.ACB, inference.Response) (process.Result, error) {
			return process.Result{Next: process.Completed}, nil
		}}
		return step.Step(ctx, a)
	case "calculator":
		step := runtime.ToolStep{Executor: p.Tools, Prepare: func(process.ACB) (tools.Request, error) { return calculation(), nil }, Accept: func(context.Context, process.ACB, json.RawMessage) (process.Result, error) {
			return process.Result{Next: process.Completed}, nil
		}}
		return step.Step(ctx, a)
	case "waiting":
		if a.Step == 0 {
			return process.Result{Next: process.Waiting, WaitingReason: "explicit wake"}, nil
		}
	}
	timer := time.NewTimer(150 * time.Millisecond)
	defer timer.Stop()
	select {
	case <-ctx.Done():
		return process.Result{}, ctx.Err()
	case <-timer.C:
	}
	if a.Step >= 4 {
		return process.Result{Next: process.Completed}, nil
	}
	return process.Result{Next: process.Ready}, nil
}
