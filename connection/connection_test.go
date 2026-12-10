package connection_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/truewebber/gopkg/connection"
)

const startTimeout = 2 * time.Second

var (
	errEstablish = errors.New("establish failed")
	errTerminate = errors.New("terminate failed")
	errOther     = errors.New("other terminate failed")
)

type ctxKey struct{}

func TestEstablish_NoConnections(t *testing.T) {
	t.Parallel()

	requireNoError(t, connection.Establish(context.Background()))
}

func TestTerminate_NoConnections(t *testing.T) {
	t.Parallel()

	requireNoError(t, connection.Terminate(context.Background()))
}

func TestEstablish_NilConnectionDoesNotStartOthers(t *testing.T) {
	t.Parallel()

	called := make(chan struct{})
	peer := &fakeConn{
		establish: func(context.Context) error {
			close(called)

			return nil
		},
		terminate: func(context.Context) error { return nil },
	}

	err := connection.Establish(context.Background(), nil, peer)
	if err == nil {
		t.Fatal("expected nil connection error")
	}

	select {
	case <-called:
		t.Fatal("peer was established")
	default:
	}
}

func TestTerminate_NilConnectionDoesNotCloseOthers(t *testing.T) {
	t.Parallel()

	called := make(chan struct{})
	peer := &fakeConn{
		establish: func(context.Context) error { return nil },
		terminate: func(context.Context) error {
			close(called)

			return nil
		},
	}

	err := connection.Terminate(context.Background(), peer, nil)
	if err == nil {
		t.Fatal("expected nil connection error")
	}

	select {
	case <-called:
		t.Fatal("peer was terminated")
	default:
	}
}

func TestEstablish_SuccessDoesNotTerminate(t *testing.T) {
	t.Parallel()

	conn := &fakeConn{
		establish: func(context.Context) error { return nil },
		terminate: func(context.Context) error {
			t.Error("terminate called")

			return nil
		},
	}

	requireNoError(t, connection.Establish(context.Background(), conn, conn))
}

func TestEstablish_FailureTerminatesOpenedAndCancelsPeers(t *testing.T) {
	t.Parallel()

	peerEntered := make(chan struct{})

	peer := &fakeConn{
		establish: func(ctx context.Context) error {
			close(peerEntered)

			<-ctx.Done()

			return ctx.Err()
		},
		terminate: func(context.Context) error {
			t.Error("peer terminate called")

			return nil
		},
	}

	var openedTerminated bool

	opened := &fakeConn{
		establish: func(context.Context) error { return nil },
		terminate: func(ctx context.Context) error {
			openedTerminated = true

			if ctx.Err() != nil {
				t.Error("terminate context is canceled")
			}

			return errTerminate
		},
	}

	failed := &fakeConn{
		establish: func(context.Context) error {
			<-peerEntered

			return errEstablish
		},
		terminate: func(context.Context) error {
			t.Error("failed connection terminate called")

			return nil
		},
	}

	err := connection.Establish(context.Background(), opened, peer, failed)
	requireErrorIs(t, err, errEstablish)
	requireErrorIs(t, err, errTerminate)

	if !openedTerminated {
		t.Fatal("opened connection was not terminated")
	}
}

func TestEstablish_CancelTerminatesOpened(t *testing.T) {
	t.Parallel()

	release := make(chan struct{})
	openedDone := make(chan struct{})
	peerEntered := make(chan struct{})

	opened := &fakeConn{
		establish: func(ctx context.Context) error {
			select {
			case <-release:
			case <-ctx.Done():
				return ctx.Err()
			}

			close(openedDone)

			return nil
		},
		terminate: func(ctx context.Context) error {
			if ctx.Err() != nil {
				t.Error("terminate context is canceled")
			}

			return nil
		},
	}

	peer := &fakeConn{
		establish: func(ctx context.Context) error {
			close(peerEntered)

			<-ctx.Done()

			return ctx.Err()
		},
		terminate: func(context.Context) error {
			t.Error("peer terminate called")

			return nil
		},
	}

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	errCh := establishAsync(ctx, opened, peer)

	waitSignal(t, peerEntered)
	close(release)
	waitSignal(t, openedDone)

	cancel()

	requireErrorIs(t, waitErr(t, errCh), context.Canceled)
}

func TestEstablish_CanceledContext(t *testing.T) {
	t.Parallel()

	ctx, cancel := context.WithCancel(context.Background())
	cancel()

	conn := &fakeConn{
		establish: func(ctx context.Context) error { return ctx.Err() },
		terminate: func(context.Context) error {
			t.Error("terminate called")

			return nil
		},
	}

	requireErrorIs(t, connection.Establish(ctx, conn), context.Canceled)
}

func TestTerminate_ContinuesAfterError(t *testing.T) {
	t.Parallel()

	started := make(chan struct{})
	finish := make(chan struct{})

	blocking := &fakeConn{
		establish: func(context.Context) error { return nil },
		terminate: func(context.Context) error {
			close(started)

			<-finish

			return nil
		},
	}

	failing := &fakeConn{
		establish: func(context.Context) error { return nil },
		terminate: func(context.Context) error { return errTerminate },
	}

	errCh := terminateAsync(context.Background(), blocking, failing)

	waitSignal(t, started)
	close(finish)

	requireErrorIs(t, waitErr(t, errCh), errTerminate)
}

func TestTerminate_ReturnsOneError(t *testing.T) {
	t.Parallel()

	first := &fakeConn{
		establish: func(context.Context) error { return nil },
		terminate: func(context.Context) error { return errTerminate },
	}
	second := &fakeConn{
		establish: func(context.Context) error { return nil },
		terminate: func(context.Context) error { return errOther },
	}

	err := connection.Terminate(context.Background(), first, second)
	if !errors.Is(err, errTerminate) && !errors.Is(err, errOther) {
		t.Fatalf("error = %v, want %v or %v", err, errTerminate, errOther)
	}
}

func TestTerminate_PassesContext(t *testing.T) {
	t.Parallel()

	ctx := context.WithValue(context.Background(), ctxKey{}, "shutdown")

	conn := &fakeConn{
		establish: func(context.Context) error { return nil },
		terminate: func(ctx context.Context) error {
			if ctx.Value(ctxKey{}) != "shutdown" {
				t.Error("terminate context value missing")
			}

			return nil
		},
	}

	requireNoError(t, connection.Terminate(ctx, conn))
}

type fakeConn struct {
	establish func(context.Context) error
	terminate func(context.Context) error
}

func (f *fakeConn) Establish(ctx context.Context) error {
	return f.establish(ctx)
}

func (f *fakeConn) Terminate(ctx context.Context) error {
	return f.terminate(ctx)
}

func establishAsync(ctx context.Context, connections ...connection.Connection) <-chan error {
	errCh := make(chan error, 1)

	go func() {
		errCh <- connection.Establish(ctx, connections...)
	}()

	return errCh
}

func terminateAsync(ctx context.Context, connections ...connection.Connection) <-chan error {
	errCh := make(chan error, 1)

	go func() {
		errCh <- connection.Terminate(ctx, connections...)
	}()

	return errCh
}

func waitErr(t *testing.T, errCh <-chan error) error {
	t.Helper()

	timer := time.NewTimer(startTimeout)
	defer timer.Stop()

	var err error

	select {
	case err = <-errCh:
	case <-timer.C:
		t.Fatal("timed out waiting for connections")
	}

	return err
}

func waitSignal(t *testing.T, ch <-chan struct{}) {
	t.Helper()

	timer := time.NewTimer(startTimeout)
	defer timer.Stop()

	select {
	case <-ch:
	case <-timer.C:
		t.Fatal("timed out waiting for signal")
	}
}

func requireNoError(t *testing.T, err error) {
	t.Helper()

	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
}

func requireErrorIs(t *testing.T, err, target error) {
	t.Helper()

	if errors.Is(err, target) {
		return
	}

	t.Fatalf("error = %v, want %v", err, target)
}
