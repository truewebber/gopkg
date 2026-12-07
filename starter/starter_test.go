package starter_test

import (
	"context"
	"errors"
	"net"
	"net/http"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/truewebber/gopkg/starter"
	"google.golang.org/grpc"
)

const (
	startTimeout = 2 * time.Second
	dialTimeout  = 50 * time.Millisecond
	pollInterval = 10 * time.Millisecond
)

var (
	errServe    = errors.New("serve failed")
	errShutdown = errors.New("shutdown failed")
	errOther    = errors.New("other serve failed")
)

func TestStartServers_NoServers(t *testing.T) {
	t.Parallel()

	requireNoError(t, waitErr(t, startAsync(context.Background(), starter.NewStarter())))
}

func TestStartServers_CleanServeStopsOthers(t *testing.T) {
	t.Parallel()

	app := starter.NewStarter()
	app.RegisterServer(&fakeServer{
		serve:    func() error { return nil },
		shutdown: func() error { return nil },
	})
	app.RegisterServer(newGateServer(nil))

	requireNoError(t, waitErr(t, startAsync(context.Background(), app)))
}

func TestStartServers_ServeErrorStopsOthers(t *testing.T) {
	t.Parallel()

	var shutdowns atomic.Int32

	app := starter.NewStarter()
	app.RegisterServer(newGateServer(nil))
	app.RegisterServer(&fakeServer{
		serve: func() error { return errServe },
		shutdown: func() error {
			shutdowns.Add(1)

			return nil
		},
	})

	requireErrorIs(t, waitErr(t, startAsync(context.Background(), app)), errServe)

	if got := shutdowns.Load(); got != 1 {
		t.Fatalf("shutdown calls = %d, want 1", got)
	}
}

func TestStartServers_ServeErrorPrecedesShutdownError(t *testing.T) {
	t.Parallel()

	app := starter.NewStarter()
	app.RegisterServer(&fakeServer{
		serve:    func() error { return errServe },
		shutdown: func() error { return errShutdown },
	})

	err := waitErr(t, startAsync(context.Background(), app))
	requireErrorIs(t, err, errServe)

	if errors.Is(err, errShutdown) {
		t.Fatalf("error = %v, shutdown error must not replace the serve error", err)
	}
}

func TestStartServers_ContextCancelShutsDownAll(t *testing.T) {
	t.Parallel()

	const serverCount = 2

	started := make(chan struct{}, serverCount)

	app := starter.NewStarter()

	for range serverCount {
		app.RegisterServer(newGateServer(func() {
			started <- struct{}{}
		}))
	}

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	errCh := startAsync(ctx, app)

	for range serverCount {
		waitSignal(t, started)
	}

	cancel()

	requireNoError(t, waitErr(t, errCh))
}

func TestStartServers_ShutdownError(t *testing.T) {
	t.Parallel()

	release := make(chan struct{})

	app := starter.NewStarter()
	app.RegisterServer(&fakeServer{
		serve: func() error {
			<-release

			return nil
		},
		shutdown: func() error {
			close(release)

			return errShutdown
		},
	})

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	errCh := startAsync(ctx, app)

	cancel()

	requireErrorIs(t, waitErr(t, errCh), errShutdown)
}

func TestStartServers_CanceledContext(t *testing.T) {
	t.Parallel()

	ctx, cancel := context.WithCancel(context.Background())
	cancel()

	app := starter.NewStarter()
	app.RegisterServer(newGateServer(nil))

	requireNoError(t, waitErr(t, startAsync(ctx, app)))
}

func TestStartServers_ReturnsOneServeError(t *testing.T) {
	t.Parallel()

	var shutdowns atomic.Int32

	shutdown := func() error {
		shutdowns.Add(1)

		return nil
	}

	app := starter.NewStarter()
	app.RegisterServer(&fakeServer{
		serve:    func() error { return errServe },
		shutdown: shutdown,
	})
	app.RegisterServer(&fakeServer{
		serve:    func() error { return errOther },
		shutdown: shutdown,
	})

	err := waitErr(t, startAsync(context.Background(), app))
	if !errors.Is(err, errServe) && !errors.Is(err, errOther) {
		t.Fatalf("error = %v, want %v or %v", err, errServe, errOther)
	}

	if got := shutdowns.Load(); got != 2 {
		t.Fatalf("shutdown calls = %d, want 2", got)
	}
}

func TestStartServers_HTTPStopsOnContextCancel(t *testing.T) {
	t.Parallel()

	addr := reserveAddr(t)

	app := starter.NewStarter()
	app.RegisterServer(starter.WrapHTTP(newTestHTTPServer(addr)))

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	errCh := startAsync(ctx, app)

	waitUntil(t, "http server accepts requests", func() bool {
		return httpOK(t, addr)
	})

	cancel()

	requireNoError(t, waitErr(t, errCh))

	waitUntil(t, "http server stops accepting", func() bool {
		return !dialOK(t, addr)
	})
}

func TestStartServers_HTTPListenErrorStopsOthers(t *testing.T) {
	t.Parallel()

	app := starter.NewStarter()
	app.RegisterServer(newGateServer(nil))
	app.RegisterServer(starter.WrapHTTP(&http.Server{
		Addr:              "127.0.0.1:99999",
		ReadHeaderTimeout: time.Second,
	}))

	err := waitErr(t, startAsync(context.Background(), app))
	if err == nil || !strings.Contains(err.Error(), "http wrapper listen and serve") {
		t.Fatalf("error = %v, want http listen failure", err)
	}
}

func TestStartServers_GRPCStopsOnContextCancel(t *testing.T) {
	t.Parallel()

	listener := listenLocal(t)
	addr := listener.Addr().String()

	app := starter.NewStarter()
	app.RegisterServer(starter.WrapGRPC(grpc.NewServer(), listener))

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	errCh := startAsync(ctx, app)

	waitUntil(t, "grpc server accepts connections", func() bool {
		return dialOK(t, addr)
	})

	cancel()

	requireNoError(t, waitErr(t, errCh))

	waitUntil(t, "grpc server stops accepting", func() bool {
		return !dialOK(t, addr)
	})
}

type fakeServer struct {
	serve    func() error
	shutdown func() error
}

func (s *fakeServer) Serve() error {
	return s.serve()
}

func (s *fakeServer) Shutdown() error {
	return s.shutdown()
}

func newGateServer(onServe func()) *fakeServer {
	release := make(chan struct{})

	return &fakeServer{
		serve: func() error {
			if onServe != nil {
				onServe()
			}

			<-release

			return nil
		},
		shutdown: func() error {
			close(release)

			return nil
		},
	}
}

func startAsync(ctx context.Context, app *starter.Starter) <-chan error {
	errCh := make(chan error, 1)

	go func() {
		errCh <- app.StartServers(ctx)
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
		t.Fatal("timed out waiting for StartServers")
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

func reserveAddr(t *testing.T) string {
	t.Helper()

	listener := listenLocal(t)
	addr := listener.Addr().String()

	if err := listener.Close(); err != nil {
		t.Fatalf("close listener: %v", err)
	}

	return addr
}

func listenLocal(t *testing.T) net.Listener {
	t.Helper()

	var listenConfig net.ListenConfig

	listener, err := listenConfig.Listen(context.Background(), "tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("listen: %v", err)
	}

	return listener
}

func newTestHTTPServer(addr string) *http.Server {
	return &http.Server{
		Addr:              addr,
		ReadHeaderTimeout: time.Second,
		Handler:           http.HandlerFunc(func(http.ResponseWriter, *http.Request) {}),
	}
}

func waitUntil(t *testing.T, what string, done func() bool) {
	t.Helper()

	deadline := time.Now().Add(startTimeout)

	for time.Now().Before(deadline) {
		if done() {
			return
		}

		time.Sleep(pollInterval)
	}

	t.Fatalf("timed out waiting for %s", what)
}

func httpOK(t *testing.T, addr string) bool {
	t.Helper()

	req, err := http.NewRequestWithContext(context.Background(), http.MethodGet, "http://"+addr, http.NoBody)
	if err != nil {
		t.Fatalf("new request: %v", err)
	}

	client := &http.Client{Timeout: dialTimeout}

	resp, err := client.Do(req)
	if err != nil {
		return false
	}

	if err := resp.Body.Close(); err != nil {
		t.Fatalf("close response body: %v", err)
	}

	return resp.StatusCode == http.StatusOK
}

func dialOK(t *testing.T, addr string) bool {
	t.Helper()

	dialer := net.Dialer{Timeout: dialTimeout}

	conn, err := dialer.DialContext(context.Background(), "tcp", addr)
	if err != nil {
		return false
	}

	if err := conn.Close(); err != nil {
		t.Fatalf("close connection: %v", err)
	}

	return true
}
