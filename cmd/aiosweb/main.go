package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"syscall"
	"time"

	"github.com/MeemMMorshed/AIOS/internal/config"
	"github.com/MeemMMorshed/AIOS/internal/management"
	"github.com/MeemMMorshed/AIOS/internal/rpc"
	"github.com/MeemMMorshed/AIOS/internal/runtime"
	"github.com/MeemMMorshed/AIOS/internal/telemetry"
	sdktrace "go.opentelemetry.io/otel/sdk/trace"
)

func main() {
	if err := run(); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}
func listener(address string) (net.Listener, error) {
	host, _, err := net.SplitHostPort(address)
	ip := net.ParseIP(host)
	if err != nil || ip == nil || !ip.IsLoopback() {
		return nil, errors.New("listeners require a literal loopback IP")
	}
	return net.Listen("tcp", address)
}
func run() error {
	assets := flag.String("assets", "dashboard/dist", "built dashboard assets")
	rpcAddress := flag.String("rpc-address", "", "optional loopback gRPC listener sharing this runtime and operator token")
	flag.Parse()
	if flag.NArg() != 0 {
		return errors.New("unexpected arguments")
	}
	if _, err := os.Stat(filepath.Join(*assets, "index.html")); err != nil {
		return errors.New("build the dashboard first with make dashboard-build")
	}
	token, err := config.Secret("AIOS_WEB_TOKEN")
	if err != nil {
		return err
	}
	if len(token) < 32 {
		return errors.New("AIOS_WEB_TOKEN must contain at least 32 bytes")
	}
	metricsToken, err := config.Secret("AIOS_METRICS_TOKEN")
	if err != nil {
		return err
	}
	if metricsToken == "" {
		metricsToken = token
	}
	if len(metricsToken) < 32 {
		return errors.New("AIOS_METRICS_TOKEN must contain at least 32 bytes")
	}
	cfg, err := config.Load(os.LookupEnv)
	if err != nil {
		return err
	}
	if cfg.MaxRuns > 1024 {
		return errors.New("operator console supports at most 1024 retained runs")
	}
	address := os.Getenv("AIOS_WEB_ADDRESS")
	if address == "" {
		address = "127.0.0.1:7400"
	}
	l, host, err := webListener(address, os.Getenv("AIOS_WEB_PUBLIC_HOST"))
	if err != nil {
		return err
	}
	defer l.Close()
	var exporter sdktrace.SpanExporter
	if endpoint := os.Getenv("AIOS_OTLP_ENDPOINT"); endpoint != "" {
		exporter, err = telemetry.OTLP(context.Background(), endpoint)
		if err != nil {
			return err
		}
	}
	hub := telemetry.New(slog.New(slog.NewJSONHandler(os.Stderr, nil)), exporter)
	defer func() {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		_ = hub.Close(ctx)
	}()
	programs, err := management.NewPrograms()
	if err != nil {
		return err
	}
	rt, err := runtime.NewObserved(cfg, programs, hub)
	if err != nil {
		return err
	}
	defer func() {
		ctx, cancel := context.WithTimeout(context.Background(), cfg.ShutdownTimeout)
		defer cancel()
		_ = rt.Shutdown(ctx)
	}()
	handler, err := management.New(rt, hub, programs, management.Config{Host: host, MetricsHost: os.Getenv("AIOS_METRICS_HOST"), Token: token, MetricsToken: metricsToken, StaticDir: *assets})
	if err != nil {
		return err
	}
	server := &http.Server{Handler: handler, ReadHeaderTimeout: 2 * time.Second, ReadTimeout: 10 * time.Second, WriteTimeout: 10 * time.Second, IdleTimeout: 30 * time.Second, MaxHeaderBytes: 8 << 10}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	done := make(chan error, 2)
	if *rpcAddress != "" {
		rl, err := listener(*rpcAddress)
		if err != nil {
			return err
		}
		defer rl.Close()
		gs, err := rpc.New(rt, token)
		if err != nil {
			return err
		}
		defer gs.Stop()
		go func() { done <- gs.Serve(rl) }()
	}
	go func() { done <- server.Serve(l) }()
	fmt.Println("http://" + host)
	select {
	case err = <-done:
		if !errors.Is(err, http.ErrServerClosed) {
			return err
		}
	case <-ctx.Done():
	}
	shutdown, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	return server.Shutdown(shutdown)
}
