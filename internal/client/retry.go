package client

import (
	"context"
	"time"

	"github.com/cockroachdb/errors"

	apierrors "k8s.io/apimachinery/pkg/api/errors"
	"k8s.io/apimachinery/pkg/util/wait"
)

// Attempts without a pause all conflict while another writer keeps changing the
// object. The pauses add up to about 20s, and 30s with the jitter.
const (
	updateMaxAttempts = 10
	updateFirstPause  = 100 * time.Millisecond
	updateMaxPause    = 5 * time.Second
	updatePauseJitter = 0.5
)

// retryOnConflict calls write until it returns anything but a conflict, the
// attempts run out or ctx ends. write has to read the object it writes anew,
// and to return a conflict unwrapped: it is wrapped here, under subject.
func retryOnConflict(ctx context.Context, subject string, write func() error) error {
	pause := updateFirstPause

	for attempt := 1; ; attempt++ {
		err := write()
		if !apierrors.IsConflict(err) {
			return err
		}

		if attempt == updateMaxAttempts {
			return errors.Wrapf(err, "updating %s: it kept changing concurrently through %d attempts, run the apply again",
				subject, updateMaxAttempts)
		}

		select {
		case <-ctx.Done():
			return errors.Wrapf(errors.Join(ctx.Err(), err), "updating %s", subject)
		case <-time.After(wait.Jitter(pause, updatePauseJitter)):
		}

		pause = min(2*pause, updateMaxPause)
	}
}
