// Package telemetry records bounded, payload-free observations. It never controls execution.
package telemetry

import (
	"context"
	"log/slog"
	"net/http"
	"sync"
	"time"

	"github.com/prometheus/client_golang/prometheus"
	"github.com/prometheus/client_golang/prometheus/collectors"
	"github.com/prometheus/client_golang/prometheus/promhttp"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/codes"
	sdktrace "go.opentelemetry.io/otel/sdk/trace"
	"go.opentelemetry.io/otel/trace"
)

type key struct{}
type identity struct {
	Hub       *Hub
	Run, Root string
}
type Span struct {
	Sequence  uint64    `json:"sequence"`
	TraceID   string    `json:"trace_id"`
	SpanID    string    `json:"span_id"`
	ParentID  string    `json:"parent_id"`
	RunID     string    `json:"run_id"`
	RootID    string    `json:"root_id"`
	Operation string    `json:"operation"`
	Outcome   string    `json:"outcome"`
	Started   time.Time `json:"started"`
	Duration  float64   `json:"duration_seconds"`
}
type Totals struct {
	Operations   map[string]uint64 `json:"operations"`
	Tokens       uint64            `json:"tokens"`
	Cost         uint64            `json:"cost_units"`
	UnknownUsage uint64            `json:"unknown_usage"`
	Evicted      uint64            `json:"evicted_spans"`
}
type Hub struct {
	mu                    sync.Mutex
	registry              *prometheus.Registry
	provider              *sdktrace.TracerProvider
	tracer                trace.Tracer
	duration              *prometheus.HistogramVec
	events                *prometheus.CounterVec
	queue                 prometheus.Histogram
	tokens, cost, unknown prometheus.Counter
	spans                 []Span
	sequence              uint64
	totals                Totals
	logger                *slog.Logger
}

// New installs a synchronous bounded local span recorder and an optional bounded,
// nonblocking batch exporter. A slow exporter cannot advance or block agent steps.
func New(logger *slog.Logger, exporter sdktrace.SpanExporter) *Hub {
	h := &Hub{registry: prometheus.NewRegistry(), logger: logger, totals: Totals{Operations: map[string]uint64{}}}
	h.duration = prometheus.NewHistogramVec(prometheus.HistogramOpts{Name: "aios_operation_duration_seconds", Help: "Elapsed operation time including admission waits.", Buckets: prometheus.DefBuckets}, []string{"operation", "outcome"})
	h.events = prometheus.NewCounterVec(prometheus.CounterOpts{Name: "aios_events_total", Help: "Classified runtime observations."}, []string{"event"})
	h.queue = prometheus.NewHistogram(prometheus.HistogramOpts{Name: "aios_scheduler_wait_seconds", Help: "Ready queue time before step dispatch.", Buckets: prometheus.DefBuckets})
	h.tokens = prometheus.NewCounter(prometheus.CounterOpts{Name: "aios_inference_tokens_total", Help: "Provider-reported known token usage; may be synthetic."})
	h.cost = prometheus.NewCounter(prometheus.CounterOpts{Name: "aios_inference_cost_units_total", Help: "Known cost in host-configured integer units, not implicitly dollars."})
	h.unknown = prometheus.NewCounter(prometheus.CounterOpts{Name: "aios_inference_unknown_usage_total", Help: "Attempts with unverified usage; not zero usage."})
	h.registry.MustRegister(h.duration, h.events, h.queue, h.tokens, h.cost, h.unknown, collectors.NewGoCollector(), collectors.NewProcessCollector(collectors.ProcessCollectorOpts{}))
	opts := []sdktrace.TracerProviderOption{sdktrace.WithSpanProcessor(h), sdktrace.WithSampler(sdktrace.AlwaysSample())}
	if exporter != nil {
		opts = append(opts, sdktrace.WithBatcher(exporter, sdktrace.WithMaxQueueSize(512), sdktrace.WithMaxExportBatchSize(64), sdktrace.WithBatchTimeout(time.Second), sdktrace.WithExportTimeout(3*time.Second)))
	}
	h.provider = sdktrace.NewTracerProvider(opts...)
	h.tracer = h.provider.Tracer("aios/runtime")
	return h
}
func (h *Hub) Handler() http.Handler {
	return promhttp.HandlerFor(h.registry, promhttp.HandlerOpts{MaxRequestsInFlight: 4, Timeout: 3 * time.Second})
}
func (h *Hub) Close(ctx context.Context) error { return h.provider.Shutdown(ctx) }
func (h *Hub) Gauge(name, help string, read func() float64) {
	h.registry.MustRegister(prometheus.NewGaugeFunc(prometheus.GaugeOpts{Name: name, Help: help}, read))
}
func (h *Hub) Context(ctx context.Context, run, root string) context.Context {
	if h == nil {
		return ctx
	}
	if root == "" {
		root = run
	}
	return context.WithValue(ctx, key{}, identity{h, run, root})
}
func From(ctx context.Context) *Hub { v, _ := ctx.Value(key{}).(identity); return v.Hub }
func operation(name string) string {
	switch name {
	case "step", "inference", "provider", "tool", "durable_step", "checkpoint", "http":
		return name
	default:
		return "other"
	}
}
func outcome(name string) string {
	switch name {
	case "ok", "failed", "cancelled", "denied", "approval_required", "quota", "unknown":
		return name
	default:
		return "failed"
	}
}

// Begin passes trace context into nested operations; only fixed attributes are emitted.
func Begin(ctx context.Context, name string) (context.Context, func(string)) {
	v, _ := ctx.Value(key{}).(identity)
	if v.Hub == nil {
		return ctx, func(string) {}
	}
	name = operation(name)
	started := time.Now()
	ctx, span := v.Hub.tracer.Start(ctx, name, trace.WithAttributes(attribute.String("run_id", v.Run), attribute.String("root_id", v.Root)))
	var once sync.Once
	return ctx, func(result string) {
		once.Do(func() {
			result = outcome(result)
			span.SetAttributes(attribute.String("outcome", result))
			if result == "failed" || result == "unknown" {
				span.SetStatus(codes.Error, result)
			}
			span.End()
			v.Hub.duration.WithLabelValues(name, result).Observe(time.Since(started).Seconds())
			v.Hub.Event(name + "_" + result)
		})
	}
}
func (h *Hub) Event(name string) {
	if h == nil {
		return
	}
	switch name {
	case "registered", "recovery_claim", "outcome_unknown", "checkpoint_committed", "message_send_action", "message_ack_action", "delegation_action", "permission_denied", "step_ok", "step_failed", "step_cancelled", "inference_ok", "inference_failed", "provider_ok", "provider_failed", "tool_ok", "tool_failed", "tool_denied", "tool_approval_required", "tool_quota", "durable_step_ok", "durable_step_failed", "durable_step_unknown", "checkpoint_ok", "checkpoint_failed", "http_ok", "http_failed":
	default:
		name = "other"
	}
	h.events.WithLabelValues(name).Inc()
	h.mu.Lock()
	h.totals.Operations[name]++
	h.mu.Unlock()
}
func (h *Hub) Queue(d time.Duration) {
	if h != nil {
		h.queue.Observe(d.Seconds())
	}
}
func (h *Hub) Usage(tokens, cost int64, known bool) {
	if h == nil {
		return
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	if !known || tokens < 0 || cost < 0 {
		h.unknown.Inc()
		h.totals.UnknownUsage++
		return
	}
	h.tokens.Add(float64(tokens))
	h.cost.Add(float64(cost))
	h.totals.Tokens += uint64(tokens)
	h.totals.Cost += uint64(cost)
}
func (h *Hub) Totals() Totals {
	h.mu.Lock()
	defer h.mu.Unlock()
	out := h.totals
	out.Operations = map[string]uint64{}
	for k, v := range h.totals.Operations {
		out.Operations[k] = v
	}
	return out
}
func (h *Hub) Spans(run string) []Span {
	h.mu.Lock()
	defer h.mu.Unlock()
	out := []Span{}
	for _, s := range h.spans {
		if run == "" || s.RunID == run {
			out = append(out, s)
		}
	}
	return out
}
func (h *Hub) OnStart(context.Context, sdktrace.ReadWriteSpan) {}
func (h *Hub) OnEnd(s sdktrace.ReadOnlySpan) {
	row := Span{TraceID: s.SpanContext().TraceID().String(), SpanID: s.SpanContext().SpanID().String(), ParentID: s.Parent().SpanID().String(), Operation: operation(s.Name()), Started: s.StartTime(), Duration: s.EndTime().Sub(s.StartTime()).Seconds()}
	for _, a := range s.Attributes() {
		switch string(a.Key) {
		case "run_id":
			row.RunID = a.Value.AsString()
		case "root_id":
			row.RootID = a.Value.AsString()
		case "outcome":
			row.Outcome = outcome(a.Value.AsString())
		}
	}
	h.mu.Lock()
	h.sequence++
	row.Sequence = h.sequence
	if len(h.spans) == 512 {
		copy(h.spans, h.spans[1:])
		h.spans = h.spans[:511]
		h.totals.Evicted++
	}
	h.spans = append(h.spans, row)
	h.mu.Unlock()
	if h.logger != nil {
		h.logger.Info("operation completed", "operation", row.Operation, "outcome", row.Outcome, "run_id", row.RunID, "root_id", row.RootID, "trace_id", row.TraceID, "span_id", row.SpanID, "duration_seconds", row.Duration)
	}
}
func (*Hub) Shutdown(context.Context) error   { return nil }
func (*Hub) ForceFlush(context.Context) error { return nil }
