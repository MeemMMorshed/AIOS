// Package config defines and validates the local runtime configuration.
package config

import (
	"errors"
	"fmt"
	"strconv"
	"time"
)

// Config is a value snapshot. Consumers must not share mutable configuration.
type Config struct {
	Workers                int
	QueueCapacity          int
	StepTimeout            time.Duration
	ShutdownTimeout        time.Duration
	TokenBudget            int64
	LogLevel               string
	MaxRuns                int
	HistoryLimit           int
	SchedulingPolicy       string
	SimulatedTokenCapacity int64
}

// Defaults returns an independent configuration with conservative local limits.
func Defaults() Config {
	return Config{
		Workers:                4,
		QueueCapacity:          64,
		StepTimeout:            30 * time.Second,
		ShutdownTimeout:        10 * time.Second,
		TokenBudget:            10000,
		LogLevel:               "info",
		MaxRuns:                1024,
		HistoryLimit:           256,
		SimulatedTokenCapacity: 100,
	}
}

// Load overlays known environment variables onto defaults, then validates them.
// lookup is injected so tests do not mutate process-wide environment variables.
// Explicitly empty variables are errors; absent variables retain defaults.
func Load(lookup func(string) (string, bool)) (Config, error) {
	cfg := Defaults()
	for _, field := range []struct {
		name string
		dest *int
	}{
		{"AIOS_WORKERS", &cfg.Workers},
		{"AIOS_QUEUE_CAPACITY", &cfg.QueueCapacity},
		{"AIOS_MAX_RUNS", &cfg.MaxRuns},
		{"AIOS_HISTORY_LIMIT", &cfg.HistoryLimit},
	} {
		if value, present := lookup(field.name); present {
			n, err := strconv.Atoi(value)
			if err != nil {
				return Config{}, fmt.Errorf("%s must be an integer", field.name)
			}
			*field.dest = n
		}
	}
	for _, field := range []struct {
		name string
		dest *time.Duration
	}{
		{"AIOS_STEP_TIMEOUT", &cfg.StepTimeout},
		{"AIOS_SHUTDOWN_TIMEOUT", &cfg.ShutdownTimeout},
	} {
		if value, present := lookup(field.name); present {
			duration, err := time.ParseDuration(value)
			if err != nil {
				return Config{}, fmt.Errorf("%s must be a duration such as 30s", field.name)
			}
			*field.dest = duration
		}
	}
	if value, present := lookup("AIOS_TOKEN_BUDGET"); present {
		n, err := strconv.ParseInt(value, 10, 64)
		if err != nil {
			return Config{}, errors.New("AIOS_TOKEN_BUDGET must be a 64-bit integer")
		}
		cfg.TokenBudget = n
	}
	if value, present := lookup("AIOS_SIMULATED_TOKEN_CAPACITY"); present {
		n, err := strconv.ParseInt(value, 10, 64)
		if err != nil {
			return Config{}, errors.New("AIOS_SIMULATED_TOKEN_CAPACITY must be a 64-bit integer")
		}
		cfg.SimulatedTokenCapacity = n
	}
	if value, present := lookup("AIOS_LOG_LEVEL"); present {
		cfg.LogLevel = value
	}
	if value, present := lookup("AIOS_SCHEDULING_POLICY"); present {
		cfg.SchedulingPolicy = value
	}
	if err := cfg.Validate(); err != nil {
		return Config{}, err
	}
	return cfg, nil
}

// Validate also protects callers that construct Config directly.
func (c Config) Validate() error {
	var problems []error
	if c.SimulatedTokenCapacity < 0 {
		problems = append(problems, errors.New("AIOS_SIMULATED_TOKEN_CAPACITY must be nonnegative"))
	}
	switch c.SchedulingPolicy {
	case "", "fcfs", "rr", "priority", "token":
	default:
		problems = append(problems, errors.New("AIOS_SCHEDULING_POLICY must be fcfs, rr, priority, or token"))
	}
	if c.Workers <= 0 {
		problems = append(problems, errors.New("AIOS_WORKERS must be positive"))
	}
	if c.QueueCapacity <= 0 {
		problems = append(problems, errors.New("AIOS_QUEUE_CAPACITY must be positive"))
	}
	if c.MaxRuns <= 0 {
		problems = append(problems, errors.New("AIOS_MAX_RUNS must be positive"))
	}
	if c.HistoryLimit <= 0 {
		problems = append(problems, errors.New("AIOS_HISTORY_LIMIT must be positive"))
	}
	if c.StepTimeout <= 0 {
		problems = append(problems, errors.New("AIOS_STEP_TIMEOUT must be positive"))
	}
	if c.ShutdownTimeout <= 0 {
		problems = append(problems, errors.New("AIOS_SHUTDOWN_TIMEOUT must be positive"))
	}
	if c.TokenBudget < 0 {
		problems = append(problems, errors.New("AIOS_TOKEN_BUDGET must be nonnegative; zero denies inference"))
	}
	switch c.LogLevel {
	case "debug", "info", "warn", "error":
	default:
		problems = append(problems, errors.New("AIOS_LOG_LEVEL must be debug, info, warn, or error"))
	}
	return errors.Join(problems...)
}
