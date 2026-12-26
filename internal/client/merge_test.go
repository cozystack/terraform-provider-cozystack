package client_test

import (
	"context"
	"reflect"
	"testing"

	"github.com/cockroachdb/errors"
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

func TestUpdate_FillsTheKeepLivePathsOnEveryAttempt(t *testing.T) {
	t.Parallel()

	stale := map[string]any{"size": "10Gi", "users": map[string]any{"a.b": map[string]any{"role": "reader", "password": "x"}}}
	fresh := map[string]any{"size": "20Gi", "users": map[string]any{"a.b": map[string]any{"role": "admin", "password": "y"}}}
	fake := newFake(seedPostgres(stale))

	var updates int

	fake.PrependReactor("update", "postgreses", func(_ k8stesting.Action) (bool, runtime.Object, error) {
		updates++
		if updates > 1 {
			return false, nil, nil
		}

		if err := fake.Tracker().Update(postgresGVR, seedPostgres(fresh), "tenant-root"); err != nil {
			t.Errorf("concurrent write: %v", err)
		}

		return true, nil, conflict()
	})

	var refused []map[string]any

	res := managedPostgres()
	res.KeepLive = [][]string{{"size"}, {"users", "a.b", "role"}, {"hosts"}}
	res.Refuse = func(spec map[string]any) error {
		refused = append(refused, spec)

		return nil
	}

	got := updateManaged(t, client.New(fake), res, map[string]any{"users": map[string]any{"a.b": map[string]any{"password": "z"}}})

	want := func(size, role string) map[string]any {
		return map[string]any{"size": size, "users": map[string]any{"a.b": map[string]any{"role": role, "password": "z"}}}
	}
	if !reflect.DeepEqual(got, want("20Gi", "admin")) {
		t.Errorf("spec after the retry = %v, want %v", got, want("20Gi", "admin"))
	}

	if attempts := []map[string]any{want("10Gi", "reader"), want("20Gi", "admin")}; !reflect.DeepEqual(refused, attempts) {
		t.Errorf("Refuse saw %v, want %v", refused, attempts)
	}
}

func TestUpdate_ChecksTheLiveSpecOnEveryAttempt(t *testing.T) {
	t.Parallel()

	changed := map[string]any{"replicas": int64(2), "size": "20Gi"}
	fake := newFake(seedPostgres(map[string]any{"replicas": int64(2)}))

	fake.PrependReactor("update", "postgreses", func(_ k8stesting.Action) (bool, runtime.Object, error) {
		if err := fake.Tracker().Update(postgresGVR, seedPostgres(changed), "tenant-root"); err != nil {
			t.Errorf("concurrent write: %v", err)
		}

		return true, nil, conflict()
	})

	refusal := errors.New("size is set")
	res := managedPostgres()
	res.RefuseLive = func(live map[string]any) error {
		if _, set := live["size"]; set {
			return refusal
		}

		return nil
	}

	api := client.New(fake)

	_, err := api.Update(context.Background(), res, &client.Application{Name: "db", Namespace: "tenant-root", Spec: map[string]any{"replicas": int64(3)}})
	if !errors.Is(err, refusal) {
		t.Fatalf("Update() error = %v, want %v", err, refusal)
	}

	got, err := api.Get(context.Background(), res, "tenant-root", "db")
	if err != nil {
		t.Fatal(err)
	}

	if !reflect.DeepEqual(got.Spec, changed) {
		t.Errorf("the refused update left the spec %v, want %v", got.Spec, changed)
	}
}

func TestUpdate_KeepsUnmanagedKeysForANilSpec(t *testing.T) {
	t.Parallel()

	fake := newFake(seedPostgres(map[string]any{"replicas": int64(2), "dashboard": true}))

	if got, want := updateManaged(t, client.New(fake), managedPostgres(), nil), map[string]any{"dashboard": true}; !reflect.DeepEqual(got, want) {
		t.Errorf("spec after update = %v, want %v", got, want)
	}
}

func TestRawSpecAndMarkerKindsLeaveManagedNil(t *testing.T) {
	t.Parallel()

	for _, res := range []client.Resource{
		client.ApplicationDefinitionResource(),
		client.BackupClassResource(),
		client.BackupJobResource(),
		client.BackupResource(),
		client.PackageSourceResource(),
		client.SchedulingClassResource(),
		client.TenantGatewayResource(),
		client.TenantModuleResource(),
		client.TenantNamespaceResource(),
	} {
		if res.Managed != nil {
			t.Errorf("%s Managed = %q, want nil", res.Kind, res.Managed)
		}
	}
}

func TestUpdate_DropsASupersededKeyWhenItsReplacementChanges(t *testing.T) {
	t.Parallel()

	legacyCluster := map[string]any{"version": "7.3.63", "redundancyMode": "triple"}
	subnets := []any{map[string]any{"name": "vpc-a"}}
	networks := []any{map[string]any{"name": "vpc-b"}}

	keepNetworks := client.VMInstanceResource()
	keepNetworks.KeepLive = [][]string{{"networks"}}

	keepCluster := client.FoundationDBResource()
	keepCluster.KeepLive = [][]string{{"cluster"}}

	tests := []struct {
		name             string
		res              client.Resource
		live, spec, want map[string]any
	}{
		{
			name: "FoundationDB version kept",
			res:  client.FoundationDBResource(),
			live: map[string]any{"version": "v7.3", "cluster": legacyCluster},
			spec: map[string]any{"version": "v7.3", "cluster": map[string]any{"redundancyMode": "double"}},
			want: map[string]any{"version": "v7.3", "cluster": map[string]any{"version": "7.3.63", "redundancyMode": "double"}},
		},
		{
			name: "FoundationDB version changed",
			res:  client.FoundationDBResource(),
			live: map[string]any{"version": "v7.3", "cluster": legacyCluster},
			spec: map[string]any{"version": "v7.4", "cluster": map[string]any{"redundancyMode": "double"}},
			want: map[string]any{"version": "v7.4", "cluster": map[string]any{"redundancyMode": "double"}},
		},
		{
			name: "FoundationDB version changed, cluster kept live",
			res:  keepCluster,
			live: map[string]any{"version": "v7.3", "cluster": legacyCluster},
			spec: map[string]any{"version": "v7.4"},
			want: map[string]any{"version": "v7.4", "cluster": map[string]any{"redundancyMode": "triple"}},
		},
		{
			name: "VMInstance networks cleared",
			res:  client.VMInstanceResource(),
			live: map[string]any{"networks": networks, "subnets": subnets},
			spec: map[string]any{"networks": []any{}},
			want: map[string]any{"networks": []any{}},
		},
		{
			name: "VMInstance networks kept",
			res:  client.VMInstanceResource(),
			live: map[string]any{"networks": []any{}, "subnets": subnets},
			spec: map[string]any{"networks": []any{}},
			want: map[string]any{"networks": []any{}, "subnets": subnets},
		},
		{
			name: "VMInstance networks left out over an empty list",
			res:  client.VMInstanceResource(),
			live: map[string]any{"networks": []any{}, "subnets": subnets},
			spec: map[string]any{},
			want: map[string]any{"subnets": subnets},
		},
		{
			name: "VMInstance networks left out over a set list",
			res:  client.VMInstanceResource(),
			live: map[string]any{"networks": networks, "subnets": subnets},
			spec: map[string]any{},
			want: map[string]any{},
		},
		{
			name: "VMInstance networks left out and kept live",
			res:  keepNetworks,
			live: map[string]any{"networks": networks, "subnets": subnets},
			spec: map[string]any{},
			want: map[string]any{"networks": networks, "subnets": subnets},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			// The fake serves Postgres; only the kind's update rules matter here.
			res := tt.res
			res.Resource, res.Kind = "postgreses", "Postgres"

			got := updateManaged(t, client.New(newFake(seedPostgres(tt.live))), res, tt.spec)
			if !reflect.DeepEqual(got, tt.want) {
				t.Errorf("spec after update = %v, want %v", got, tt.want)
			}
		})
	}
}

func TestUpdate_EmittedValueWinsOverTheLiveOneAtAKeptPath(t *testing.T) {
	t.Parallel()

	fake := newFake(seedPostgres(map[string]any{"backup": map[string]any{"schedule": "live", "enabled": true}}))
	res := client.Resource{Resource: "postgreses", Kind: "Postgres", Managed: []string{"backup"}, KeepLive: [][]string{{"backup"}}}

	got := updateManaged(t, client.New(fake), res, map[string]any{"backup": map[string]any{"schedule": "emitted"}})
	want := map[string]any{"backup": map[string]any{"schedule": "emitted", "enabled": true}}

	if !reflect.DeepEqual(got, want) {
		t.Errorf("spec after update = %v, want %v", got, want)
	}
}
