package provider

import (
	"context"
	"errors"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/cozystack/terraform-provider-cozystack/internal/client"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	rschema "github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-go/tftypes"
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

// fakeTerminating stores nothing, so a delete succeeds at once, yet its first
// terminatingReads gets still return tenant-root/dev with a deletion timestamp,
// the way an object held by a finalizer outlives its delete request. getErr,
// when set, fails every get instead.
func fakeTerminating(
	gvr schema.GroupVersionResource,
	kind string,
	terminatingReads int32,
	getErr error,
) (*client.Client, *atomic.Int32) {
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

	var gets atomic.Int32

	dyn.PrependReactor("get", gvr.Resource, func(k8stesting.Action) (bool, runtime.Object, error) {
		if getErr != nil {
			gets.Add(1)

			return true, nil, getErr
		}

		if gets.Add(1) <= terminatingReads {
			return true, terminating.DeepCopy(), nil
		}

		return false, nil, nil
	})

	return client.New(dyn), &gets
}

func fakeTerminatingTenant(terminatingReads int32, getErr error) (*client.Client, *atomic.Int32) {
	return fakeTerminating(tenantsGVR, "Tenant", terminatingReads, getErr)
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

	api, gets := fakeTerminatingTenant(1, nil)
	state := identityState(t, tenantSchema())

	var diags diag.Diagnostics

	deleteResource[tenantResourceModel](context.Background(), api, client.TenantResource(), &state, &diags)

	if diags.HasError() {
		t.Fatalf("deleteResource() diagnostics = %v, want none", diags)
	}

	if got := gets.Load(); got != 2 {
		t.Errorf("gets = %d, want 2: one seeing the terminating object, one seeing it gone", got)
	}
}

// The framework drops the resource from state only when Delete reports no
// error, so a failed wait must report one and leave the state alone.
func TestDeleteResource_FailedWaitKeepsTheObjectInState(t *testing.T) {
	t.Parallel()

	api, _ := fakeTerminatingTenant(0, errors.New("boom"))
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

// TenantSecret has its own Delete, which must wait like the shared one.
func TestTenantSecretDelete_WaitsForTerminatingObjectToDisappear(t *testing.T) {
	t.Parallel()

	ctx := context.Background()
	api, gets := fakeTerminating(tenantSecretsGVR, "TenantSecret", 1, nil)
	secrets := &tenantSecretResource{client: api}

	var schemaResp resource.SchemaResponse

	secrets.Schema(ctx, resource.SchemaRequest{}, &schemaResp)

	resp := resource.DeleteResponse{State: identityState(t, schemaResp.Schema)}

	secrets.Delete(ctx, resource.DeleteRequest{}, &resp)

	if resp.Diagnostics.HasError() {
		t.Fatalf("Delete() diagnostics = %v, want none", resp.Diagnostics)
	}

	if got := gets.Load(); got != 2 {
		t.Errorf("gets = %d, want 2: one seeing the terminating object, one seeing it gone", got)
	}
}

func TestWaitForDeletion(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name             string
		terminatingReads int32
		getErr           error
		wantGets         int32
		wantTimeout      bool
		wantErr          string
	}{
		{name: "gone after terminating reads", terminatingReads: 3, wantGets: 4},
		{name: "already gone", wantGets: 1},
		{name: "never gone", terminatingReads: 1 << 30, wantTimeout: true, wantErr: "still exists"},
		{name: "read error stops the wait", getErr: errors.New("boom"), wantGets: 1, wantErr: "boom"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			api, gets := fakeTerminatingTenant(tt.terminatingReads, tt.getErr)

			err := waitForDeletion(
				context.Background(), api, client.TenantResource(), "tenant-root", "dev",
				100*time.Millisecond, time.Millisecond,
			)

			if tt.wantErr == "" {
				if err != nil {
					t.Fatalf("waitForDeletion() error = %v, want nil", err)
				}
			} else if err == nil || !strings.Contains(err.Error(), tt.wantErr) {
				t.Fatalf("waitForDeletion() error = %v, want one containing %q", err, tt.wantErr)
			}

			if timedOut := errors.Is(err, context.DeadlineExceeded); timedOut != tt.wantTimeout {
				t.Errorf("errors.Is(err, DeadlineExceeded) = %v, want %v", timedOut, tt.wantTimeout)
			}

			if tt.wantGets != 0 && gets.Load() != tt.wantGets {
				t.Errorf("gets = %d, want %d", gets.Load(), tt.wantGets)
			}
		})
	}
}
