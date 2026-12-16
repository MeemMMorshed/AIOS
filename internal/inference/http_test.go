package inference

import (
	"context"
	"io"
	"net/http"
	"strings"
	"testing"
)

type roundTrip func(*http.Request) (*http.Response, error)

func (f roundTrip) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }
func TestHTTPContracts(t *testing.T) {
	for _, local := range []bool{false, true} {
		p, e := NewHTTP("https://example.invalid/chat", "secret", local)
		if e != nil {
			t.Fatal(e)
		}
		p.client.Transport = roundTrip(func(r *http.Request) (*http.Response, error) {
			b, _ := io.ReadAll(r.Body)
			if r.Method != "POST" || r.Header.Get("Authorization") != "Bearer secret" || !strings.Contains(string(b), `"stream":false`) {
				t.Fatal("invalid request")
			}
			payload := `{"choices":[{"message":{"content":"hello"}}]}`
			if local {
				payload = `{"message":{"content":"hello"},"done":true,"prompt_eval_count":3,"eval_count":2}`
				if !strings.Contains(string(b), `"num_predict":5`) {
					t.Fatal("missing output cap")
				}
			}
			return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(payload))}, nil
		})
		out, e := p.Complete(context.Background(), Request{Model: "test", Prompt: "hi", MaxTokens: 5})
		if e != nil || out.Text != "hello" || out.UsageKnown != local {
			t.Fatal(out, e)
		}
		if local && out.Tokens != 5 {
			t.Fatal(out)
		}
	}
}

func TestHTTPFailuresKeepUsageUnknown(t *testing.T) {
	for _, tc := range []struct {
		status int
		body   string
	}{{429, `{"error":"private"}`}, {500, `server failure`}, {200, `not json`}, {200, `{"choices":[]}`}} {
		p, _ := NewHTTP("https://example.invalid/chat", "", false)
		p.client.Transport = roundTrip(func(*http.Request) (*http.Response, error) {
			return &http.Response{StatusCode: tc.status, Body: io.NopCloser(strings.NewReader(tc.body))}, nil
		})
		out, e := p.Complete(context.Background(), Request{Model: "test", MaxTokens: 1})
		if e == nil || out.UsageKnown || strings.Contains(e.Error(), "private") {
			t.Fatal(out, e)
		}
	}
}
