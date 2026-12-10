package connection

import (
	"context"
	"errors"
	"fmt"

	"golang.org/x/sync/errgroup"
)

// Connection is an outgoing dependency that must be opened before the process
// serves traffic and closed after it stops.
type Connection interface {
	Establish(ctx context.Context) error
	Terminate(ctx context.Context) error
}

var errConnectionIsNil = errors.New("connection is nil")

// Establish opens every connection. If one fails or ctx is canceled, the others
// stop and any connection that did open is terminated.
func Establish(ctx context.Context, connections ...Connection) error {
	if err := validate(connections); err != nil {
		return fmt.Errorf("establish connections: %w", err)
	}

	if len(connections) == 0 {
		return nil
	}

	if err := open(ctx, connections); err != nil {
		return fmt.Errorf("establish connections: %w", err)
	}

	return nil
}

// Terminate closes every connection. One failure does not skip the rest.
// ctx bounds the close itself, so pass a context that is still active.
func Terminate(ctx context.Context, connections ...Connection) error {
	if err := validate(connections); err != nil {
		return fmt.Errorf("terminate connections: %w", err)
	}

	if len(connections) == 0 {
		return nil
	}

	group := &errgroup.Group{}

	for _, conn := range connections {
		group.Go(terminateFunc(ctx, conn))
	}

	if err := group.Wait(); err != nil {
		return fmt.Errorf("terminate connections: %w", err)
	}

	return nil
}

func open(ctx context.Context, connections []Connection) error {
	group, groupCtx := errgroup.WithContext(ctx)
	opened := make([]bool, len(connections))

	for i := range connections {
		group.Go(establishFunc(groupCtx, connections[i], &opened[i]))
	}

	err := group.Wait()
	if err == nil {
		return nil
	}

	// groupCtx is already canceled. Close with a context that can still finish.
	if termErr := terminateOpened(context.WithoutCancel(ctx), connections, opened); termErr != nil {
		err = errors.Join(err, termErr)
	}

	return fmt.Errorf("open connections: %w", err)
}

func establishFunc(ctx context.Context, conn Connection, opened *bool) func() error {
	return func() error {
		if err := conn.Establish(ctx); err != nil {
			return fmt.Errorf("establish: %w", err)
		}

		*opened = true

		return nil
	}
}

func terminateOpened(ctx context.Context, connections []Connection, opened []bool) error {
	established := make([]Connection, 0, len(connections))

	for i, isOpen := range opened {
		if !isOpen {
			continue
		}

		established = append(established, connections[i])
	}

	if len(established) == 0 {
		return nil
	}

	return Terminate(ctx, established...)
}

func terminateFunc(ctx context.Context, conn Connection) func() error {
	return func() error {
		if err := conn.Terminate(ctx); err != nil {
			return fmt.Errorf("terminate: %w", err)
		}

		return nil
	}
}

func validate(connections []Connection) error {
	for _, conn := range connections {
		if conn == nil {
			return errConnectionIsNil
		}
	}

	return nil
}
