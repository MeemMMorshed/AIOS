package main

import (
	"bytes"
	"encoding/json"
	"strings"
	"testing"
)

func TestCommand(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name string
		args []string
		env  map[string]string
		code int
		out  string
	}{
		{"default help", nil, nil, 0, "in-memory mock execution"},
		{"help", []string{"--help"}, nil, 0, "Usage:"},
		{"version ignores config", []string{"--version"}, map[string]string{"AIOS_WORKERS": "bad"}, 0, version},
		{"config", []string{"--check-config"}, map[string]string{"AIOS_WORKERS": "3"}, 0, `"workers": 3`},
		{"invalid config", []string{"--check-config"}, map[string]string{"AIOS_WORKERS": "0"}, 2, "AIOS_WORKERS"},
		{"conflicting flags", []string{"--version", "--check-config"}, nil, 2, "choose"},
		{"unknown flag", []string{"--serve"}, nil, 2, "flag provided but not defined"},
		{"positional argument", []string{"start"}, nil, 2, "positional"},
		{"demo flags need mode", []string{"--agents", "2"}, nil, 2, "demo flags"},
		{"demo count", []string{"--demo-mock", "--agents", "0"}, nil, 2, "agents must be positive"},
		{"demo steps", []string{"--demo-mock", "--steps", "0"}, nil, 2, "steps must be positive"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			var stdout, stderr bytes.Buffer
			code := run(tc.args, &stdout, &stderr, func(key string) (string, bool) {
				value, ok := tc.env[key]
				return value, ok
			})
			if code != tc.code {
				t.Fatalf("exit code %d, want %d; stderr: %s", code, tc.code, stderr.String())
			}
			if !strings.Contains(stdout.String()+stderr.String(), tc.out) {
				t.Fatalf("missing %q in output: %s%s", tc.out, stdout.String(), stderr.String())
			}
			if code != 0 && stdout.Len() != 0 {
				t.Fatalf("error produced success output: %s", stdout.String())
			}
		})
	}
}

func TestConfigOutputIsJSONAndDoesNotExposeUnknownEnvironment(t *testing.T) {
	t.Parallel()
	var stdout, stderr bytes.Buffer
	code := run([]string{"--check-config"}, &stdout, &stderr, func(key string) (string, bool) {
		if key == "PROVIDER_API_KEY" {
			return "test-secret", true
		}
		return "", false
	})
	var got map[string]any
	if code != 0 || json.Unmarshal(stdout.Bytes(), &got) != nil {
		t.Fatalf("expected JSON, got %s; stderr: %s", stdout.String(), stderr.String())
	}
	if len(got) != 10 || strings.Contains(stdout.String(), "test-secret") {
		t.Fatalf("unexpected config fields: %v", got)
	}
}
