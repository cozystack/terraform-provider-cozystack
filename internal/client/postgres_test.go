package client_test

import (
	"context"
	"reflect"
	"strings"
	"testing"

	"github.com/cockroachdb/errors"

	"github.com/cozystack/terraform-provider-cozystack/internal/client"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/apimachinery/pkg/runtime/schema"
	k8stesting "k8s.io/client-go/testing"
)

var postgresGVR = schema.GroupVersionResource{Group: "apps.cozystack.io", Version: "v1alpha1", Resource: "postgreses"}

func seedPostgres(spec map[string]any) *unstructured.Unstructured {
	return &unstructured.Unstructured{Object: map[string]any{
		"apiVersion": "apps.cozystack.io/v1alpha1",
		"kind":       "Postgres",
		"metadata":   map[string]any{"name": "db", "namespace": "tenant-root"},
		"spec":       spec,
	}}
}

func conflict() *apierrors.StatusError {
	return apierrors.NewConflict(postgresGVR.GroupResource(), "db", errors.New("the object has been modified"))
}

// A restore that starts between the read and the update makes the update
// conflict; the retry reads the restore's bootstrap and must refuse.
func TestUpdate_RefusesAfterAConflictWithARestore(t *testing.T) {
	t.Parallel()

	fake := newFake(seedPostgres(map[string]any{"bootstrap": map[string]any{"enabled": false}}))

	var updates int

	fake.PrependReactor("update", "postgreses", func(_ k8stesting.Action) (bool, runtime.Object, error) {
		updates++

		if err := fake.Tracker().Update(postgresGVR, seedPostgres(map[string]any{
			"bootstrap": map[string]any{"enabled": true},
		}), "tenant-root"); err != nil {
			t.Errorf("concurrent write: %v", err)
		}

		return true, nil, conflict()
	})

	res := client.PostgresResource()
	res.KeepLive = [][]string{{"bootstrap"}}

	_, err := client.New(fake).Update(context.Background(), res, &client.Application{
		Name: "db", Namespace: "tenant-root", Spec: map[string]any{"backup": map[string]any{"useSystemBucket": true}},
	})

	if err == nil || !strings.Contains(err.Error(), "restore") {
		t.Errorf("Update() error = %v, want the refusal from the retry", err)
	}

	if updates != 1 {
		t.Errorf("update attempts = %d, want 1: the retry must be refused before it is sent", updates)
	}
}

func TestUpdate_GivesUpAfterTwoConflicts(t *testing.T) {
	t.Parallel()

	fake := newFake(seedPostgres(map[string]any{}))

	var updates int

	fake.PrependReactor("update", "postgreses", func(_ k8stesting.Action) (bool, runtime.Object, error) {
		updates++

		return true, nil, conflict()
	})

	_, err := client.New(fake).Update(context.Background(), client.PostgresResource(), &client.Application{
		Name: "db", Namespace: "tenant-root", Spec: map[string]any{},
	})

	if !apierrors.IsConflict(err) {
		t.Errorf("Update() error = %v, want a conflict", err)
	}

	if updates != 2 {
		t.Errorf("update attempts = %d, want 2", updates)
	}
}

func TestUpdate_RefusesSystemBucketDuringRestore(t *testing.T) {
	t.Parallel()

	flags := []struct {
		name  string
		value any
	}{{"true", true}, {"false", false}, {"absent", nil}}

	for _, restoring := range flags {
		for _, systemBucket := range flags {
			t.Run("bootstrap.enabled "+restoring.name+", useSystemBucket "+systemBucket.name, func(t *testing.T) {
				t.Parallel()

				bootstrap := map[string]any{"oldName": "src"}
				if restoring.value != nil {
					bootstrap["enabled"] = restoring.value
				}

				spec := map[string]any{"replicas": int64(3), "bootstrap": bootstrap}
				if systemBucket.value != nil {
					spec["backup"] = map[string]any{"useSystemBucket": systemBucket.value}
				}

				fake := newFake(seedPostgres(map[string]any{"replicas": int64(2)}))

				_, err := client.New(fake).Update(context.Background(), client.PostgresResource(), &client.Application{
					Name: "db", Namespace: "tenant-root", Spec: spec,
				})

				var updates int

				for _, action := range fake.Actions() {
					if action.GetVerb() == "update" {
						updates++
					}
				}

				if restoring.value != true || systemBucket.value != true {
					if err != nil || updates != 1 {
						t.Errorf("Update() error = %v, update requests = %d; want the update sent", err, updates)
					}

					return
				}

				if err == nil || !strings.Contains(err.Error(), "restore") ||
					!strings.Contains(err.Error(), "use_system_bucket = false") {
					t.Errorf("Update() error = %v, want a refusal that names the restore and use_system_bucket = false", err)
				}

				if updates != 0 {
					t.Errorf("update requests = %d, want none after a refusal", updates)
				}
			})
		}
	}
}

func TestUpdate_ReplacesTheSpecOfAKindWithoutManagedKeys(t *testing.T) {
	t.Parallel()

	c := client.New(newFake())
	ctx := context.Background()
	res := client.TenantGatewayResource()

	if _, err := c.Create(ctx, res, &client.Application{
		Name:      "dev",
		Namespace: "tenant-root",
		Spec:      map[string]any{"etcd": true, "host": "dev.example.test"},
	}); err != nil {
		t.Fatalf("Create() error = %v", err)
	}

	spec := map[string]any{"monitoring": true}

	if _, err := c.Update(ctx, res, &client.Application{Name: "dev", Namespace: "tenant-root", Spec: spec}); err != nil {
		t.Fatalf("Update() error = %v", err)
	}

	got, err := c.Get(ctx, res, "tenant-root", "dev")
	if err != nil {
		t.Fatalf("Get() error = %v", err)
	}

	if !reflect.DeepEqual(got.Spec, spec) {
		t.Errorf("spec after update = %v, want %v", got.Spec, spec)
	}
}
