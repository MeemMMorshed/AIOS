package inference

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"go.opentelemetry.io/otel/propagation"
	"io"
	"net/http"
	"net/url"
	"time"
)

// HTTPProvider supports non-streaming text chat. Endpoint is the complete URL.
// Remote cost is unknown: the manager retains the supplied cost reservation.
type HTTPProvider struct {
	endpoint, key string
	ollama        bool
	client        *http.Client
}

func NewHTTP(endpoint, key string, ollama bool) (*HTTPProvider, error) {
	u, e := url.Parse(endpoint)
	if e != nil || u.Host == "" || u.User != nil || (u.Scheme != "https" && u.Scheme != "http") {
		return nil, errors.New("invalid provider endpoint")
	}
	return &HTTPProvider{endpoint: endpoint, key: key, ollama: ollama, client: &http.Client{Timeout: time.Minute, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}}, nil
}
func (p *HTTPProvider) Complete(ctx context.Context, r Request) (Response, error) {
	body := map[string]any{"model": r.Model, "messages": []map[string]string{{"role": "user", "content": r.Prompt}}, "stream": false}
	if p.ollama {
		body["options"] = map[string]int64{"num_predict": r.MaxTokens}
	} else {
		body["max_completion_tokens"] = r.MaxTokens
	}
	data, err := json.Marshal(body)
	if err != nil {
		return Response{}, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, p.endpoint, bytes.NewReader(data))
	if err != nil {
		return Response{}, err
	}
	req.Header.Set("Content-Type", "application/json")
	if p.key != "" {
		req.Header.Set("Authorization", "Bearer "+p.key)
	}
	propagation.TraceContext{}.Inject(ctx, propagation.HeaderCarrier(req.Header))
	res, err := p.client.Do(req)
	if err != nil {
		return Response{}, errors.New("provider transport failed; usage unknown")
	}
	defer res.Body.Close()
	if res.StatusCode < 200 || res.StatusCode >= 300 {
		return Response{}, errors.New("provider HTTP failure; usage unknown")
	}
	raw, err := io.ReadAll(io.LimitReader(res.Body, 4<<20))
	if err != nil {
		return Response{}, err
	}
	var v struct {
		Choices []struct{ Message struct{ Content string } }
		Message struct{ Content string }
		Done    bool
		Prompt  *int64 `json:"prompt_eval_count"`
		Eval    *int64 `json:"eval_count"`
	}
	if err = json.Unmarshal(raw, &v); err != nil {
		return Response{}, errors.New("invalid provider response; usage unknown")
	}
	if p.ollama {
		if !v.Done {
			return Response{}, errors.New("incomplete provider response")
		}
		out := Response{Text: v.Message.Content}
		if v.Prompt != nil && v.Eval != nil && *v.Prompt >= 0 && *v.Eval >= 0 && *v.Prompt <= 1<<60 && *v.Eval <= 1<<60 {
			out.Tokens = *v.Prompt + *v.Eval
			out.UsageKnown = true
		}
		return out, nil
	}
	if len(v.Choices) != 1 {
		return Response{}, errors.New("missing provider choice")
	}
	return Response{Text: v.Choices[0].Message.Content}, nil
}
