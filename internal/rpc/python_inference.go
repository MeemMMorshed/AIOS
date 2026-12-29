package rpc

import (
	"context"
	"errors"
	"time"
	"unicode/utf8"

	"github.com/MeemMMorshed/AIOS/internal/inference"
)

// PythonInferencePolicy is supplied by the trusted host, never by a Python reply.
// TokenBound includes prompt, provider overhead and maximum output tokens.
// CostBound uses the host's integer currency unit, matching the provider adapter.
type PythonInferencePolicy struct {
	Model           string `json:"model"`
	MaxPromptBytes  int    `json:"max_prompt_bytes"`
	MaxOutputTokens int64  `json:"max_output_tokens"`
	TokenBound      int64  `json:"token_bound"`
	CostBound       int64  `json:"cost_bound"`
	AgentTokens     int64  `json:"agent_tokens"`
	AgentCost       int64  `json:"agent_cost"`
	TotalTokens     int64  `json:"total_tokens"`
	TotalCost       int64  `json:"total_cost"`
	Concurrency     int    `json:"concurrency"`
	TimeoutSeconds  int    `json:"timeout_seconds"`
}

type PythonObservation struct {
	Text       string `json:"text"`
	UsageKnown bool   `json:"usage_known"`
	Tokens     int64  `json:"tokens"`
	Cost       int64  `json:"cost"`
}

// PythonInference shares one admission ledger across all scheduled Python runs.
// Accounts use AgentID, preserving allowances across attempts in this host.
type PythonInference struct {
	policy  PythonInferencePolicy
	manager *inference.Manager
}

func NewPythonInference(policy PythonInferencePolicy, provider inference.Provider) (*PythonInference, error) {
	if policy.Model == "" || len(policy.Model) > 128 || policy.MaxPromptBytes < 1 || policy.MaxPromptBytes > 1024 || policy.MaxOutputTokens < 1 || policy.MaxOutputTokens > 4096 || policy.TokenBound < policy.MaxOutputTokens || policy.CostBound < 0 || policy.AgentTokens < policy.TokenBound || policy.AgentCost < policy.CostBound || policy.TotalTokens < policy.TokenBound || policy.TotalCost < policy.CostBound || policy.Concurrency < 1 || policy.Concurrency > 64 || policy.TimeoutSeconds < 1 || policy.TimeoutSeconds > 20 {
		return nil, errors.New("invalid Python inference policy")
	}
	m, err := inference.New(inference.Config{Tokens: policy.TotalTokens, Cost: policy.TotalCost, Concurrency: policy.Concurrency, Attempts: 1, Timeout: time.Duration(policy.TimeoutSeconds) * time.Second}, provider)
	if err != nil {
		return nil, err
	}
	return &PythonInference{policy: policy, manager: m}, nil
}

func (p *PythonInference) complete(ctx context.Context, agentID, prompt string) (PythonObservation, error) {
	if agentID == "" || len(prompt) == 0 || len(prompt) > p.policy.MaxPromptBytes || !utf8.ValidString(prompt) {
		return PythonObservation{}, errors.New("invalid Python inference request")
	}
	if err := p.manager.RegisterAccount(agentID, p.policy.AgentTokens, p.policy.AgentCost); err != nil {
		return PythonObservation{}, errors.New("Python inference account unavailable")
	}
	out, err := p.manager.Complete(ctx, inference.Request{AgentID: agentID, Model: p.policy.Model, Prompt: prompt, MaxTokens: p.policy.MaxOutputTokens}, p.policy.TokenBound, p.policy.CostBound)
	if err != nil {
		return PythonObservation{}, errors.New("Python inference failed or allowance unavailable")
	}
	if len(out.Text) > 16384 || !utf8.ValidString(out.Text) {
		return PythonObservation{}, errors.New("Python inference response exceeds protocol bounds")
	}
	return PythonObservation{Text: out.Text, UsageKnown: out.UsageKnown, Tokens: out.Tokens, Cost: out.Cost}, nil
}
