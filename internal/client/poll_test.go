package client_test

import (
	"context"
	"fmt"
	"io"
	"io/fs"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"sync/atomic"
	"syscall"
	"testing"
	"testing/synctest"
	"time"

	"github.com/cockroachdb/errors"

	"github.com/cozystack/terraform-provider-cozystack/internal/client"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/apimachinery/pkg/runtime/schema"
	"k8s.io/client-go/rest"
	k8stesting "k8s.io/client-go/testing"
)

func statusError(code int32) error {
	return &apierrors.StatusError{ErrStatus: metav1.Status{Code: code, Message: http.StatusText(int(code))}}
}

func dialError(err error) error {
	return &url.Error{Op: "Get", URL: "https://api.example.test", Err: &net.OpError{Op: "dial", Net: "tcp", Err: err}}
}

func TestPoll_RetriesOnlyTransientErrors(t *testing.T) {
	t.Parallel()

	tenants := schema.GroupResource{Group: "apps.cozystack.io", Resource: "tenants"}

	for name, test := range map[string]struct {
		err       error
		transient bool
	}{
		"500 without a reason": {err: statusError(http.StatusInternalServerError), transient: true},
		"502":                  {err: statusError(http.StatusBadGateway), transient: true},
		"503":                  {err: apierrors.NewServiceUnavailable("not yet"), transient: true},
		"504":                  {err: apierrors.NewTimeoutError("not yet", 1), transient: true},
		"429":                  {err: apierrors.NewTooManyRequests("not yet", 1), transient: true},
		"wrapped 503":          {err: errors.Wrap(apierrors.NewServiceUnavailable("not yet"), "reading"), transient: true},
		"connection refused":   {err: dialError(syscall.ECONNREFUSED), transient: true},
		"connection reset":     {err: dialError(syscall.ECONNRESET), transient: true},
		"connection closed":    {err: &url.Error{Op: "Get", URL: "https://api.example.test", Err: io.EOF}, transient: true},
		"connection lost":      {err: errors.New("http2: client connection lost"), transient: true},
		"network timeout":      {err: dialError(&net.DNSError{IsTimeout: true}), transient: true},
		"dial timeout":         {err: dialError(context.DeadlineExceeded), transient: true},
		"no route to host":     {err: dialError(syscall.EHOSTUNREACH), transient: true},
		"network unreachable":  {err: dialError(syscall.ENETUNREACH), transient: true},
		"broken pipe":          {err: dialError(syscall.EPIPE), transient: true},

		"400":                     {err: apierrors.NewBadRequest("no")},
		"401":                     {err: apierrors.NewUnauthorized("no")},
		"403":                     {err: apierrors.NewForbidden(tenants, "dev", errCause)},
		"404":                     {err: apierrors.NewNotFound(tenants, "dev")},
		"409":                     {err: apierrors.NewConflict(tenants, "dev", errCause)},
		"501":                     {err: statusError(http.StatusNotImplemented)},
		"no credential plugin":    {err: &fs.PathError{Op: "fork/exec", Path: "plugin", Err: syscall.ENOENT}},
		"refused by the TLS peer": {err: &net.OpError{Op: "remote error", Err: errCause}},
		"unknown host":            {err: dialError(&net.DNSError{IsNotFound: true})},
		"unexpected error":        {err: errCause},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			synctest.Test(t, func(t *testing.T) {
				reads := 0

				err := client.Poll(t.Context(), time.Second, time.Minute, func(context.Context) (bool, error) {
					reads++
					if reads < 20 {
						return false, test.err
					}

					return true, nil
				})

				if test.transient {
					if err != nil || reads != 20 {
						t.Errorf("error = %v after %d reads, want success on the first answer", err, reads)
					}

					return
				}

				if !errors.Is(err, test.err) || reads != 1 {
					t.Errorf("error = %v after %d reads, want the failure of the only read", err, reads)
				}
			})
		})
	}
}

// The errors of the transport depend on where the connection breaks, and
// client-go wraps some of them, so a real server has to break it.
func TestPoll_RetriesAfterABrokenConnection(t *testing.T) {
	t.Parallel()

	const object = `{"apiVersion":"apps.cozystack.io/v1alpha1","kind":"Redis","metadata":{"name":"db","namespace":"tenant-root"}}`

	for name, breakIt := range map[string]http.HandlerFunc{
		"before the headers": func(http.ResponseWriter, *http.Request) { panic(http.ErrAbortHandler) },
		"inside the body": func(w http.ResponseWriter, _ *http.Request) {
			_, _ = io.WriteString(w, object[:20])
			_ = http.NewResponseController(w).Flush()

			panic(http.ErrAbortHandler)
		},
	} {
		for _, http2 := range []bool{false, true} {
			if !http2 && name == "before the headers" {
				continue // client-go repeats this one itself, with a pause of a second.
			}

			t.Run(fmt.Sprintf("%s, HTTP/2 %v", name, http2), func(t *testing.T) {
				t.Parallel()

				var reads atomic.Int32

				const broken = 3

				server := httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
					if (r.ProtoMajor == 2) != http2 {
						t.Errorf("protocol = %s", r.Proto)
					}

					w.Header().Set("Content-Type", "application/json")

					if reads.Add(1) <= broken {
						breakIt(w, r)
					}

					_, _ = io.WriteString(w, object)
				}))
				server.EnableHTTP2 = http2
				server.StartTLS()
				t.Cleanup(server.Close)

				tls := rest.TLSClientConfig{Insecure: true}
				if !http2 {
					tls.NextProtos = []string{"http/1.1"}
				}

				api, err := client.NewForConfig(&rest.Config{Host: server.URL, TLSClientConfig: tls, QPS: -1})
				if err != nil {
					t.Fatal(err)
				}

				err = client.Poll(t.Context(), time.Millisecond, time.Minute, func(ctx context.Context) (bool, error) {
					_, err := api.Get(ctx, client.RedisResource(), "tenant-root", "db")

					return err == nil, err //nolint:wrapcheck // Poll has to see the error of the client
				})
				if err != nil || reads.Load() != broken+1 {
					t.Errorf("error = %v after %d requests, want success on the first whole answer", err, reads.Load())
				}
			})
		}
	}
}

func TestPoll_Ends(t *testing.T) {
	t.Parallel()

	unavailable := statusError(http.StatusServiceUnavailable)

	for name, test := range map[string]struct {
		read    func(ctx context.Context, cancel context.CancelFunc, reads int) (bool, error)
		want    error
		text    string
		elapsed time.Duration
		failed  bool
	}{
		"at the deadline with the last failure": {
			read: func(context.Context, context.CancelFunc, int) (bool, error) { return false, unavailable },
			want: context.DeadlineExceeded, text: "the last read failed: Service Unavailable: context deadline exceeded",
			elapsed: 10 * time.Second, failed: true,
		},
		"at the deadline without a failure that a later answer outdated": {
			read: func(_ context.Context, _ context.CancelFunc, reads int) (bool, error) {
				if reads == 1 {
					return false, unavailable
				}

				return false, nil
			},
			want: context.DeadlineExceeded, text: "context deadline exceeded", elapsed: 10 * time.Second,
		},
		"at the deadline inside a read, with the failure before it": {
			read: func(ctx context.Context, _ context.CancelFunc, reads int) (bool, error) {
				if reads == 1 {
					return false, unavailable
				}

				<-ctx.Done()

				return false, ctx.Err()
			},
			want: context.DeadlineExceeded, text: "the last read failed: Service Unavailable: context deadline exceeded",
			elapsed: 10 * time.Second, failed: true,
		},
		"on a permanent failure after a transient one": {
			read: func(_ context.Context, _ context.CancelFunc, reads int) (bool, error) {
				if reads == 1 {
					return false, unavailable
				}

				return false, errCause
			},
			want: errCause, text: "backend refused", elapsed: 3 * time.Second,
		},
		"on cancellation during a transient failure": {
			read: func(_ context.Context, cancel context.CancelFunc, _ int) (bool, error) {
				cancel()

				return false, unavailable
			},
			want: context.Canceled, text: "context canceled",
		},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			synctest.Test(t, func(t *testing.T) {
				ctx, cancel := context.WithCancel(t.Context())
				defer cancel()

				start, reads := time.Now(), 0

				err := client.Poll(ctx, 3*time.Second, 10*time.Second, func(ctx context.Context) (bool, error) {
					reads++

					return test.read(ctx, cancel, reads)
				})

				if !errors.Is(err, test.want) || err.Error() != test.text {
					t.Errorf("error = %v, want %q", err, test.text)
				}

				if got := errors.Is(err, client.ErrLastReadFailed); got != test.failed {
					t.Errorf("errors.Is(err, ErrLastReadFailed) = %v, want %v", got, test.failed)
				}

				if elapsed := time.Since(start); elapsed != test.elapsed {
					t.Errorf("waited %v, want %v", elapsed, test.elapsed)
				}
			})
		})
	}
}

func TestWaitForReady_KeepsTheLastObservation(t *testing.T) {
	t.Parallel()

	for name, test := range map[string]struct {
		err  error
		want error
		text string
	}{
		"transient failures until the deadline": {
			err: apierrors.NewServiceUnavailable("not yet"), want: context.DeadlineExceeded,
			text: "waiting for Tenant tenant-root/dev to become ready: the last read failed: not yet: context deadline exceeded",
		},
		"permanent failure": {
			err: errCause, want: errCause, text: "waiting for Tenant tenant-root/dev to become ready: backend refused",
		},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			synctest.Test(t, func(t *testing.T) {
				fake := newFake()
				api := client.New(fake)

				if _, err := api.Create(t.Context(), client.TenantResource(), &client.Application{Name: "dev", Namespace: "tenant-root"}); err != nil {
					t.Fatal(err)
				}

				reads := 0

				fake.PrependReactor("get", "tenants", func(k8stesting.Action) (bool, runtime.Object, error) {
					reads++

					return reads > 1, nil, test.err
				})

				got, _, err := api.WaitForFreshReady(t.Context(), client.TenantResource(), "tenant-root", "dev", time.Minute, nil)
				if !errors.Is(err, test.want) || err.Error() != test.text {
					t.Errorf("error = %v, want %q", err, test.text)
				}

				if got.Name != "dev" {
					t.Errorf("last observation = %+v, want the object of the first read", got)
				}
			})
		})
	}
}
