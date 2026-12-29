package client

import (
	"context"
	"io"
	"net"
	"net/http"
	"strings"
	"syscall"
	"time"

	"github.com/cockroachdb/errors"

	apierrors "k8s.io/apimachinery/pkg/api/errors"
	utilnet "k8s.io/apimachinery/pkg/util/net"
	"k8s.io/apimachinery/pkg/util/wait"
)

// ErrLastReadFailed marks a timeout of Poll whose last completed read failed, so
// the state of the object at the deadline is unknown.
var ErrLastReadFailed = errors.New("the last read failed")

// ErrWorkloadsPending marks a wait that ran out with Ready true and the
// workloads not yet up.
var ErrWorkloadsPending = errors.New("workloads are not ready")

// Poll calls condition at once and then every interval, until it reports true or
// the timeout ends. A transient failure of condition does not end the wait, any
// other one does.
func Poll(ctx context.Context, interval, timeout time.Duration, condition wait.ConditionWithContextFunc) error {
	var failed error

	err := wait.PollUntilContextTimeout(ctx, interval, timeout, true, func(ctx context.Context) (bool, error) {
		done, err := condition(ctx)

		// A read that the deadline cuts off is a timeout too, and says less
		// than the failure before it.
		cutOff := ctx.Err() != nil && errors.Is(err, context.DeadlineExceeded)
		if err != nil && (cutOff || !IsTransient(err)) {
			return false, err
		}

		failed = err

		return done, nil
	})

	if failed != nil && errors.Is(err, context.DeadlineExceeded) {
		err = errors.Mark(errors.Wrapf(err, "%v: %v", ErrLastReadFailed, failed), ErrLastReadFailed)
	}

	return err //nolint:wrapcheck // the callers add the object identity
}

// IsTransient reports whether a read may succeed when repeated.
func IsTransient(err error) bool {
	var status apierrors.APIStatus
	if errors.As(err, &status) {
		switch status.Status().Code {
		case http.StatusTooManyRequests, http.StatusInternalServerError, http.StatusBadGateway,
			http.StatusServiceUnavailable, http.StatusGatewayTimeout:
			return true
		default:
			return false
		}
	}

	// client-go wraps an error from inside a body, which IsProbableEOF does not
	// see through. The type of an HTTP/2 stream error is private to net/http.
	if utilnet.IsTimeout(err) || utilnet.IsProbableEOF(err) || utilnet.IsHTTP2ConnectionLost(err) ||
		errors.Is(err, io.ErrUnexpectedEOF) || strings.Contains(err.Error(), "stream error: stream ID ") {
		return true
	}

	// Windows has its own numbers for a connection refused, reset or unreachable.
	var (
		network *net.OpError
		errno   syscall.Errno
	)

	return errors.As(err, &network) && errors.As(network.Err, &errno)
}
