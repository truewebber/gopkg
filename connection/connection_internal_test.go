package connection

import (
	"context"
	"errors"
	"testing"
)

func TestEstablish_NilConnection(t *testing.T) {
	t.Parallel()

	requireErrorIs(t, Establish(context.Background(), nil), errConnectionIsNil)
}

func TestTerminate_NilConnection(t *testing.T) {
	t.Parallel()

	requireErrorIs(t, Terminate(context.Background(), nil), errConnectionIsNil)
}

func requireErrorIs(t *testing.T, err, target error) {
	t.Helper()

	if errors.Is(err, target) {
		return
	}

	t.Fatalf("error = %v, want %v", err, target)
}
