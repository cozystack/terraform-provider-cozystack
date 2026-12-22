package provider

import (
	"context"
	"reflect"
	"testing"

	"github.com/cozystack/cozystack/api/apps/v1alpha1/redis"
	"github.com/cozystack/terraform-provider-cozystack/internal/client"
	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-framework/types"
)

func redisTLS(enabled types.Bool, authClients types.String) types.Object {
	return types.ObjectValueMust(redisTLSObjectType(), map[string]attr.Value{
		attrEnabled:     enabled,
		attrAuthClients: authClients,
	})
}

func fullRedisModel() redisModel {
	return redisModel{
		Name:            types.StringValue("cache"),
		Namespace:       types.StringValue("tenant-root"),
		Replicas:        types.Int64Value(3),
		Size:            types.StringValue("2Gi"),
		StorageClass:    types.StringValue("replicated"),
		External:        types.BoolValue(false),
		Version:         types.StringValue("v8"),
		AuthEnabled:     types.BoolValue(true),
		ResourcesPreset: types.StringValue("t1.small"),
		Resources: types.ObjectValueMust(resourcesObjectType(), map[string]attr.Value{
			"cpu":    types.StringValue("500m"),
			"memory": types.StringValue("512Mi"),
		}),
		TLS: redisTLS(types.BoolValue(true), types.StringValue("no")),

		SchedulingClass: types.StringValue("gpu-west"),
	}
}

func TestRedisExpand_CoreFields(t *testing.T) {
	t.Parallel()

	model := fullRedisModel()

	got, diags := model.expand(context.Background())
	if diags.HasError() {
		t.Fatalf("expand diagnostics: %v", diags)
	}

	if got.Name != "cache" || got.Namespace != "tenant-root" {
		t.Errorf("identity = %s/%s, want tenant-root/cache", got.Namespace, got.Name)
	}
	if got.Spec["replicas"] != int64(3) {
		t.Errorf("spec.replicas = %v (%T), want int64 3", got.Spec["replicas"], got.Spec["replicas"])
	}
	if got.Spec["size"] != "2Gi" {
		t.Errorf("spec.size = %v, want 2Gi", got.Spec["size"])
	}
	if got.Spec["version"] != "v8" {
		t.Errorf("spec.version = %v, want v8", got.Spec["version"])
	}
	if got.Spec["authEnabled"] != true {
		t.Errorf("spec.authEnabled = %v, want true", got.Spec["authEnabled"])
	}
}

func TestRedisExpand_Resources(t *testing.T) {
	t.Parallel()

	model := fullRedisModel()

	got, diags := model.expand(context.Background())
	if diags.HasError() {
		t.Fatalf("expand diagnostics: %v", diags)
	}

	resources, ok := got.Spec["resources"].(map[string]any)
	if !ok {
		t.Fatalf("spec.resources type = %T, want map[string]any", got.Spec["resources"])
	}
	if resources["cpu"] != "500m" || resources["memory"] != "512Mi" {
		t.Errorf("resources = %v, want cpu=500m memory=512Mi", resources)
	}
}

func TestRedisExpand_NullResourcesYieldsEmptyMap(t *testing.T) {
	t.Parallel()

	model := fullRedisModel()
	model.Resources = types.ObjectNull(resourcesObjectType())

	got, diags := model.expand(context.Background())
	if diags.HasError() {
		t.Fatalf("expand diagnostics: %v", diags)
	}

	resources, ok := got.Spec["resources"].(map[string]any)
	if !ok || len(resources) != 0 {
		t.Errorf("resources = %v, want empty map", got.Spec["resources"])
	}
}

func TestRedisFlatten_RoundTrip(t *testing.T) {
	t.Parallel()

	app := &client.Application{
		Name:      "cache",
		Namespace: "tenant-root",
		Spec: map[string]any{
			"replicas":        int64(2),
			"size":            "1Gi",
			"storageClass":    "",
			"external":        false,
			"version":         "v7",
			"authEnabled":     true,
			"resourcesPreset": "t1.nano",
			"resources":       map[string]any{"cpu": "250m"},
		},
		Status: client.ApplicationStatus{Version: "0.6.1", Ready: true},
	}

	var model redisModel

	if diags := model.flatten(app); diags.HasError() {
		t.Fatalf("flatten diagnostics: %v", diags)
	}

	if model.ID.ValueString() != "tenant-root/cache" {
		t.Errorf("id = %q, want tenant-root/cache", model.ID.ValueString())
	}
	if model.Replicas.ValueInt64() != 2 {
		t.Errorf("replicas = %d, want 2", model.Replicas.ValueInt64())
	}
	if model.Version.ValueString() != "v7" {
		t.Errorf("version = %q, want v7", model.Version.ValueString())
	}
	if !model.Ready.ValueBool() {
		t.Errorf("ready = false, want true")
	}
	if model.ChartVersion.ValueString() != "0.6.1" {
		t.Errorf("chart_version = %q, want 0.6.1", model.ChartVersion.ValueString())
	}

	resources := model.Resources.Attributes()
	if cpu := resources["cpu"]; cpu == nil || cpu.(types.String).ValueString() != "250m" {
		t.Errorf("resources.cpu = %v, want 250m", cpu)
	}
	if memory := resources["memory"]; memory == nil || !memory.(types.String).IsNull() {
		t.Errorf("resources.memory = %v, want null", memory)
	}
}

func TestRedisFlatten_EmptyResourcesIsNull(t *testing.T) {
	t.Parallel()

	app := &client.Application{
		Name:      "cache",
		Namespace: "tenant-root",
		Spec:      map[string]any{"resources": map[string]any{}},
	}

	var model redisModel

	if diags := model.flatten(app); diags.HasError() {
		t.Fatalf("flatten diagnostics: %v", diags)
	}

	if !model.Resources.IsNull() {
		t.Errorf("resources = %v, want null for an empty block", model.Resources)
	}
}

// TestRedisExpandKeysMatchConfigSpec guards against field-name drift between the
// provider and the pinned redis.ConfigSpec.
func TestRedisExpandKeysMatchConfigSpec(t *testing.T) {
	t.Parallel()

	model := fullRedisModel()

	got, diags := model.expand(context.Background())
	if diags.HasError() {
		t.Fatalf("expand diagnostics: %v", diags)
	}

	assertManagedKeys(t, got.Spec, client.RedisResource())

	// Added by the pinned API and not modelled yet.
	assertSpecCoverage(t, got.Spec, redis.ConfigSpec{},
		"affinity",
		"maxmemory",
		"maxmemoryPolicy",
		"minReplicasMaxLag",
		"minReplicasToWrite",
		"sentinel",
		"snapshots",
	)
}

func TestRedisExpand_TLS(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name string
		tls  types.Object
		want any
	}{
		{name: "null block leaves the key to the server", tls: types.ObjectNull(redisTLSObjectType()), want: nil},
		{name: "unknown block leaves the key to the server", tls: types.ObjectUnknown(redisTLSObjectType()), want: nil},
		{
			name: "block kept from the empty server default is written empty",
			tls:  redisTLS(types.BoolNull(), types.StringNull()),
			want: map[string]any{},
		},
		{
			name: "explicit false is written",
			tls:  redisTLS(types.BoolValue(false), types.StringNull()),
			want: map[string]any{"enabled": false},
		},
		{
			name: "both fields are written",
			tls:  redisTLS(types.BoolValue(true), types.StringValue("optional")),
			want: map[string]any{"enabled": true, "authClients": "optional"},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			model := fullRedisModel()
			model.TLS = tt.tls

			got := expandSpec(t, &model)

			value, present := got["tls"]

			switch {
			case tt.want == nil && present:
				t.Errorf("spec.tls = %v, want the key left out", value)
			case tt.want != nil && !reflect.DeepEqual(value, tt.want):
				t.Errorf("spec.tls = %#v, want %#v", value, tt.want)
			}
		})
	}
}

// The server fills the `tls: {}` schema default on every read. Reading it back
// as an empty block rather than null lets an update that leaves the block unset
// plan it from state instead of as known after apply.
func TestRedisFlatten_TLS(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name string
		spec map[string]any
		want types.Object
	}{
		{name: "absent block is null", spec: map[string]any{}, want: types.ObjectNull(redisTLSObjectType())},
		{
			name: "schema default is an empty block",
			spec: map[string]any{"tls": map[string]any{}},
			want: redisTLS(types.BoolNull(), types.StringNull()),
		},
		{
			name: "set fields are kept",
			spec: map[string]any{"tls": map[string]any{"enabled": false, "authClients": "yes"}},
			want: redisTLS(types.BoolValue(false), types.StringValue("yes")),
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			var model redisModel

			flattenSpec(t, &model, tt.spec)

			if !model.TLS.Equal(tt.want) {
				t.Errorf("tls = %v, want %v", model.TLS, tt.want)
			}
		})
	}
}

func redisTLSAttribute(t *testing.T) schema.SingleNestedAttribute {
	t.Helper()

	attribute, ok := redisSchema().Attributes["tls"].(schema.SingleNestedAttribute)
	if !ok {
		t.Fatalf("tls is not a single nested attribute")
	}

	return attribute
}

// The RedisFailover schema rejects turning tls.enabled on or off for an
// existing instance, so an unconfigured block must carry the settings in state
// into an update instead of the server default.
func TestRedisTLSUnsetKeepsState(t *testing.T) {
	t.Parallel()

	ctx := context.Background()

	attribute := redisTLSAttribute(t)
	if !attribute.Optional || !attribute.Computed || attribute.Default != nil {
		t.Fatalf("tls must be Optional and Computed without a provider default")
	}

	state := redisTLS(types.BoolValue(true), types.StringValue("optional"))
	request := planmodifier.ObjectRequest{
		StateValue:  state,
		PlanValue:   types.ObjectUnknown(redisTLSObjectType()),
		ConfigValue: types.ObjectNull(redisTLSObjectType()),
	}
	response := &planmodifier.ObjectResponse{PlanValue: request.PlanValue}

	for _, modifier := range attribute.PlanModifiers {
		modifier.PlanModifyObject(ctx, request, response)
	}

	model := fullRedisModel()
	model.TLS = response.PlanValue

	want := map[string]any{"enabled": true, "authClients": "optional"}
	if got := expandSpec(t, &model)["tls"]; !reflect.DeepEqual(got, want) {
		t.Errorf("spec.tls = %#v, want %#v", got, want)
	}
}

// With enabled computed, a set block still has to say whether TLS is on.
func TestRedisTLSRequiresEnabled(t *testing.T) {
	t.Parallel()

	ctx := context.Background()
	attribute := redisTLSAttribute(t)

	tests := map[string]struct {
		tls       types.Object
		wantError bool
	}{
		"enabled set":     {tls: redisTLS(types.BoolValue(false), types.StringNull()), wantError: false},
		"enabled missing": {tls: redisTLS(types.BoolNull(), types.StringValue("yes")), wantError: true},
		"enabled unknown": {tls: redisTLS(types.BoolUnknown(), types.StringNull()), wantError: false},
		"block unset":     {tls: types.ObjectNull(redisTLSObjectType()), wantError: false},
	}

	for name, tt := range tests {
		config := &redisResourceModel{
			redisModel:   fullRedisModel(),
			WaitForReady: types.BoolNull(),
			WaitTimeout:  types.StringNull(),
		}
		config.ID, config.UID, config.ChartVersion = types.StringNull(), types.StringNull(), types.StringNull()
		config.Ready = types.BoolNull()
		config.TLS = tt.tls

		request := validator.ObjectRequest{
			Path:           path.Root(specTLS),
			PathExpression: path.MatchRoot(specTLS),
			ConfigValue:    tt.tls,
			Config:         tfsdk.Config{Schema: redisSchema(), Raw: modelRaw(ctx, t, redisSchema(), config)},
		}

		failed := false

		for _, check := range attribute.Validators {
			response := &validator.ObjectResponse{}
			check.ValidateObject(ctx, request, response)

			failed = failed || response.Diagnostics.HasError()
		}

		if failed != tt.wantError {
			t.Errorf("%s: rejected = %v, want %v", name, failed, tt.wantError)
		}
	}
}

// auth_clients left out of a set block is left out of the spec by an update; a
// plan with nothing else changed keeps the stored value.
func TestRedisTLSAuthClientsUnsetInSetBlock(t *testing.T) {
	t.Parallel()

	for name, changeOther := range map[string]bool{"other change": true, "no other change": false} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			ctx := context.Background()

			prior := &redisResourceModel{
				redisModel:   fullRedisModel(),
				WaitForReady: types.BoolValue(false),
				WaitTimeout:  types.StringValue("10m"),
			}
			prior.ID, prior.ChartVersion, prior.UID = types.StringValue("tenant-root/cache"), types.StringValue("1.0.0"), types.StringValue("uid-1")
			prior.Ready = types.BoolValue(true)
			prior.TLS = redisTLS(types.BoolValue(true), types.StringValue("yes"))

			config := *prior
			config.ID, config.ChartVersion, config.UID = types.StringNull(), types.StringNull(), types.StringNull()
			config.Ready = types.BoolNull()
			config.TLS = redisTLS(types.BoolValue(true), types.StringNull())

			if changeOther {
				config.WaitTimeout = types.StringValue("20m")
			}

			var planned redisResourceModel
			if diags := planUpdate(t, "cozystack_redis", redisSchema(), prior, &config).Get(ctx, &planned); diags.HasError() {
				t.Fatalf("plan.Get: %v", diags)
			}

			if !changeOther {
				if !planned.TLS.Equal(prior.TLS) {
					t.Errorf("planned tls = %v without changes, want the stored %v", planned.TLS, prior.TLS)
				}

				return
			}

			if got := planned.TLS.Attributes()[attrAuthClients]; !got.IsUnknown() {
				t.Errorf("planned tls.auth_clients = %v, want unknown", got)
			}

			want := map[string]any{attrEnabled: true}
			if got := expandSpec(t, &planned.redisModel)[specTLS]; !reflect.DeepEqual(got, want) {
				t.Errorf("spec.tls = %#v, want %#v", got, want)
			}
		})
	}
}

func TestRedisTLSAuthClientsValidator(t *testing.T) {
	t.Parallel()

	ctx := context.Background()

	authClients, ok := redisTLSAttribute(t).Attributes[attrAuthClients].(schema.StringAttribute)
	if !ok {
		t.Fatalf("tls.auth_clients is not a string attribute")
	}

	for value, wantError := range map[string]bool{"no": false, "optional": false, "yes": false, "false": true, "": true} {
		failed := false

		for _, check := range authClients.Validators {
			response := &validator.StringResponse{}
			check.ValidateString(ctx, validator.StringRequest{
				Path:        path.Root("tls").AtName(attrAuthClients),
				ConfigValue: types.StringValue(value),
			}, response)

			if response.Diagnostics.HasError() {
				failed = true
			}
		}

		if failed != wantError {
			t.Errorf("auth_clients %q rejected = %v, want %v", value, failed, wantError)
		}
	}
}
