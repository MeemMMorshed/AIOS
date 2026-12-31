package main

import (
	"context"
	"fmt"
	"github.com/MeemMMorshed/AIOS/internal/config"
	"github.com/MeemMMorshed/AIOS/internal/rpc"
	"github.com/MeemMMorshed/AIOS/internal/runtime"
	"net"
	"os"
	"os/signal"
	"path/filepath"
	"syscall"
	"time"
)

func main() {
	if e := run(); e != nil {
		fmt.Fprintln(os.Stderr, e)
		os.Exit(1)
	}
}
func run() error {
	cfg, e := config.Load(os.LookupEnv)
	if e != nil {
		return e
	}
	var stepper runtime.Stepper = rpc.DemoStepper{}
	program, interpreter := os.Getenv("AIOS_PYTHON_PROGRAM"), os.Getenv("AIOS_PYTHON_INTERPRETER")
	inferenceConfig := os.Getenv("AIOS_PYTHON_INFERENCE_CONFIG")
	toolNames := os.Getenv("AIOS_PYTHON_TOOLS")
	if toolNames != "" && (toolNames != "calculator" || program == "") {
		return fmt.Errorf("Python tools require a program and the supported calculator grant")
	}
	if inferenceConfig != "" && program == "" {
		return fmt.Errorf("Python inference requires a configured program")
	}
	if program != "" || interpreter != "" {
		if !filepath.IsAbs(program) || !filepath.IsAbs(interpreter) {
			return fmt.Errorf("absolute AIOS_PYTHON_PROGRAM and AIOS_PYTHON_INTERPRETER required")
		}
		python := rpc.PythonStepper{Interpreter: interpreter, Program: program}
		if toolNames != "" {
			python.Tools, e = rpc.NewPythonTools(cfg.Workers)
			if e != nil {
				return e
			}
		}
		if inferenceConfig != "" {
			python.Inference, e = loadPythonInference(inferenceConfig)
			if e != nil {
				return e
			}
		}
		stepper = python
	}
	r, e := runtime.New(cfg, stepper)
	if e != nil {
		return e
	}
	defer func() {
		ctx, cancel := context.WithTimeout(context.Background(), cfg.ShutdownTimeout)
		defer cancel()
		r.Shutdown(ctx)
	}()
	constructor := rpc.New
	if program != "" {
		constructor = rpc.NewPython
	}
	s, e := constructor(r, os.Getenv("AIOS_RPC_TOKEN"))
	if e != nil {
		return e
	}
	address := os.Getenv("AIOS_RPC_ADDRESS")
	if address == "" {
		address = "127.0.0.1:50051"
	}
	host, _, e := net.SplitHostPort(address)
	if e != nil {
		return e
	}
	ip := net.ParseIP(host)
	if ip == nil || !ip.IsLoopback() {
		return fmt.Errorf("RPC listener must use a loopback IP")
	}
	l, e := net.Listen("tcp", address)
	if e != nil {
		return e
	}
	defer l.Close()
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	done := make(chan error, 1)
	go func() { done <- s.Serve(l) }()
	fmt.Println(l.Addr().String())
	select {
	case e := <-done:
		return e
	case <-ctx.Done():
	}
	graceful := make(chan struct{})
	go func() { s.GracefulStop(); close(graceful) }()
	select {
	case <-graceful:
	case <-time.After(time.Second):
		s.Stop()
	}
	return nil
}
