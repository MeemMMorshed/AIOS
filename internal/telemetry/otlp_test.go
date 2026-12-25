package telemetry

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"

	collector "go.opentelemetry.io/proto/otlp/collector/trace/v1"
	"google.golang.org/protobuf/proto"
)

func TestOTLPHTTPExport(t *testing.T) {
	if os.Getenv("AIOS_TEST_TELEMETRY_HTTP") != "1" {
		t.Skip("AIOS_TEST_TELEMETRY_HTTP=1 required")
	}
	received := make(chan []byte, 1)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1/traces" {
			t.Error("wrong export path", r.URL.Path)
		}
		raw, err := io.ReadAll(io.LimitReader(r.Body, 1<<20))
		if err != nil {
			t.Error(err)
		}
		received <- raw
		w.Header().Set("Content-Type", "application/x-protobuf")
		w.WriteHeader(200)
	}))
	defer server.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	exporter, err := OTLP(ctx, server.URL+"/v1/traces")
	if err != nil {
		t.Fatal(err)
	}
	h := New(nil, exporter)
	_, end := Begin(h.Context(ctx, "run-export", "root-export"), "step")
	end("ok")
	if err = h.Close(ctx); err != nil {
		t.Fatal(err)
	}
	select {
	case raw := <-received:
		var request collector.ExportTraceServiceRequest
		if err = proto.Unmarshal(raw, &request); err != nil {
			t.Fatal(err)
		}
		if len(request.ResourceSpans) != 1 || !strings.Contains(string(raw), "run-export") {
			t.Fatal("missing exported span")
		}
	case <-ctx.Done():
		t.Fatal("export never arrived")
	}
}
