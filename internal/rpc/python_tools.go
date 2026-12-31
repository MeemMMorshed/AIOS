package rpc

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"sync"

	"github.com/MeemMMorshed/AIOS/internal/process"
	"github.com/MeemMMorshed/AIOS/internal/tools"
)

type pythonToolRequest struct {
	Name      string          `json:"name"`
	Arguments json.RawMessage `json:"arguments"`
}
type pythonToolObservation struct {
	Name   string          `json:"name"`
	Result json.RawMessage `json:"result"`
}

// PythonTools owns grants and operation identities. Python cannot approve calls.
type PythonTools struct {
	mu         sync.Mutex
	executor   *tools.Executor
	principals map[string]bool
}

// NewPythonTools exposes only the existing read-only calculator. Its existing
// schema, 100-call per-principal quota and output limits remain authoritative.
func NewPythonTools(concurrency int) (*PythonTools, error) {
	executor, err := tools.New([]tools.Definition{tools.Calculator()}, concurrency, 10000)
	if err != nil {
		return nil, err
	}
	return &PythonTools{executor: executor, principals: make(map[string]bool)}, nil
}

func (p *PythonTools) execute(ctx context.Context, a process.ACB, request pythonToolRequest) (pythonToolObservation, error) {
	p.mu.Lock()
	if !p.principals[a.AgentID] {
		if err := p.executor.SetGrants(a.AgentID, []string{"calculator"}); err != nil {
			p.mu.Unlock()
			return pythonToolObservation{}, errors.New("Python tool account unavailable")
		}
		p.principals[a.AgentID] = true
	}
	p.mu.Unlock()
	session, err := p.executor.ForPrincipal(a.AgentID, a.RunID)
	if err != nil {
		return pythonToolObservation{}, errors.New("Python tool identity invalid")
	}
	out, err := session.Execute(ctx, tools.Request{OperationID: fmt.Sprintf("python-step-%d", a.Step), Tool: request.Name, Arguments: request.Arguments})
	if err != nil {
		return pythonToolObservation{}, errors.New("Python tool denied, unavailable or failed")
	}
	return pythonToolObservation{Name: request.Name, Result: out}, nil
}
