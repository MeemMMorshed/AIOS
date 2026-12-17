package rpc

import (
	"context"
	"github.com/MeemMMorshed/AIOS/internal/config"
	"github.com/MeemMMorshed/AIOS/internal/rpc/pb"
	"github.com/MeemMMorshed/AIOS/internal/runtime"
	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/credentials/insecure"
	"google.golang.org/grpc/metadata"
	"google.golang.org/grpc/status"
	"google.golang.org/grpc/test/bufconn"
	"net"
	"testing"
	"time"
)

func TestAuthorizationLifecycleAndDeadline(t *testing.T) {
	r, e := runtime.New(config.Defaults(), DemoStepper{})
	if e != nil {
		t.Fatal(e)
	}
	defer r.Shutdown(context.Background())
	token := "01234567890123456789012345678901"
	s, e := New(r, token)
	if e != nil {
		t.Fatal(e)
	}
	defer s.Stop()
	listener := bufconn.Listen(1 << 20)
	defer listener.Close()
	go s.Serve(listener)
	c, e := grpc.NewClient("passthrough:///local", grpc.WithTransportCredentials(insecure.NewCredentials()), grpc.WithContextDialer(func(context.Context, string) (net.Conn, error) { return listener.Dial() }))
	if e != nil {
		t.Fatal(e)
	}
	defer c.Close()
	client := pb.NewRuntimeClient(c)
	ctx, cancel := context.WithTimeout(context.Background(), time.Second*3)
	defer cancel()
	if _, e = client.Register(ctx, &pb.RegisterRequest{Name: "test", Kind: "mock"}); status.Code(e) != codes.Unauthenticated {
		t.Fatal(e)
	}
	ctx = metadata.AppendToOutgoingContext(ctx, "authorization", "Bearer "+token)
	a, e := client.Register(ctx, &pb.RegisterRequest{Name: "test", Kind: "mock"})
	if e != nil {
		t.Fatal(e)
	}
	// Check the handler's status mapping without racing a transport stream reset.
	expired, stop := context.WithDeadline(ctx, time.Now().Add(-time.Second))
	defer stop()
	handler := &Server{runtime: r}
	if _, e = handler.Wait(expired, &pb.RunRequest{RunId: a.RunId}); status.Code(e) != codes.DeadlineExceeded {
		t.Fatal(e)
	}
	for _, action := range []pb.Action{pb.Action_START} {
		if _, e = client.Control(ctx, &pb.ControlRequest{RunId: a.RunId, Action: action}); e != nil {
			t.Fatal(e)
		}
	}
	out, e := client.Wait(ctx, &pb.RunRequest{RunId: a.RunId})
	if e != nil || out.State != "Completed" {
		t.Fatal(out, e)
	}
	if _, e = client.Control(ctx, &pb.ControlRequest{RunId: a.RunId, Action: pb.Action_START}); status.Code(e) != codes.FailedPrecondition {
		t.Fatal(e)
	}
	if _, e = client.History(ctx, &pb.HistoryRequest{RunId: a.RunId, Limit: 101}); status.Code(e) != codes.InvalidArgument {
		t.Fatal(e)
	}
}
