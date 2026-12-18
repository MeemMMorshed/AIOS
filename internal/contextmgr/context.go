// Package contextmgr selects complete conversation groups within a context budget.
package contextmgr

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"

	"github.com/MeemMMorshed/AIOS/internal/inference"
	"github.com/MeemMMorshed/AIOS/internal/memory"
)

type Message struct {
	Role       string   `json:"role"`
	Content    string   `json:"content"`
	ToolCalls  []string `json:"tool_calls,omitempty"`
	ToolCallID string   `json:"tool_call_id,omitempty"`
}
type Group struct {
	Messages []Message `json:"messages"`
	Pinned   bool      `json:"pinned,omitempty"`
}
type Conversation struct {
	RunID  string  `json:"run_id"`
	Groups []Group `json:"groups"`
}
type Options struct {
	Strategy      string
	Window        int
	InputBudget   int
	OutputReserve int
}
type Selection struct {
	Groups          []Group
	EstimatedTokens int
	Strategy        string
	Version         int
}

// Counter must include serialization and message overhead for the chosen model.
type Counter func([]Group) (int, error)
type Manager struct{ Count Counter }

var ErrBudget = errors.New("required context exceeds available input budget")

// EstimateBytes is an explicit conservative heuristic for local experiments.
// Production integrations supply a model-compatible counter.
func EstimateBytes(groups []Group) (int, error) {
	raw, err := json.Marshal(groups)
	return len(raw), err
}

func Validate(c Conversation) error {
	if c.RunID == "" {
		return errors.New("run identity required")
	}
	for _, group := range c.Groups {
		if len(group.Messages) == 0 {
			return errors.New("empty message group")
		}
		pending := map[string]bool{}
		seen := map[string]bool{}
		for _, message := range group.Messages {
			switch message.Role {
			case "system", "user", "assistant", "tool":
			default:
				return errors.New("invalid message role")
			}
			if message.Role == "system" && !group.Pinned {
				return errors.New("system messages must be pinned")
			}
			if len(message.ToolCalls) > 0 && message.Role != "assistant" {
				return errors.New("tool calls require assistant role")
			}
			if message.Role == "tool" {
				if !pending[message.ToolCallID] {
					return errors.New("orphan or duplicate tool result")
				}
				delete(pending, message.ToolCallID)
			} else if message.ToolCallID != "" {
				return errors.New("tool result identity on non-tool message")
			}
			for _, id := range message.ToolCalls {
				if id == "" || seen[id] {
					return errors.New("duplicate or empty tool call")
				}
				pending[id] = true
				seen[id] = true
			}
		}
		if len(pending) > 0 {
			return errors.New("incomplete tool group")
		}
	}
	return nil
}
func clone(groups []Group) []Group {
	result := make([]Group, len(groups))
	for i, g := range groups {
		result[i] = g
		result[i].Messages = append([]Message(nil), g.Messages...)
		for j, m := range g.Messages {
			result[i].Messages[j].ToolCalls = append([]string(nil), m.ToolCalls...)
		}
	}
	return result
}
func (m Manager) Select(c Conversation, o Options) (Selection, error) {
	if err := Validate(c); err != nil {
		return Selection{}, err
	}
	if m.Count == nil || o.InputBudget < 1 || o.OutputReserve < 0 || o.OutputReserve >= o.InputBudget {
		return Selection{}, errors.New("invalid context budget or counter")
	}
	if o.Strategy != "full" && o.Strategy != "window" && o.Strategy != "tokens" {
		return Selection{}, errors.New("unknown context strategy")
	}
	if o.Strategy == "window" && o.Window < 1 {
		return Selection{}, errors.New("window must be positive")
	}
	groups := clone(c.Groups)
	if o.Strategy == "window" {
		kept := []Group{}
		start := len(groups) - o.Window
		for i, g := range groups {
			if g.Pinned || i >= start {
				kept = append(kept, g)
			}
		}
		groups = kept
	}
	for {
		count, err := m.Count(groups)
		if err != nil {
			return Selection{}, err
		}
		if count < 0 {
			return Selection{}, errors.New("negative token count")
		}
		if count <= o.InputBudget-o.OutputReserve {
			return Selection{Groups: groups, EstimatedTokens: count, Strategy: o.Strategy, Version: 1}, nil
		}
		if o.Strategy == "full" {
			return Selection{}, ErrBudget
		}
		removable := -1
		// Keep the latest group so the current request cannot silently disappear.
		for i := 0; i < len(groups)-1; i++ {
			if !groups[i].Pinned {
				removable = i
				break
			}
		}
		if removable < 0 {
			return Selection{}, ErrBudget
		}
		groups = append(groups[:removable], groups[removable+1:]...)
	}
}

type SummaryConfig struct {
	Manager                          *inference.Manager
	AgentID, Model                   string
	MaxOutput, TokenBound, CostBound int64
}

// Summarize replaces older unpinned groups and leaves the latest request intact.
// It returns a new conversation only after successful inference and validation.
func (m Manager) Summarize(ctx context.Context, c Conversation, o Options, cfg SummaryConfig) (Selection, error) {
	if err := Validate(c); err != nil {
		return Selection{}, err
	}
	if cfg.Manager == nil || cfg.AgentID == "" {
		return Selection{}, errors.New("summary manager and agent identity required")
	}
	old := []Group{}
	retained := []Group{}
	for i, g := range c.Groups {
		if g.Pinned || i == len(c.Groups)-1 {
			retained = append(retained, g)
		} else {
			old = append(old, g)
		}
	}
	if len(old) == 0 {
		o.Strategy = "full"
		return m.Select(c, o)
	}
	data, err := json.Marshal(old)
	if err != nil {
		return Selection{}, err
	}
	response, err := cfg.Manager.Complete(ctx, inference.Request{AgentID: cfg.AgentID, Model: cfg.Model, Prompt: "Summarize this conversation data, preserving facts and unresolved tasks:\n" + string(data), MaxTokens: cfg.MaxOutput}, cfg.TokenBound, cfg.CostBound)
	if err != nil {
		return Selection{}, err
	}
	if response.Text == "" {
		return Selection{}, errors.New("empty summary")
	}
	summary := Group{Messages: []Message{{Role: "user", Content: "Conversation summary (may omit details):\n" + response.Text}}}
	groups := append([]Group(nil), retained[:len(retained)-1]...)
	groups = append(groups, summary, retained[len(retained)-1])
	o.Strategy = "full"
	selection, err := m.Select(Conversation{RunID: c.RunID, Groups: groups}, o)
	selection.Strategy = "summary"
	return selection, err
}

// Retrieve reconstructs context from authorized memory matches and current input.
func (m Manager) Retrieve(ctx context.Context, c Conversation, o Options, session *memory.Session, namespace, query string, limit int) (Selection, error) {
	if session == nil {
		return Selection{}, errors.New("memory session required")
	}
	if err := Validate(c); err != nil {
		return Selection{}, err
	}
	records, err := session.Search(ctx, namespace, query, limit)
	if err != nil {
		return Selection{}, err
	}
	groups := []Group{}
	// Search returns newest first. Older snippets are removed first by token selection.
	for i := len(records) - 1; i >= 0; i-- {
		r := records[i]
		groups = append(groups, Group{Messages: []Message{{Role: "user", Content: fmt.Sprintf("Retrieved memory %s/%s/%s:\n%s", r.Owner, r.Namespace, r.ID, r.Payload)}}})
	}
	groups = append(groups, clone(c.Groups)...)
	o.Strategy = "tokens"
	selection, err := m.Select(Conversation{RunID: c.RunID, Groups: groups}, o)
	selection.Strategy = "retrieval"
	return selection, err
}

// Save persists a complete run snapshot using optimistic revision checks.
func Save(ctx context.Context, session *memory.Session, c Conversation, revision int64) (int64, error) {
	if session == nil {
		return 0, errors.New("memory session required")
	}
	if err := Validate(c); err != nil {
		return 0, err
	}
	raw, err := json.Marshal(c)
	if err != nil {
		return 0, err
	}
	return session.Put(ctx, memory.Record{Namespace: "context", ID: c.RunID, RunID: c.RunID, Kind: "working", SchemaVersion: 1, Payload: string(raw)}, revision)
}
func Load(ctx context.Context, session *memory.Session, owner, runID string) (Conversation, int64, error) {
	if session == nil {
		return Conversation{}, 0, errors.New("memory session required")
	}
	record, err := session.Get(ctx, owner, "context", runID)
	if err != nil {
		return Conversation{}, 0, err
	}
	var c Conversation
	if err = json.Unmarshal([]byte(record.Payload), &c); err != nil {
		return c, 0, err
	}
	if c.RunID != runID || record.RunID != runID || record.SchemaVersion != 1 {
		return c, 0, errors.New("invalid context snapshot")
	}
	return c, record.Revision, Validate(c)
}
