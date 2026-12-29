// Package rpc adapts the local runtime to an authenticated control API.
package rpc

import (
	"context"
	"crypto/subtle"
	"errors"
	"github.com/MeemMMorshed/AIOS/internal/process"
	"github.com/MeemMMorshed/AIOS/internal/rpc/pb"
	"github.com/MeemMMorshed/AIOS/internal/runtime"
	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/metadata"
	"google.golang.org/grpc/status"
	"time"
)

type Server struct {
	pb.UnimplementedRuntimeServer
	runtime *runtime.Runtime
	python  bool
}

// New uses a single operator credential. It is not a multi-tenant identity system.
func New(r *runtime.Runtime, token string) (*grpc.Server, error) {
	return newServer(r, token, false)
}

// NewPython enables the host-configured Python stepper kind.
func NewPython(r *runtime.Runtime, token string) (*grpc.Server, error) {
	return newServer(r, token, true)
}

func newServer(r *runtime.Runtime, token string, python bool) (*grpc.Server, error) {
	if r == nil || len(token) < 32 {
		return nil, errors.New("operator token must contain at least 32 bytes")
	}
	auth := func(ctx context.Context, req any, info *grpc.UnaryServerInfo, next grpc.UnaryHandler) (any, error) {
		md, _ := metadata.FromIncomingContext(ctx)
		values := md.Get("authorization")
		if len(values) != 1 || subtle.ConstantTimeCompare([]byte(values[0]), []byte("Bearer "+token)) != 1 {
			return nil, status.Error(codes.Unauthenticated, "operator credential required")
		}
		ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
		defer cancel()
		return next(ctx, req)
	}
	s := grpc.NewServer(grpc.UnaryInterceptor(auth), grpc.MaxRecvMsgSize(64<<10), grpc.MaxSendMsgSize(1<<20), grpc.MaxConcurrentStreams(64))
	pb.RegisterRuntimeServer(s, &Server{runtime: r, python: python})
	return s, nil
}
func result(a process.ACB, e error) (*pb.Run, error) {
	if e != nil {
		code := codes.FailedPrecondition
		if errors.Is(e, process.ErrNotFound) {
			code = codes.NotFound
		}
		if errors.Is(e, process.ErrCapacity) {
			code = codes.ResourceExhausted
		}
		if errors.Is(e, runtime.ErrClosed) {
			code = codes.Unavailable
		}
		if errors.Is(e, context.Canceled) {
			code = codes.Canceled
		}
		if errors.Is(e, context.DeadlineExceeded) {
			code = codes.DeadlineExceeded
		}
		if errors.Is(e, runtime.ErrQueueFull) {
			code = codes.ResourceExhausted
		}
		return nil, status.Error(code, e.Error())
	}
	out := &pb.Run{AgentId: a.AgentID, RunId: a.RunID, State: string(a.State), Steps: a.Step}
	if a.Failure != nil {
		out.FailureCode = a.Failure.Code
	}
	return out, nil
}
func (s *Server) Register(ctx context.Context, q *pb.RegisterRequest) (*pb.Run, error) {
	if len(q.Name) > 128 || q.Name == "" || (q.Kind != "mock" && q.Kind != "waiting" && !(s.python && q.Kind == "python")) {
		return nil, status.Error(codes.InvalidArgument, "name and supported kind required")
	}
	return result(s.runtime.Register(process.Spec{Name: q.Name, Type: q.Kind}))
}
func (s *Server) Control(ctx context.Context, q *pb.ControlRequest) (*pb.Run, error) {
	switch q.Action {
	case pb.Action_START:
		return result(s.runtime.Start(q.RunId))
	case pb.Action_PAUSE:
		return result(s.runtime.Pause(q.RunId))
	case pb.Action_RESUME:
		return result(s.runtime.Resume(q.RunId))
	case pb.Action_CANCEL:
		return result(s.runtime.Cancel(q.RunId))
	case pb.Action_WAKE:
		return result(s.runtime.Wake(q.RunId))
	default:
		return nil, status.Error(codes.InvalidArgument, "unknown action")
	}
}
func (s *Server) Status(ctx context.Context, q *pb.RunRequest) (*pb.Run, error) {
	return result(s.runtime.Status(q.RunId))
}
func (s *Server) Wait(ctx context.Context, q *pb.RunRequest) (*pb.Run, error) {
	return result(s.runtime.Wait(ctx, q.RunId))
}
func (s *Server) History(ctx context.Context, q *pb.HistoryRequest) (*pb.HistoryPage, error) {
	if q.Limit < 1 || q.Limit > 100 {
		return nil, status.Error(codes.InvalidArgument, "history limit must be 1..100")
	}
	page, e := s.runtime.History(q.RunId, q.After, int(q.Limit))
	if e != nil {
		return nil, status.Error(codes.NotFound, "run not found")
	}
	out := &pb.HistoryPage{NextAfter: page.NextAfter, Truncated: page.Truncated}
	for _, v := range page.Events {
		out.Events = append(out.Events, &pb.Event{Sequence: v.Sequence, Action: v.Action, FromState: string(v.From), ToState: string(v.To), Step: v.Step})
	}
	return out, nil
}

// DemoStepper runs only server-owned programs; RPC clients cannot upload code.
type DemoStepper struct{}

func (DemoStepper) Step(ctx context.Context, a process.ACB) (process.Result, error) {
	select {
	case <-ctx.Done():
		return process.Result{}, ctx.Err()
	default:
	}
	if a.Type == "waiting" && a.Step == 0 {
		return process.Result{Next: process.Waiting, WaitingReason: "explicit wake"}, nil
	}
	return process.Result{Next: process.Completed}, nil
}
