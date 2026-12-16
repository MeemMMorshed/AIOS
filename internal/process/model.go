package process

import "time"

// Spec is registration metadata, not an authorization grant enforced in Phase 2.
type Spec struct {
	EstimatedTokens       int64    `json:"estimated_tokens"`
	Name                  string   `json:"name"`
	Type                  string   `json:"type"`
	ParentAgentID         string   `json:"parent_agent_id,omitempty"`
	Priority              int      `json:"priority"`
	TokenBudget           int64    `json:"token_budget"`
	FinancialBudgetMicros int64    `json:"financial_budget_micros"`
	Currency              string   `json:"currency,omitempty"`
	Tools                 []string `json:"tools,omitempty"`
	Permissions           []string `json:"permissions,omitempty"`
	WorkingMemoryRef      string   `json:"working_memory_ref,omitempty"`
}

// ACB is a detached snapshot. Token/cost fields stay zero without real inference.
type ACB struct {
	Spec
	AgentID         string    `json:"agent_id"`
	RunID           string    `json:"run_id"`
	PreviousRunID   string    `json:"previous_run_id,omitempty"`
	Attempt         uint64    `json:"attempt"`
	State           State     `json:"state"`
	CreatedAt       time.Time `json:"created_at"`
	StartedAt       time.Time `json:"started_at"`
	UpdatedAt       time.Time `json:"updated_at"`
	FinishedAt      time.Time `json:"finished_at"`
	Step            uint64    `json:"step"`
	Generation      uint64    `json:"generation"`
	Version         uint64    `json:"version"`
	PauseRequested  bool      `json:"pause_requested"`
	CancelRequested bool      `json:"cancel_requested"`
	WaitingReason   string    `json:"waiting_reason,omitempty"`
	TokensConsumed  int64     `json:"tokens_consumed"`
	CostMicros      int64     `json:"cost_micros"`
	CheckpointRef   string    `json:"checkpoint_ref,omitempty"`
	Failure         *Failure  `json:"failure,omitempty"`
}

// Failure messages are safe public descriptions. RetrySafe is a trusted executor
// assertion, not something an untrusted agent will be allowed to grant itself.
// It asserts that the entire attempt can be repeated from step zero, including
// previously successful steps, not just that the failing step can be retried.
type Failure struct {
	Code      string `json:"code"`
	Message   string `json:"message"`
	RetrySafe bool   `json:"retry_safe"`
}

func (f *Failure) Error() string { return f.Message }

// Result commits one completed step. Next is Ready (continue), Waiting (park),
// or Completed. Waiting requires a reason and an explicit Wake from the runtime.
type Result struct {
	Next          State
	WaitingReason string
}

type Event struct {
	Sequence uint64    `json:"sequence"`
	At       time.Time `json:"at"`
	From     State     `json:"from"`
	To       State     `json:"to"`
	Action   string    `json:"action"`
	Step     uint64    `json:"step"`
}

// HistoryPage reports eviction explicitly; callers paginate using NextAfter.
type HistoryPage struct {
	Events         []Event `json:"events"`
	OldestSequence uint64  `json:"oldest_sequence"`
	LatestSequence uint64  `json:"latest_sequence"`
	NextAfter      uint64  `json:"next_after"`
	Truncated      bool    `json:"truncated"`
}
