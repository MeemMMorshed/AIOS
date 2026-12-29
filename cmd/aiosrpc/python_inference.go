package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net"
	"net/url"
	"os"

	"github.com/MeemMMorshed/AIOS/internal/config"
	"github.com/MeemMMorshed/AIOS/internal/inference"
	"github.com/MeemMMorshed/AIOS/internal/rpc"
)

func loadPythonInference(path string) (*rpc.PythonInference, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, errors.New("cannot read Python inference configuration")
	}
	defer f.Close()
	var settings struct {
		Provider string                    `json:"provider"`
		Endpoint string                    `json:"endpoint"`
		Policy   rpc.PythonInferencePolicy `json:"policy"`
	}
	data, err := io.ReadAll(io.LimitReader(f, 4097))
	if err != nil || len(data) > 4096 {
		return nil, errors.New("Python inference configuration exceeds bounds")
	}
	// Decode from a bounded buffer so trailing values cannot be silently accepted.
	decoder := json.NewDecoder(bytes.NewReader(data))
	decoder.DisallowUnknownFields()
	if decoder.Decode(&settings) != nil || decoder.Decode(new(any)) != io.EOF {
		return nil, errors.New("invalid Python inference configuration")
	}
	var provider inference.Provider
	switch settings.Provider {
	case "synthetic":
		if settings.Endpoint != "" {
			return nil, errors.New("synthetic provider does not accept an endpoint")
		}
		provider = syntheticPythonProvider{}
	case "ollama", "openai":
		u, err := url.Parse(settings.Endpoint)
		if err != nil || u.Host == "" || u.User != nil || u.Fragment != "" {
			return nil, errors.New("invalid Python provider endpoint")
		}
		ip := net.ParseIP(u.Hostname())
		if u.Scheme != "https" && !(u.Scheme == "http" && ip != nil && ip.IsLoopback()) {
			return nil, errors.New("Python provider requires HTTPS or literal loopback HTTP")
		}
		if settings.Provider == "openai" && settings.Policy.CostBound <= 0 {
			return nil, errors.New("OpenAI-compatible inference requires a positive cost bound")
		}
		key, err := config.Secret("AIOS_PROVIDER_API_KEY")
		if err != nil {
			return nil, err
		}
		provider, err = inference.NewHTTP(settings.Endpoint, key, settings.Provider == "ollama")
		if err != nil {
			return nil, err
		}
	default:
		return nil, errors.New("unsupported Python inference provider")
	}
	return rpc.NewPythonInference(settings.Policy, provider)
}

// The explicit synthetic mode is an offline fixture, not model output.
type syntheticPythonProvider struct{}

func (syntheticPythonProvider) Complete(ctx context.Context, _ inference.Request) (inference.Response, error) {
	if err := ctx.Err(); err != nil {
		return inference.Response{}, err
	}
	return inference.Response{Text: "5", Tokens: 1, UsageKnown: true}, nil
}
