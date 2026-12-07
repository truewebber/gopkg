package starter

import (
	"errors"
	"testing"

	"google.golang.org/grpc"
)

func TestWrapHTTPNilServer(t *testing.T) {
	t.Parallel()

	server := WrapHTTP(nil)

	requireErrorIs(t, server.Serve(), errServerIsNil)
	requireErrorIs(t, server.Shutdown(), errServerIsNil)
}

func TestWrapGRPCNilServer(t *testing.T) {
	t.Parallel()

	requireErrorIs(t, WrapGRPC(nil, nil).Serve(), errServerIsNil)
}

func TestWrapGRPCNilListener(t *testing.T) {
	t.Parallel()

	requireErrorIs(t, WrapGRPC(grpc.NewServer(), nil).Serve(), errListenerIsNil)
}

func requireErrorIs(t *testing.T, err, target error) {
	t.Helper()

	if errors.Is(err, target) {
		return
	}

	t.Fatalf("error = %v, want %v", err, target)
}
