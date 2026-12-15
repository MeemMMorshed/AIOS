package config

import (
	"strings"
	"testing"
	"time"
)

func lookup(values map[string]string) func(string) (string, bool) {
	return func(key string) (string, bool) {
		value, ok := values[key]
		return value, ok
	}
}

func TestLoadDefaults(t *testing.T) {
	t.Parallel()
	got, err := Load(lookup(nil))
	if err != nil {
		t.Fatal(err)
	}
	if got != Defaults() {
		t.Fatalf("got %+v, want defaults %+v", got, Defaults())
	}
}

func TestLoadOverrides(t *testing.T) {
	t.Parallel()
	got, err := Load(lookup(map[string]string{
		"AIOS_WORKERS": "2", "AIOS_QUEUE_CAPACITY": "1",
		"AIOS_STEP_TIMEOUT": "250ms", "AIOS_SHUTDOWN_TIMEOUT": "1m",
		"AIOS_TOKEN_BUDGET": "0", "AIOS_LOG_LEVEL": "warn",
	}))
	if err != nil {
		t.Fatal(err)
	}
	want := Config{2, 1, 250 * time.Millisecond, time.Minute, 0, "warn"}
	if got != want {
		t.Fatalf("got %+v, want %+v", got, want)
	}
}

func TestLoadRejectsInvalidValues(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct{ key, value string }{
		{"AIOS_WORKERS", ""}, {"AIOS_WORKERS", "0"}, {"AIOS_WORKERS", "-1"},
		{"AIOS_WORKERS", "1.5"}, {"AIOS_WORKERS", "999999999999999999999"},
		{"AIOS_QUEUE_CAPACITY", "0"}, {"AIOS_QUEUE_CAPACITY", "no"},
		{"AIOS_STEP_TIMEOUT", "10"}, {"AIOS_STEP_TIMEOUT", "0s"},
		{"AIOS_STEP_TIMEOUT", "-1s"}, {"AIOS_STEP_TIMEOUT", "999999999999999h"},
		{"AIOS_SHUTDOWN_TIMEOUT", ""}, {"AIOS_SHUTDOWN_TIMEOUT", "0s"},
		{"AIOS_TOKEN_BUDGET", "-1"}, {"AIOS_TOKEN_BUDGET", "NaN"},
		{"AIOS_TOKEN_BUDGET", "9223372036854775808"},
		{"AIOS_LOG_LEVEL", ""}, {"AIOS_LOG_LEVEL", "INFO"},
	} {
		t.Run(tc.key+"="+tc.value, func(t *testing.T) {
			t.Parallel()
			got, err := Load(lookup(map[string]string{tc.key: tc.value}))
			if err == nil || !strings.Contains(err.Error(), tc.key) {
				t.Fatalf("expected error naming %s, got %v", tc.key, err)
			}
			if got != (Config{}) {
				t.Fatalf("invalid load returned usable config: %+v", got)
			}
		})
	}
}

func TestValidateReportsMultipleProblems(t *testing.T) {
	t.Parallel()
	err := (Config{}).Validate()
	if err == nil {
		t.Fatal("zero config must be invalid")
	}
	for _, key := range []string{"AIOS_WORKERS", "AIOS_QUEUE_CAPACITY", "AIOS_STEP_TIMEOUT", "AIOS_SHUTDOWN_TIMEOUT", "AIOS_LOG_LEVEL"} {
		if !strings.Contains(err.Error(), key) {
			t.Errorf("missing %s in %v", key, err)
		}
	}
}
