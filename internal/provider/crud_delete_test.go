package provider

import (
	"context"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"

	"github.com/cockroachdb/errors"

	"github.com/cozystack/terraform-provider-cozystack/internal/client"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	rschema "github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-go/tftypes"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/apimachinery/pkg/runtime/schema"
	dynamicfake "k8s.io/client-go/dynamic/fake"
	k8stesting "k8s.io/client-go/testing"
)

var (
	tenantsGVR       = schema.GroupVersionResource{Group: "apps.cozystack.io", Version: "v1alpha1", Resource: "tenants"}
	tenantSecretsGVR = schema.GroupVersionResource{Group: "core.cozystack.io", Version: "v1alpha1", Resource: "tenantsecrets"}
)

// fakeRequests counts the requests a fakeTerminating client received.
type fakeRequests struct {
	gets, deletes atomic.Int32
}

// fakeTerminating stores nothing, so a delete succeeds at once, yet its first
// terminatingReads gets still return tenant-root/dev with a deletion timestamp,
// the way an object held by a finalizer outlives its delete request. getErr,
// when set, fails every get instead, and deleteErr refuses the delete. Only
// requests for tenant-root/dev are answered and counted; any other falls
// through to the empty tracker.
func fakeTerminating(
	gvr schema.GroupVersionResource,
	kind string,
	terminatingReads int32,
	getErr, deleteErr error,
) (*client.Client, *fakeRequests) {
	dyn := dynamicfake.NewSimpleDynamicClientWithCustomListKinds(
		runtime.NewScheme(), map[schema.GroupVersionResource]string{gvr: kind + "List"},
	)

	terminating := &unstructured.Unstructured{Object: map[string]any{
		"apiVersion": gvr.GroupVersion().String(),
		"kind":       kind,
		"metadata": map[string]any{
			"namespace":         "tenant-root",
			"name":              "dev",
			"deletionTimestamp": "2026-01-01T00:00:00Z",
		},
	}}

	var requests fakeRequests

	isDev := func(action k8stesting.Action) bool {
		named, ok := action.(interface{ GetName() string })

		return ok && named.GetName() == "dev" && action.GetNamespace() == "tenant-root"
	}

	dyn.PrependReactor("delete", gvr.Resource, func(action k8stesting.Action) (bool, runtime.Object, error) {
		if !isDev(action) {
			return false, nil, nil
		}

		requests.deletes.Add(1)

		return deleteErr != nil, nil, deleteErr
	})

	dyn.PrependReactor("get", gvr.Resource, func(action k8stesting.Action) (bool, runtime.Object, error) {
		if !isDev(action) {
			return false, nil, nil
		}

		if getErr != nil {
			requests.gets.Add(1)

			return true, nil, getErr
		}

		if requests.gets.Add(1) <= terminatingReads {
			return true, terminating.DeepCopy(), nil
		}

		return false, nil, nil
	})

	return client.New(dyn), &requests
}

func fakeTerminatingTenant(terminatingReads int32, getErr, deleteErr error) (*client.Client, *fakeRequests) {
	return fakeTerminating(tenantsGVR, "Tenant", terminatingReads, getErr, deleteErr)
}

// identityState is a state of resourceSchema holding only tenant-root/dev.
func identityState(t *testing.T, resourceSchema rschema.Schema) tfsdk.State {
	t.Helper()

	ctx := context.Background()
	state := tfsdk.State{Schema: resourceSchema, Raw: tftypes.NewValue(resourceSchema.Type().TerraformType(ctx), nil)}

	var diags diag.Diagnostics

	diags.Append(state.SetAttribute(ctx, path.Root(attrNamespace), "tenant-root")...)
	diags.Append(state.SetAttribute(ctx, path.Root(attrName), "dev")...)

	if diags.HasError() {
		t.Fatalf("building state: %v", diags)
	}

	return state
}

// A destroy-then-create replacement reuses the name, and the create is rejected
// with AlreadyExists while the old object still exists.
func TestDeleteResource_WaitsForTerminatingObjectToDisappear(t *testing.T) {
	t.Parallel()

	api, requests := fakeTerminatingTenant(1, nil, nil)
	state := identityState(t, tenantSchema())

	var diags diag.Diagnostics

	deleteResource[tenantResourceModel](context.Background(), api, client.TenantResource(), &state, &diags)

	if diags.HasError() {
		t.Fatalf("deleteResource() diagnostics = %v, want none", diags)
	}

	if got := requests.deletes.Load(); got != 1 {
		t.Errorf("deletes = %d, want 1", got)
	}

	if got := requests.gets.Load(); got != 2 {
		t.Errorf("gets = %d, want 2: one seeing the terminating object, one seeing it gone", got)
	}
}

// A refused delete leaves nothing to wait for, so the destroy fails at once
// with that refusal alone.
func TestDeleteResource_RefusedDeleteDoesNotWait(t *testing.T) {
	t.Parallel()

	api, requests := fakeTerminatingTenant(0, nil, errors.New("admission webhook denied the request"))
	state := identityState(t, tenantSchema())

	var diags diag.Diagnostics

	deleteResource[tenantResourceModel](context.Background(), api, client.TenantResource(), &state, &diags)

	if got := diags.Errors(); len(got) != 1 || got[0].Summary() != "Unable to delete Tenant" {
		t.Fatalf("deleteResource() errors = %v, want the refused delete reported", got)
	}

	if got := requests.gets.Load(); got != 0 {
		t.Errorf("gets = %d, want 0: no wait after a refused delete", got)
	}
}

// The framework drops the resource from state only when Delete reports no
// error, so a failed wait must report one and leave the state alone.
func TestDeleteResource_FailedWaitKeepsTheObjectInState(t *testing.T) {
	t.Parallel()

	api, _ := fakeTerminatingTenant(0, errors.New("boom"), nil)
	state := identityState(t, tenantSchema())

	var diags diag.Diagnostics

	deleteResource[tenantResourceModel](context.Background(), api, client.TenantResource(), &state, &diags)

	if got := diags.Errors(); len(got) != 1 || got[0].Summary() != "Unable to wait for Tenant to be deleted" {
		t.Fatalf("deleteResource() errors = %v, want the failed wait reported", got)
	}

	var name string

	if getDiags := state.GetAttribute(context.Background(), path.Root(attrName), &name); getDiags.HasError() || name != "dev" {
		t.Errorf("state name = %q (%v), want the object kept in state", name, getDiags)
	}
}

// A context deadline ends the wait through the same path as deleteWaitTimeout,
// which is too long to wait out in a test.
func TestDeleteResource_TimedOutWaitKeepsTheObjectInState(t *testing.T) {
	t.Parallel()

	api, _ := fakeTerminatingTenant(1<<30, nil, nil)
	state := identityState(t, tenantSchema())

	ctx, cancel := context.WithTimeout(context.Background(), 50*time.Millisecond)
	defer cancel()

	var diags diag.Diagnostics

	deleteResource[tenantResourceModel](ctx, api, client.TenantResource(), &state, &diags)

	if got := diags.Errors(); len(got) != 1 || got[0].Summary() != "Timed out waiting for Tenant to be deleted" {
		t.Fatalf("deleteResource() errors = %v, want the timed-out wait reported", got)
	}

	var name string

	if getDiags := state.GetAttribute(context.Background(), path.Root(attrName), &name); getDiags.HasError() || name != "dev" {
		t.Errorf("state name = %q (%v), want the object kept in state", name, getDiags)
	}
}

// TenantSecret has its own Delete, which must wait like the shared one.
func TestTenantSecretDelete_WaitsForTerminatingObjectToDisappear(t *testing.T) {
	t.Parallel()

	ctx := context.Background()
	api, requests := fakeTerminating(tenantSecretsGVR, "TenantSecret", 1, nil, nil)
	secrets := &tenantSecretResource{client: api}

	var schemaResp resource.SchemaResponse

	secrets.Schema(ctx, resource.SchemaRequest{}, &schemaResp)

	resp := resource.DeleteResponse{State: identityState(t, schemaResp.Schema)}

	secrets.Delete(ctx, resource.DeleteRequest{}, &resp)

	if resp.Diagnostics.HasError() {
		t.Fatalf("Delete() diagnostics = %v, want none", resp.Diagnostics)
	}

	if got := requests.deletes.Load(); got != 1 {
		t.Errorf("deletes = %d, want 1", got)
	}

	if got := requests.gets.Load(); got != 2 {
		t.Errorf("gets = %d, want 2: one seeing the terminating object, one seeing it gone", got)
	}
}

func TestWaitForDeletion(t *testing.T) {
	t.Parallel()

	errBoom := errors.New("boom")
	unavailable := apierrors.NewServiceUnavailable("not yet")

	tests := []struct {
		name             string
		terminatingReads int32
		getErr           error
		wantGets         int32
		wantTimeout      bool
		wantErr          string
		wantElapsed      time.Duration
	}{
		{name: "gone after terminating reads", terminatingReads: 3, wantGets: 4, wantElapsed: 3 * time.Millisecond},
		{name: "already gone", wantGets: 1},
		{name: "never gone", terminatingReads: 1 << 30, wantTimeout: true, wantElapsed: 100 * time.Millisecond, wantErr: "Tenant tenant-root/dev still exists 100ms after the delete request: context deadline exceeded"},
		{name: "read error stops the wait", getErr: errBoom, wantGets: 1, wantErr: "waiting for Tenant tenant-root/dev to be deleted: boom"},
		{name: "API down until the deadline", getErr: unavailable, wantTimeout: true, wantElapsed: 100 * time.Millisecond, wantErr: "waiting for Tenant tenant-root/dev to be deleted: the last read failed: not yet: context deadline exceeded"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			// The bubble's clock advances only while every goroutine in it is
			// blocked, so a loaded machine cannot spend the timeout.
			synctest.Test(t, func(t *testing.T) {
				api, requests := fakeTerminatingTenant(tt.terminatingReads, tt.getErr, nil)

				start := time.Now()

				err := waitForDeletion(
					context.Background(), api, client.TenantResource(), "tenant-root", "dev",
					100*time.Millisecond, time.Millisecond,
				)

				if elapsed := time.Since(start); elapsed != tt.wantElapsed {
					t.Errorf("waited %v, want %v", elapsed, tt.wantElapsed)
				}

				if tt.wantErr == "" {
					if err != nil {
						t.Fatalf("waitForDeletion() error = %v, want nil", err)
					}
				} else if err == nil || err.Error() != tt.wantErr {
					t.Fatalf("waitForDeletion() error = %v, want %q", err, tt.wantErr)
				}

				if tt.getErr != nil && !tt.wantTimeout && !errors.Is(err, tt.getErr) {
					t.Errorf("errors.Is(err, getErr) = false for %v", err)
				}

				if timedOut := errors.Is(err, context.DeadlineExceeded); timedOut != tt.wantTimeout {
					t.Errorf("errors.Is(err, DeadlineExceeded) = %v, want %v", timedOut, tt.wantTimeout)
				}

				if tt.wantGets != 0 && requests.gets.Load() != tt.wantGets {
					t.Errorf("gets = %d, want %d", requests.gets.Load(), tt.wantGets)
				}
			})
		})
	}
}
