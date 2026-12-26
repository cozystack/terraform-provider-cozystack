package provider

import (
	"context"
	"reflect"
	"testing"

	"github.com/cozystack/terraform-provider-cozystack/internal/client"
	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	rschema "github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/apimachinery/pkg/runtime/schema"
	dynamicfake "k8s.io/client-go/dynamic/fake"
)

type gadgetSpec struct {
	Size   types.String `tfsdk:"size"`
	Note   types.String `tfsdk:"note"`
	Limits types.Object `tfsdk:"limits"`
	Users  types.Map    `tfsdk:"users"`
	Disks  types.List   `tfsdk:"disks"`
}

var gadgetSpecKeys = map[string]string{
	"size": "volumeSize", "note": "note",
	"limits": "resourceLimits", "limits.cpu": "cpuMax", "limits.memory": "memoryMax",
	"users": "users", "users.role": "roleName", "users.password": "password",
	"disks": "disks", "disks.name": "name", "disks.size": "size",
}

func gadgetSchema() rschema.Schema {
	computed := rschema.StringAttribute{Optional: true, Computed: true}

	return rschema.Schema{Attributes: map[string]rschema.Attribute{
		"size":   computed,
		"note":   rschema.StringAttribute{Optional: true},
		"limits": rschema.SingleNestedAttribute{Optional: true, Computed: true, Attributes: map[string]rschema.Attribute{"cpu": computed, "memory": computed}},
		"users": rschema.MapNestedAttribute{Optional: true, Computed: true, NestedObject: rschema.NestedAttributeObject{
			Attributes: map[string]rschema.Attribute{"role": computed, "password": computed},
		}},
		"disks": rschema.ListNestedAttribute{Optional: true, Computed: true, NestedObject: rschema.NestedAttributeObject{
			Attributes: map[string]rschema.Attribute{"name": computed, "size": computed},
		}},
	}}
}

func stringPair(first string, one types.String, second string, two types.String) types.Object {
	return types.ObjectValueMust(map[string]attr.Type{first: types.StringType, second: types.StringType}, map[string]attr.Value{first: one, second: two})
}

func gadget(set func(*gadgetSpec)) *gadgetSpec {
	null := types.StringNull()
	limits, user, disk := stringPair("cpu", null, "memory", null), stringPair("role", null, "password", null), stringPair("name", null, "size", null)
	model := &gadgetSpec{
		Limits: types.ObjectNull(limits.AttributeTypes(context.Background())),
		Users:  types.MapNull(user.Type(context.Background())),
		Disks:  types.ListNull(disk.Type(context.Background())),
	}
	set(model)

	return model
}

// applicationClient serves one application of the kind, tenant-root/name, that
// holds spec.
func applicationClient(res client.Resource, name string, spec map[string]any) *client.Client {
	return client.New(applicationAPI(res, name, spec))
}

func applicationAPI(res client.Resource, name string, spec map[string]any) *dynamicfake.FakeDynamicClient {
	live := &unstructured.Unstructured{Object: map[string]any{
		"apiVersion": "apps.cozystack.io/v1alpha1",
		"kind":       res.Kind,
		"metadata":   map[string]any{"name": name, "namespace": "tenant-root"},
		"spec":       spec,
	}}
	if res.Kind == client.TenantResource().Kind {
		live.Object["status"] = map[string]any{"namespace": "tenant-" + name}
	}

	gvr := schema.GroupVersionResource{Group: "apps.cozystack.io", Version: "v1alpha1", Resource: res.Resource}

	api := dynamicfake.NewSimpleDynamicClientWithCustomListKinds(
		runtime.NewScheme(), map[schema.GroupVersionResource]string{gvr: res.Kind + "List"})

	// The constructor guesses the plural from the Kind, which is wrong for Valkey.
	err := api.Tracker().Create(gvr, live, live.GetNamespace())
	if err != nil {
		panic(err)
	}

	return api
}

func TestUpdateKeepsTheLiveValueOfAnUnknownOverNull(t *testing.T) {
	t.Parallel()

	unknown, null, text := types.StringUnknown(), types.StringNull(), types.StringValue
	limits := func(cpu, memory types.String) types.Object { return stringPair("cpu", cpu, "memory", memory) }
	users := func(role, password types.String) types.Map {
		user := stringPair("role", role, "password", password)

		return types.MapValueMust(user.Type(context.Background()), map[string]attr.Value{"a.b": user})
	}
	disks := func(name, size types.String) types.List {
		disk := stringPair("name", name, "size", size)

		return types.ListValueMust(disk.Type(context.Background()), []attr.Value{disk})
	}
	liveLimits := map[string]any{"cpuMax": "2", "memoryMax": "4Gi"}

	for name, tt := range map[string]struct {
		plan, stored func(*gadgetSpec)
		live, want   map[string]any
	}{
		"unknown over null keeps the live value": {
			plan:   func(m *gadgetSpec) { m.Size = unknown },
			stored: func(*gadgetSpec) {},
			live:   map[string]any{"volumeSize": "10Gi"},
			want:   map[string]any{"volumeSize": "10Gi"},
		},
		"unknown over a stored value clears": {
			plan:   func(m *gadgetSpec) { m.Size = unknown },
			stored: func(m *gadgetSpec) { m.Size = text("10Gi") },
			live:   map[string]any{"volumeSize": "10Gi"},
			want:   map[string]any{},
		},
		"null removes": {
			plan:   func(*gadgetSpec) {},
			stored: func(m *gadgetSpec) { m.Note = text("old") },
			live:   map[string]any{"note": "old"},
			want:   map[string]any{},
		},
		"null over null removes": {
			plan:   func(*gadgetSpec) {},
			stored: func(*gadgetSpec) {},
			live:   map[string]any{"note": "outside"},
			want:   map[string]any{},
		},
		"known over null writes": {
			plan:   func(m *gadgetSpec) { m.Size = text("20Gi") },
			stored: func(*gadgetSpec) {},
			live:   map[string]any{"volumeSize": "10Gi"},
			want:   map[string]any{"volumeSize": "20Gi"},
		},
		"an unknown block over null keeps the live block": {
			plan:   func(m *gadgetSpec) { m.Limits = types.ObjectUnknown(m.Limits.AttributeTypes(context.Background())) },
			stored: func(*gadgetSpec) {},
			live:   map[string]any{"resourceLimits": liveLimits},
			want:   map[string]any{"resourceLimits": liveLimits},
		},
		"an unknown block over a stored one clears": {
			plan:   func(m *gadgetSpec) { m.Limits = types.ObjectUnknown(m.Limits.AttributeTypes(context.Background())) },
			stored: func(m *gadgetSpec) { m.Limits = limits(text("2"), null) },
			live:   map[string]any{"resourceLimits": liveLimits},
			want:   map[string]any{},
		},
		"an unknown child of a configured block over a null block": {
			plan:   func(m *gadgetSpec) { m.Limits = limits(text("1"), unknown) },
			stored: func(*gadgetSpec) {},
			live:   map[string]any{"resourceLimits": liveLimits},
			want:   map[string]any{"resourceLimits": map[string]any{"cpuMax": "1", "memoryMax": "4Gi"}},
		},
		"unknown children over a stored and a null one": {
			plan:   func(m *gadgetSpec) { m.Limits = limits(unknown, unknown) },
			stored: func(m *gadgetSpec) { m.Limits = limits(text("2"), null) },
			live:   map[string]any{"resourceLimits": liveLimits},
			want:   map[string]any{"resourceLimits": map[string]any{"memoryMax": "4Gi"}},
		},
		"an unknown child of a new map entry whose key holds a dot": {
			plan:   func(m *gadgetSpec) { m.Users = users(unknown, text("new")) },
			stored: func(*gadgetSpec) {},
			live:   map[string]any{"users": map[string]any{"a.b": map[string]any{"roleName": "reader", "password": "old"}}},
			want:   map[string]any{"users": map[string]any{"a.b": map[string]any{"roleName": "reader", "password": "new"}}},
		},
		"unknown children of a stored map entry": {
			plan:   func(m *gadgetSpec) { m.Users = users(unknown, unknown) },
			stored: func(m *gadgetSpec) { m.Users = users(text("reader"), null) },
			live:   map[string]any{"users": map[string]any{"a.b": map[string]any{"roleName": "reader", "password": "old"}}},
			want:   map[string]any{"users": map[string]any{"a.b": map[string]any{"password": "old"}}},
		},
		"a list element is written whole": {
			plan:   func(m *gadgetSpec) { m.Disks = disks(text("os"), unknown) },
			stored: func(*gadgetSpec) {},
			live:   map[string]any{"disks": []any{map[string]any{"name": "os", "size": "5Gi"}}},
			want:   map[string]any{"disks": []any{map[string]any{"name": "os"}}},
		},
		"no live value": {
			plan:   func(m *gadgetSpec) { m.Size, m.Limits = unknown, limits(text("1"), unknown) },
			stored: func(*gadgetSpec) {},
			live:   map[string]any{},
			want:   map[string]any{"resourceLimits": map[string]any{"cpuMax": "1"}},
		},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			ctx := context.Background()
			planned := gadget(tt.plan)

			spec, diags := expandGeneratedSpec(ctx, planned, gadgetSchema(), gadgetSpecKeys)
			if diags.HasError() {
				t.Fatalf("expand: %v", diags)
			}

			var pathDiags diag.Diagnostics

			res := client.Resource{Resource: "gadgets", Kind: "Gadget", Managed: []string{"volumeSize", "note", "resourceLimits", "users", "disks"}}
			res.KeepLive = keepLivePaths(ctx,
				tfsdk.Plan{Schema: gadgetSchema(), Raw: modelRaw(ctx, t, gadgetSchema(), planned)},
				tfsdk.State{Schema: gadgetSchema(), Raw: modelRaw(ctx, t, gadgetSchema(), gadget(tt.stored))},
				gadgetSpecKeys, &pathDiags)

			if pathDiags.HasError() {
				t.Fatalf("keepLivePaths: %v", pathDiags)
			}

			updated, err := applicationClient(res, "g", tt.live).
				Update(ctx, res, &client.Application{Name: "g", Namespace: "tenant-root", Spec: spec})
			if err != nil {
				t.Fatalf("Update() error = %v", err)
			}

			if !reflect.DeepEqual(updated.Spec, tt.want) {
				t.Errorf("spec after update = %v, want %v", updated.Spec, tt.want)
			}
		})
	}
}
