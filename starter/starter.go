package starter

import (
	"context"
	"fmt"

	"golang.org/x/sync/errgroup"
)

type Starter struct {
	servers []Server
}

func NewStarter() *Starter {
	return &Starter{}
}

func (s *Starter) RegisterServer(server Server) {
	s.servers = append(s.servers, server)
}

func (s *Starter) StartServers(ctx context.Context) error {
	runCtx, cancel := context.WithCancel(ctx)
	defer cancel()

	group, groupCtx := errgroup.WithContext(runCtx)

	for _, server := range s.servers {
		group.Go(serveFunc(cancel, server))
		group.Go(shutdownFunc(groupCtx, server))
	}

	if err := group.Wait(); err != nil {
		return fmt.Errorf("start servers: %w", err)
	}

	return nil
}

func serveFunc(cancel context.CancelFunc, server Server) func() error {
	return func() error {
		if err := server.Serve(); err != nil {
			return fmt.Errorf("serve: %w", err)
		}

		// A nil error does not cancel the errgroup context, so stop the other servers explicitly.
		cancel()

		return nil
	}
}

func shutdownFunc(ctx context.Context, server Server) func() error {
	return func() error {
		<-ctx.Done()

		if err := server.Shutdown(); err != nil {
			return fmt.Errorf("shutdown: %w", err)
		}

		return nil
	}
}
