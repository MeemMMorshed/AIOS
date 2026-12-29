package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/MeemMMorshed/AIOS/internal/rpc"
)

func TestPythonInferenceConfiguration(t *testing.T) {
	valid := rpc.PythonInferencePolicy{Model: "model", MaxPromptBytes: 128, MaxOutputTokens: 8, TokenBound: 32, CostBound: 1, AgentTokens: 64, AgentCost: 2, TotalTokens: 128, TotalCost: 4, Concurrency: 1, TimeoutSeconds: 1}
	for _, test := range []struct {
		name, provider, endpoint string
		mutate                   func(*rpc.PythonInferencePolicy)
		success                  bool
	}{
		{"offline", "synthetic", "", nil, true},
		{"tls", "openai", "https://example.invalid/chat", nil, true},
		{"loopback", "ollama", "http://127.0.0.1:1/api/chat", nil, true},
		{"plaintext", "openai", "http://example.invalid/chat", nil, false},
		{"unknown", "other", "", nil, false},
		{"ignored-endpoint", "synthetic", "https://example.invalid", nil, false},
		{"missing-cost", "openai", "https://example.invalid/chat", func(p *rpc.PythonInferencePolicy) { p.CostBound = 0 }, false},
		{"negative-account", "synthetic", "", func(p *rpc.PythonInferencePolicy) { p.AgentTokens = -1 }, false},
		{"excessive-timeout", "synthetic", "", func(p *rpc.PythonInferencePolicy) { p.TimeoutSeconds = 21 }, false},
	} {
		t.Run(test.name, func(t *testing.T) {
			policy := valid
			if test.mutate != nil {
				test.mutate(&policy)
			}
			data, _ := json.Marshal(map[string]any{"provider": test.provider, "endpoint": test.endpoint, "policy": policy})
			path := filepath.Join(t.TempDir(), "config.json")
			if err := os.WriteFile(path, data, 0600); err != nil {
				t.Fatal(err)
			}
			_, err := loadPythonInference(path)
			if (err == nil) != test.success {
				t.Fatal(err)
			}
		})
	}
	for _, data := range []string{`{"provider":"synthetic","surprise":true}`, `{} {}`, strings.Repeat(" ", 4097)} {
		path := filepath.Join(t.TempDir(), "config.json")
		if err := os.WriteFile(path, []byte(data), 0600); err != nil {
			t.Fatal(err)
		}
		if _, err := loadPythonInference(path); err == nil {
			t.Fatal("invalid configuration accepted")
		}
	}
}
