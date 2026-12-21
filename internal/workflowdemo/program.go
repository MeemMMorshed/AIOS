// Package workflowdemo provides a deterministic parent/child collaboration example.
package workflowdemo

import (
	"context"
	"encoding/json"
	"fmt"

	"github.com/MeemMMorshed/AIOS/internal/process"
	"github.com/MeemMMorshed/AIOS/internal/recovery"
	"github.com/MeemMMorshed/AIOS/internal/runtime"
)

type checkpoint struct {
	Stage  string   `json:"stage"`
	Values []int    `json:"values"`
	Seen   []string `json:"seen"`
	Sum    int      `json:"sum"`
}
type input struct {
	Checkpoint checkpoint
	Children   []recovery.Child
	Inbox      []recovery.Delivery
}
type childCheckpoint struct {
	Value int `json:"value"`
}

func validate(b json.RawMessage) error {
	var c checkpoint
	if json.Unmarshal(b, &c) != nil || len(c.Values) < 1 || len(c.Values) > 8 || (c.Stage != "spawn" && c.Stage != "collect" && c.Stage != "done") {
		return recovery.ErrInvalid
	}
	known := map[string]int{}
	for i, v := range c.Values {
		if v < -1000 || v > 1000 {
			return recovery.ErrInvalid
		}
		known[fmt.Sprintf("part-%d", i)] = v * v
	}
	sum := 0
	seen := map[string]bool{}
	for _, id := range c.Seen {
		v, ok := known[id]
		if !ok || seen[id] {
			return recovery.ErrInvalid
		}
		seen[id] = true
		sum += v
	}
	if sum != c.Sum || (c.Stage == "done" && len(seen) != len(c.Values)) {
		return recovery.ErrInvalid
	}
	return nil
}

func Spec(prefix string, values []int) (recovery.Spec, recovery.WorkflowPolicy, error) {
	b, _ := json.Marshal(checkpoint{Stage: "spawn", Values: append([]int(nil), values...)})
	if err := validate(b); err != nil {
		return recovery.Spec{}, recovery.WorkflowPolicy{}, err
	}
	s := recovery.Spec{Name: "sum-of-squares", Program: prefix + "-sum", CodeVersion: "1", Checkpoint: b, CallBudget: int64(len(values)*4 + 4), Capabilities: []string{"spawn:" + prefix + "-square:1", "compute.square", "message.receive"}}
	p := recovery.WorkflowPolicy{MaxDepth: 1, MaxDescendants: 8, MaxOutstanding: 8, MailboxCapacity: 16, MaxMessages: 32}
	return s, p, nil
}

func Programs(store *recovery.Store, prefix string) []runtime.DurableProgram {
	parent := runtime.DurableProgram{Name: prefix + "-sum", Version: "1", RequiredCapabilities: []string{"spawn:" + prefix + "-square:1", "compute.square"}, ValidateCheckpoint: validate,
		PrepareContext: func(ctx context.Context, r recovery.Run) (recovery.Intent, error) {
			var in input
			if err := json.Unmarshal(r.Checkpoint, &in.Checkpoint); err != nil {
				return recovery.Intent{}, err
			}
			if in.Checkpoint.Stage == "collect" {
				var err error
				in.Inbox, err = store.Inbox(ctx, r.Lease(), 100)
				if err != nil {
					return recovery.Intent{}, err
				}
				in.Children, err = store.Children(ctx, r.Lease(), "", 100)
				if err != nil {
					return recovery.Intent{}, err
				}
			}
			b, err := json.Marshal(in)
			return recovery.Intent{Name: "collaborate", Input: b, Pure: true}, err
		},
		Execute: func(ctx context.Context, r recovery.Run, op recovery.Operation) (recovery.Outcome, error) {
			var in input
			if err := json.Unmarshal(op.Input, &in); err != nil {
				return recovery.Outcome{}, err
			}
			c := in.Checkpoint
			actions := &recovery.Actions{}
			next := process.Waiting
			if c.Stage == "spawn" {
				for i, v := range c.Values {
					b, _ := json.Marshal(childCheckpoint{Value: v})
					actions.Delegate = append(actions.Delegate, recovery.Delegation{ID: fmt.Sprintf("part-%d", i), Spec: recovery.Spec{Name: "square", Program: prefix + "-square", CodeVersion: "1", Checkpoint: b, CallBudget: 2, Capabilities: []string{"compute.square"}}})
				}
				c.Stage = "collect"
			} else if c.Stage == "collect" {
				seen := map[string]bool{}
				for _, id := range c.Seen {
					seen[id] = true
				}
				for _, m := range in.Inbox {
					if m.Type != "runtime.child_result" {
						return recovery.Outcome{}, recovery.ErrDenied
					}
					matched := false
					for _, child := range in.Children {
						if child.RunID == m.Sender && child.RequestID == m.CorrelationID && child.Settled {
							matched = true
							if child.State != process.Completed {
								next = process.Failed
							} else if !seen[child.RequestID] {
								var value int
								if json.Unmarshal(child.Result, &value) != nil {
									return recovery.Outcome{}, recovery.ErrInvalid
								}
								c.Sum += value
								c.Seen = append(c.Seen, child.RequestID)
								seen[child.RequestID] = true
							}
							break
						}
					}
					if !matched {
						return recovery.Outcome{}, recovery.ErrInvalid
					}
					actions.Acknowledge = append(actions.Acknowledge, recovery.Acknowledgement{Sender: m.Sender, ID: m.ID})
				}
				if len(c.Seen) == len(c.Values) && next != process.Failed {
					next = process.Completed
					c.Stage = "done"
				}
			} else {
				return recovery.Outcome{}, recovery.ErrInvalid
			}
			b, _ := json.Marshal(c)
			result, _ := json.Marshal(map[string]int{"sum": c.Sum})
			return recovery.Outcome{Checkpoint: b, Result: result, Next: next, UsageKnown: true, Actions: actions}, ctx.Err()
		},
	}
	child := runtime.DurableProgram{Name: prefix + "-square", Version: "1", RequiredCapabilities: []string{"compute.square"}, ValidateCheckpoint: func(b json.RawMessage) error {
		var c childCheckpoint
		if json.Unmarshal(b, &c) != nil || c.Value < -1000 || c.Value > 1000 {
			return recovery.ErrInvalid
		}
		return nil
	},
		Prepare: func(r recovery.Run) (recovery.Intent, error) {
			return recovery.Intent{Name: "square", Input: r.Checkpoint, Pure: true}, nil
		},
		Execute: func(ctx context.Context, r recovery.Run, op recovery.Operation) (recovery.Outcome, error) {
			var c childCheckpoint
			if err := json.Unmarshal(op.Input, &c); err != nil {
				return recovery.Outcome{}, err
			}
			result, _ := json.Marshal(c.Value * c.Value)
			return recovery.Outcome{Checkpoint: op.Input, Result: result, Next: process.Completed, UsageKnown: true}, ctx.Err()
		},
	}
	return []runtime.DurableProgram{parent, child}
}
