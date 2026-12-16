// Command aiosinfer performs an explicitly requested, bounded text inference call.
package main

import (
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"github.com/MeemMMorshed/AIOS/internal/inference"
	"os"
	"time"
)

func main() {
	endpoint := flag.String("endpoint", "", "complete chat endpoint URL")
	model := flag.String("model", "", "provider model")
	prompt := flag.String("prompt", "", "text prompt")
	local := flag.Bool("ollama", false, "use Ollama chat protocol and zero API cost")
	tokens := flag.Int64("token-bound", 0, "trusted total token upper bound including prompt")
	output := flag.Int64("max-output", 128, "output token cap")
	cost := flag.Int64("cost-bound", 0, "trusted integer cost upper bound; required for remote calls")
	flag.Parse()
	if !*local && *cost <= 0 {
		fmt.Fprintln(os.Stderr, "remote calls require a positive cost bound")
		os.Exit(2)
	}
	p, e := inference.NewHTTP(*endpoint, os.Getenv("AIOS_PROVIDER_API_KEY"), *local)
	if e != nil {
		fmt.Fprintln(os.Stderr, e)
		os.Exit(2)
	}
	m, e := inference.New(inference.Config{Tokens: *tokens, Cost: *cost, Concurrency: 1, Attempts: 1, Timeout: 30 * time.Second}, p)
	if e != nil {
		fmt.Fprintln(os.Stderr, e)
		os.Exit(2)
	}
	out, e := m.Complete(context.Background(), inference.Request{Model: *model, Prompt: *prompt, MaxTokens: *output}, *tokens, *cost)
	if e != nil {
		fmt.Fprintln(os.Stderr, e)
		os.Exit(1)
	}
	if e = json.NewEncoder(os.Stdout).Encode(out); e != nil {
		os.Exit(1)
	}
}
