package client_test

import (
	"context"
	"reflect"
	"testing"

	"github.com/cozystack/terraform-provider-cozystack/internal/client"
	"k8s.io/apimachinery/pkg/runtime"
	k8stesting "k8s.io/client-go/testing"
)

func managedPostgres() client.Resource {
	return client.Resource{Resource: "postgreses", Kind: "Postgres", Managed: []string{"replicas", "users", "hosts", "size"}}
}

func updateManaged(t *testing.T, c *client.Client, res client.Resource, spec map[string]any) map[string]any {
	t.Helper()

	ctx := context.Background()

	if _, err := c.Update(ctx, res, &client.Application{Name: "db", Namespace: "tenant-root", Spec: spec}); err != nil {
		t.Fatalf("Update() error = %v", err)
	}

	got, err := c.Get(ctx, res, "tenant-root", "db")
	if err != nil {
		t.Fatalf("Get() error = %v", err)
	}

	return got.Spec
}

func TestUpdate_KeepsTheKeysAKindDoesNotManage(t *testing.T) {
	t.Parallel()

	fake := newFake(seedPostgres(map[string]any{
		"replicas":   int64(2),
		"size":       "10Gi",
		"users":      map[string]any{"app": map[string]any{"password": "a"}, "old": map[string]any{"password": "b"}},
		"hosts":      []any{"a.example.test", "b.example.test"},
		"dashboard":  true,
		"newerField": map[string]any{"set": "outside"},
	}))

	spec := map[string]any{
		"replicas":   int64(3),
		"users":      map[string]any{"app": map[string]any{"password": "a"}},
		"hosts":      []any{"a.example.test"},
		"newerField": map[string]any{"set": "in the request"},
	}

	want := map[string]any{
		"replicas":   int64(3),
		"users":      map[string]any{"app": map[string]any{"password": "a"}},
		"hosts":      []any{"a.example.test"},
		"dashboard":  true,
		"newerField": map[string]any{"set": "in the request"},
	}

	if got := updateManaged(t, client.New(fake), managedPostgres(), spec); !reflect.DeepEqual(got, want) {
		t.Errorf("spec after update = %v, want %v", got, want)
	}

	if _, changed := spec["dashboard"]; changed {
		t.Errorf("Update modified the expanded spec it was given: %v", spec)
	}
}

func TestUpdate_RefusesOnTheMergedSpec(t *testing.T) {
	t.Parallel()

	fake := newFake(seedPostgres(map[string]any{"replicas": int64(2), "dashboard": true}))

	var seen map[string]any

	res := managedPostgres()
	res.Refuse = func(spec map[string]any) error {
		seen = spec

		return nil
	}

	updateManaged(t, client.New(fake), res, map[string]any{"replicas": int64(3)})

	if want := map[string]any{"replicas": int64(3), "dashboard": true}; !reflect.DeepEqual(seen, want) {
		t.Errorf("Refuse saw %v, want %v", seen, want)
	}
}

func TestUpdate_MergesFromTheReadAfterAConflict(t *testing.T) {
	t.Parallel()

	fake := newFake(seedPostgres(map[string]any{"replicas": int64(2), "dashboard": false}))

	var updates int

	fake.PrependReactor("update", "postgreses", func(_ k8stesting.Action) (bool, runtime.Object, error) {
		updates++
		if updates > 1 {
			return false, nil, nil
		}

		if err := fake.Tracker().Update(postgresGVR, seedPostgres(map[string]any{
			"replicas": int64(2), "dashboard": true, "size": "20Gi",
		}), "tenant-root"); err != nil {
			t.Errorf("concurrent write: %v", err)
		}

		return true, nil, conflict()
	})

	got := updateManaged(t, client.New(fake), managedPostgres(), map[string]any{"replicas": int64(3)})

	if want := map[string]any{"replicas": int64(3), "dashboard": true}; !reflect.DeepEqual(got, want) {
		t.Errorf("spec after the retry = %v, want %v", got, want)
	}
}

func TestUpdate_KeepsUnmanagedKeysForANilSpec(t *testing.T) {
	t.Parallel()

	fake := newFake(seedPostgres(map[string]any{"replicas": int64(2), "dashboard": true}))

	if got, want := updateManaged(t, client.New(fake), managedPostgres(), nil), map[string]any{"dashboard": true}; !reflect.DeepEqual(got, want) {
		t.Errorf("spec after update = %v, want %v", got, want)
	}
}
