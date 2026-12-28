package client_test

import (
	"context"
	"slices"
	"testing"
	"testing/synctest"
	"time"

	"github.com/cockroachdb/errors"
	"github.com/cozystack/terraform-provider-cozystack/internal/client"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/apimachinery/pkg/runtime/schema"
	dynamicfake "k8s.io/client-go/dynamic/fake"
	k8stesting "k8s.io/client-go/testing"
)

func readyCondition(status, release, since string) map[string]any {
	condition := map[string]any{"type": "Ready", "status": status, "reason": "Upgrade", "message": "release " + release}
	if since != "" {
		condition["lastTransitionTime"] = since
	}

	return condition
}

func postgresWith(replicas int64, ready map[string]any) *unstructured.Unstructured {
	object := seedPostgres(map[string]any{"replicas": replicas})
	object.Object["status"] = map[string]any{"conditions": []any{ready}}

	return object
}

// observed serves the given Ready conditions to the reads that follow the
// update, one each, the last one for good.
func observed(before map[string]any, after ...map[string]any) *client.Client {
	fake := newFake(postgresWith(2, before))
	written := false
	reads := 0

	fake.PrependReactor("update", "postgreses", func(_ k8stesting.Action) (bool, runtime.Object, error) {
		written = true

		return true, postgresWith(3, before), nil
	})
	fake.PrependReactor("get", "postgreses", func(_ k8stesting.Action) (bool, runtime.Object, error) {
		if !written {
			return false, nil, nil
		}

		reads++

		// A nil condition stands for a read the server fails for a while, an
		// empty one for a read it refuses, "throttled" for one the rate limiter does.
		ready := after[min(reads, len(after))-1]
		if ready["throttled"] != nil {
			return true, nil, errors.New("rate: Wait(n=1) would exceed context deadline")
		}

		if ready != nil && len(ready) == 0 {
			return true, nil, apierrors.NewForbidden(schema.GroupResource{Resource: "postgreses"}, "db", nil)
		}

		if ready == nil {
			return true, nil, apierrors.NewServiceUnavailable("unavailable")
		}

		return true, postgresWith(3, ready), nil
	})

	return client.New(fake)
}

func TestWaitForFreshReady(t *testing.T) {
	t.Parallel()

	const then, later = "2026-01-01T00:00:00Z", "2026-01-01T00:01:00Z"

	old := readyCondition("True", "v1", then)
	running := readyCondition("Unknown", "v1", later)
	done := readyCondition("True", "v2", later)

	tests := map[string]struct {
		before  map[string]any
		after   []map[string]any
		timeout time.Duration
		took    time.Duration
		message string
		stale   bool
		fails   bool
	}{
		"the previous Ready, then the upgrade": {
			before: old, after: []map[string]any{old, old, running, done},
			timeout: 10 * time.Minute, took: 15 * time.Second, message: "release v2",
		},
		"an upgrade between two reads": {
			before: old, after: []map[string]any{done},
			timeout: 10 * time.Minute, message: "release v2",
		},
		"no change": {
			before: old, after: []map[string]any{old},
			timeout: 10 * time.Minute, took: 2 * time.Minute, message: "release v1", stale: true,
		},
		"no change within a short timeout": {
			before: old, after: []map[string]any{old},
			timeout: 30 * time.Second, took: 30 * time.Second, message: "release v1", stale: true,
		},
		"a change that never turns ready": {
			before: old, after: []map[string]any{running},
			timeout: time.Minute, took: time.Minute, message: "release v1", fails: true,
		},
		"no change and the last read failed": {
			before: old, after: []map[string]any{old, nil},
			timeout: 30 * time.Second, took: 30 * time.Second, fails: true,
		},
		"never ready and no change": {
			before: readyCondition("False", "v1", then), after: []map[string]any{readyCondition("False", "v1", then)},
			timeout: 30 * time.Second, took: 30 * time.Second, fails: true,
		},
		// The reads of the first two minutes, then one the server refuses.
		"no change and then a refused read": {
			before: old, after: append(slices.Repeat([]map[string]any{old}, 24), map[string]any{}),
			timeout: 10 * time.Minute, took: 2 * time.Minute, fails: true,
		},
		// client-go refuses a read that cannot start before the deadline.
		"no change and then a throttled read before the deadline": {
			before: old, after: append(slices.Repeat([]map[string]any{old}, 6), map[string]any{"throttled": true}),
			timeout: 31 * time.Second, took: 30 * time.Second, message: "release v1", stale: true,
		},
		"only the transition time changes": {
			before: old, after: []map[string]any{readyCondition("True", "v1", later)},
			timeout: 10 * time.Minute, message: "release v1",
		},
		"only the message changes": {
			before: old, after: []map[string]any{readyCondition("True", "v2", then)},
			timeout: 10 * time.Minute, message: "release v2",
		},
		// Known limitation: the status does not say which spec it describes.
		"an upgrade that was running at the write ends": {
			before: readyCondition("Unknown", "v1", then), after: []map[string]any{old},
			timeout: 10 * time.Minute, message: "release v1",
		},
		"a condition without a transition time": {
			before: readyCondition("True", "v1", ""), after: []map[string]any{readyCondition("True", "v1", "")},
			timeout: 10 * time.Minute, message: "release v1",
		},
	}

	for name, tt := range tests {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			synctest.Test(t, func(t *testing.T) {
				api := observed(tt.before, tt.after...)
				res := client.PostgresResource()

				updated, err := api.Update(context.Background(), res, &client.Application{
					Name: "db", Namespace: "tenant-root", Spec: map[string]any{"replicas": int64(3)},
				})
				if err != nil {
					t.Fatalf("Update() error = %v", err)
				}

				start := time.Now()
				got, stale, err := api.WaitForFreshReady(
					context.Background(), res, "tenant-root", "db", tt.timeout, updated.ReadyBeforeWrite,
				)

				if (err != nil) != tt.fails || stale != tt.stale {
					t.Errorf("WaitForFreshReady() stale = %v, error = %v; want %v, failure %v", stale, err, tt.stale, tt.fails)
				}

				if took := time.Since(start); took != tt.took {
					t.Errorf("WaitForFreshReady() took %v, want %v", took, tt.took)
				}

				conditions, _, _ := unstructured.NestedSlice(got.Status.Raw, "conditions")
				if ready, ok := conditions[0].(map[string]any); !tt.fails && (!ok || ready["message"] != tt.message) {
					t.Errorf("WaitForFreshReady() returned %v, want %q", conditions, tt.message)
				}
			})
		})
	}
}

// Workloads that are not up at the timeout fail a wait whose Ready condition
// never changed, too.
func TestWaitForFreshReady_PendingWorkloads(t *testing.T) {
	t.Parallel()

	synctest.Test(t, func(t *testing.T) {
		old := readyCondition("True", "v1", "2026-01-01T00:00:00Z")
		stored := postgresWith(2, old)
		stored.Object["status"] = map[string]any{"conditions": []any{
			old, map[string]any{"type": "WorkloadsReady", "status": "False"},
		}}

		res := client.PostgresResource()
		res.AwaitWorkloads = func(map[string]any) bool { return true }
		before := map[string]any{
			"status": "True", "reason": "Upgrade", "message": "release v1", "lastTransitionTime": "2026-01-01T00:00:00Z",
		}

		_, stale, err := client.New(newFake(stored)).WaitForFreshReady(
			context.Background(), res, "tenant-root", "db", time.Minute, before,
		)
		if err == nil || stale {
			t.Errorf("WaitForFreshReady() stale = %v, error = %v; want a failure", stale, err)
		}
	})
}

// A Kind outside apps.cozystack.io can keep one Ready condition through an
// upgrade, so there is no change to wait for.
func TestUpdate_AwaitsNoChangeOutsideTheApplications(t *testing.T) {
	t.Parallel()

	stored := seedPostgres(map[string]any{"replicas": int64(2)})
	stored.Object["status"] = map[string]any{"conditions": []any{readyCondition("True", "v1", "2026-01-01T00:00:00Z")}}
	res := client.PostgresResource()
	res.Group = "cozystack.io"
	stored.SetAPIVersion("cozystack.io/v1alpha1")

	scheme := runtime.NewScheme()
	gvr := schema.GroupVersionResource{Group: res.Group, Version: "v1alpha1", Resource: res.Resource}
	fake := dynamicfake.NewSimpleDynamicClientWithCustomListKinds(scheme, map[schema.GroupVersionResource]string{gvr: "PostgresList"}, stored)

	updated, err := client.New(fake).Update(context.Background(), res, &client.Application{
		Name: "db", Namespace: "tenant-root", Spec: map[string]any{"replicas": int64(3)},
	})
	if err != nil || updated.ReadyBeforeWrite != nil {
		t.Errorf("Update() kept %v to wait out, error = %v", updated.ReadyBeforeWrite, err)
	}
}
