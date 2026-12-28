package provider

import (
	"context"
	"reflect"
	"testing"

	"github.com/cozystack/cozystack/api/apps/v1alpha1/redis"
	"github.com/cozystack/terraform-provider-cozystack/internal/client"
	"github.com/hashicorp/terraform-plugin-framework-jsontypes/jsontypes"
	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/path"
	rschema "github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-framework/types"
)

const redisAffinityJSON = `{"nodeAffinity":{"weight":1}}`

func redisTLS(enabled types.Bool, authClients types.String) types.Object {
	return redisBlock("tls", map[string]attr.Value{"enabled": enabled, "auth_clients": authClients})
}

func redisBlock(name string, values map[string]attr.Value) types.Object {
	return schemaBlock(redisSchema(), values, name)
}

func fullRedisModel() redisModel {
	str := types.StringValue

	return redisModel{
		Name:            str("cache"),
		Namespace:       str("tenant-root"),
		SchedulingClass: str("gpu-west"),
		redisSpec: redisSpec{
			Replicas:        types.Int64Value(3),
			Size:            str("20Gi"),
			Maxmemory:       str("256Mi"),
			MaxmemoryPolicy: str("allkeys-lru"),
			Snapshots:       types.BoolValue(false),
			Affinity: redisBlock("affinity", map[string]attr.Value{
				"redis":    jsontypes.NewNormalizedValue(redisAffinityJSON),
				"sentinel": jsontypes.NewNormalizedValue(`{}`),
			}),
			MinReplicasToWrite: types.Int64Value(1),
			MinReplicasMaxLag:  types.Int64Value(5),
			Sentinel: redisBlock("sentinel", map[string]attr.Value{
				"resources_preset": str("t1.micro"),
				"resources":        schemaBlock(redisSchema(), map[string]attr.Value{"cpu": str("100m"), "memory": str("64Mi")}, "sentinel", "resources"),
			}),
			TLS:             redisTLS(types.BoolValue(true), str("optional")),
			StorageClass:    str("replicated"),
			External:        types.BoolValue(true),
			ResourcesPreset: str("t1.medium"),
			Resources:       redisBlock("resources", map[string]attr.Value{"cpu": str("500m"), "memory": str("512Mi")}),
			Version:         str("v7"),
			AuthEnabled:     types.BoolValue(false),
		},
	}
}

func fullRedisSpec() map[string]any {
	return map[string]any{
		"replicas":        int64(3),
		"size":            "20Gi",
		"maxmemory":       "256Mi",
		"maxmemoryPolicy": "allkeys-lru",
		"snapshots":       false,
		"affinity": map[string]any{
			"redis":    map[string]any{"nodeAffinity": map[string]any{"weight": int64(1)}},
			"sentinel": map[string]any{},
		},
		"minReplicasToWrite": int64(1),
		"minReplicasMaxLag":  int64(5),
		"sentinel": map[string]any{
			"resourcesPreset": "t1.micro",
			"resources":       map[string]any{"cpu": "100m", "memory": "64Mi"},
		},
		"tls":             map[string]any{"enabled": true, "authClients": "optional"},
		"storageClass":    "replicated",
		"external":        true,
		"resourcesPreset": "t1.medium",
		"resources":       map[string]any{"cpu": "500m", "memory": "512Mi"},
		"version":         "v7",
		"authEnabled":     false,
		"schedulingClass": "gpu-west",
	}
}

func TestRedisExpand(t *testing.T) {
	t.Parallel()

	model := fullRedisModel()

	got, diags := model.expand(context.Background())
	if diags.HasError() {
		t.Fatalf("expand diagnostics: %v", diags)
	}

	if want := fullRedisSpec(); !reflect.DeepEqual(got.Spec, want) {
		t.Errorf("spec = %#v, want %#v", got.Spec, want)
	}
}

func TestRedisFlatten_RoundTrip(t *testing.T) {
	t.Parallel()

	var model redisModel

	app := &client.Application{
		Name:      "cache",
		Namespace: "tenant-root",
		UID:       "uid-1",
		Spec:      fullRedisSpec(),
		Status:    client.ApplicationStatus{Ready: true, Version: "1.2.3"},
	}
	if diags := model.flatten(app); diags.HasError() {
		t.Fatalf("flatten diagnostics: %v", diags)
	}

	want := fullRedisModel()
	if !reflect.DeepEqual(model.redisSpec, want.redisSpec) || !model.SchedulingClass.Equal(want.SchedulingClass) {
		t.Errorf("model = %v, want %v", model, want)
	}

	if !model.Ready.ValueBool() || model.ChartVersion.ValueString() != "1.2.3" || model.UID.ValueString() != "uid-1" {
		t.Errorf("ready = %v, chart_version = %v, uid = %v", model.Ready, model.ChartVersion, model.UID)
	}
}

func TestRedisFlattenReportsAValueOfAnotherType(t *testing.T) {
	t.Parallel()

	var model redisModel

	if diags := model.flatten(&client.Application{Spec: map[string]any{"replicas": "two"}}); !diags.HasError() {
		t.Error("no error for replicas that are not a number")
	}
}

func TestRedisExpandKeysMatchConfigSpec(t *testing.T) {
	t.Parallel()

	model := fullRedisModel()

	got, diags := model.expand(context.Background())
	if diags.HasError() {
		t.Fatalf("expand diagnostics: %v", diags)
	}

	assertManagedKeys(t, got.Spec, client.RedisResource())
	assertSpecCoverage(t, got.Spec, redis.ConfigSpec{})
}

func storedRedis() *redisResourceModel {
	prior := &redisResourceModel{
		redisModel:   fullRedisModel(),
		WaitForReady: types.BoolValue(false),
		WaitTimeout:  types.StringValue("10m"),
	}
	prior.ID = types.StringValue("tenant-root/cache")
	prior.Ready = types.BoolValue(true)
	prior.ChartVersion = types.StringValue("1.0.0")
	prior.UID = types.StringValue("uid-1")

	return prior
}

func withoutRedisSpec(model *redisResourceModel) {
	withoutComputedValues(redisSchema(), &model.redisSpec)
	withTypedNullsIn(context.Background(), redisSchema(), &model.redisModel)
}

// withoutRedisSpecValues is the stored object's configuration after every
// computed generated spec attribute is removed from it.
func withoutRedisSpecValues(prior *redisResourceModel) *redisResourceModel {
	config := *prior
	config.ID, config.UID, config.ChartVersion = types.StringNull(), types.StringNull(), types.StringNull()
	config.Ready = types.BoolNull()
	withoutRedisSpec(&config)

	return &config
}

func TestRedisRemovedValuesPlanNoChange(t *testing.T) {
	t.Parallel()

	prior := storedRedis()

	plan, replace := planUpdateReplacing(t, "cozystack_redis", redisSchema(), prior, withoutRedisSpecValues(prior))
	if want := modelRaw(context.Background(), t, redisSchema(), prior); !plan.Raw.Equal(want) {
		t.Errorf("planned %v, want the stored object %v", plan.Raw, want)
	}

	if len(replace) > 0 {
		t.Errorf("replacement planned for %v", replace)
	}
}

func TestRedisUpdateWritesTheLiveSpec(t *testing.T) {
	t.Parallel()

	unchanged := func(*redisResourceModel) {}
	otherChange := func(config *redisResourceModel) { config.WaitTimeout = types.StringValue("20m") }
	for name, tt := range map[string]struct {
		prior, config func(*redisResourceModel)
		want          func(spec map[string]any)
	}{
		"the configuration leaves everything out":     {unchanged, otherChange, func(map[string]any) {}},
		"state lacks the spec, the configuration too": {withoutRedisSpec, otherChange, func(map[string]any) {}},
		"the configuration drops cpu from resources": {
			unchanged,
			func(config *redisResourceModel) {
				config.Resources = storedBlockWithout(redisSchema(), storedRedis().Resources, "resources", "cpu")
			},
			func(spec map[string]any) { delete(spec["resources"].(map[string]any), "cpu") },
		},
		"the configuration empties resources": {
			unchanged,
			func(config *redisResourceModel) {
				config.Resources = storedBlockWithout(redisSchema(), storedRedis().Resources, "resources", "cpu", "memory")
			},
			func(spec map[string]any) { spec["resources"] = map[string]any{} },
		},
		"the configuration leaves out the values without a default": {
			unchanged,
			func(config *redisResourceModel) {
				config.Maxmemory, config.MinReplicasToWrite, config.MinReplicasMaxLag = types.StringNull(), types.Int64Null(), types.Int64Null()
			},
			func(spec map[string]any) {
				delete(spec, "maxmemory")
				delete(spec, "minReplicasToWrite")
				delete(spec, "minReplicasMaxLag")
			},
		},
		"the configuration drops auth_clients from tls": {
			unchanged,
			func(config *redisResourceModel) { config.TLS = redisTLS(types.BoolValue(true), types.StringNull()) },
			func(spec map[string]any) { delete(spec["tls"].(map[string]any), "authClients") },
		},
		"the configuration drops resources_preset from sentinel": {
			unchanged,
			func(config *redisResourceModel) {
				config.Sentinel = storedBlockWithout(redisSchema(), storedRedis().Sentinel, "sentinel", "resources_preset")
			},
			func(spec map[string]any) { delete(spec["sentinel"].(map[string]any), "resourcesPreset") },
		},
		"the configuration drops cpu from the sentinel resources": {
			unchanged,
			func(config *redisResourceModel) {
				config.Sentinel = redisBlock("sentinel", map[string]attr.Value{
					"resources_preset": types.StringValue("t1.micro"),
					"resources":        schemaBlock(redisSchema(), map[string]attr.Value{"memory": types.StringValue("64Mi")}, "sentinel", "resources"),
				})
			},
			func(spec map[string]any) {
				delete(spec["sentinel"].(map[string]any)["resources"].(map[string]any), "cpu")
			},
		},
		"the configuration empties sentinel": {
			unchanged,
			func(config *redisResourceModel) { config.Sentinel = redisBlock("sentinel", nil) },
			func(spec map[string]any) { spec["sentinel"] = map[string]any{} },
		},
		"the configuration returns the Redis affinity to the default": {
			unchanged,
			func(config *redisResourceModel) {
				config.Affinity = redisBlock("affinity", map[string]attr.Value{"redis": jsontypes.NewNormalizedValue(`{}`)})
			},
			func(spec map[string]any) { spec["affinity"].(map[string]any)["redis"] = map[string]any{} },
		},
		"the configuration changes the values that have a default": {
			unchanged,
			func(config *redisResourceModel) {
				config.AuthEnabled, config.External, config.Snapshots = types.BoolValue(true), types.BoolValue(false), types.BoolValue(true)
				config.MaxmemoryPolicy, config.ResourcesPreset = types.StringValue("volatile-ttl"), types.StringValue("t1.large")
				config.Version, config.Size, config.Replicas = types.StringValue("v8"), types.StringValue("30Gi"), types.Int64Value(1)
			},
			func(spec map[string]any) {
				spec["authEnabled"], spec["external"], spec["version"], spec["size"], spec["replicas"] = true, false, "v8", "30Gi", int64(1)
				spec["snapshots"], spec["maxmemoryPolicy"], spec["resourcesPreset"] = true, "volatile-ttl", "t1.large"
			},
		},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			ctx := context.Background()
			res := client.RedisResource()
			api := applicationClient(res, "cache", fullRedisSpec())
			h := newKindServer(t, "cozystack_redis", redisSchema(), api,
				newAppResource[redisResourceModel, *redisResourceModel](res, "redis", redisSchema))

			prior := storedRedis()
			private := recordedConfiguration(t, redisSchema(), prior)
			config := withoutRedisSpecValues(prior)

			tt.prior(prior)
			tt.config(config)

			priorRaw, configRaw := modelRaw(ctx, t, h.schema, prior), modelRaw(ctx, t, h.schema, config)

			applied, state := h.apply(h.writing(priorRaw), configRaw, h.plan("plan", priorRaw, configRaw, private))
			h.failOn("apply", applied.Diagnostics)

			again, err := h.plan("plan again", state, configRaw, applied.Private).PlannedState.Unmarshal(h.objectType)
			if err != nil {
				t.Fatal(err)
			}

			if !again.Equal(state) {
				t.Errorf("the plan after the update changes %v to %v", state, again)
			}

			got, err := api.Get(ctx, res, "tenant-root", "cache")
			if err != nil {
				t.Fatal(err)
			}

			want := fullRedisSpec()
			tt.want(want)

			if !reflect.DeepEqual(got.Spec, want) {
				t.Errorf("spec after update = %v, want %v", got.Spec, want)
			}
		})
	}
}

func TestRedisStorageClassReplaces(t *testing.T) {
	t.Parallel()

	for name, tt := range map[string]struct {
		configured types.String
		replaces   bool
	}{
		"another class": {types.StringValue("local"), true},
		"empty":         {types.StringValue(""), true},
		"the same":      {types.StringValue("replicated"), false},
		"left out":      {types.StringNull(), false},
	} {
		prior := storedRedis()
		config := withoutRedisSpecValues(prior)
		config.StorageClass = tt.configured

		if _, replace := planUpdateReplacing(t, "cozystack_redis", redisSchema(), prior, config); (len(replace) > 0) != tt.replaces {
			t.Errorf("%s: replacement planned for %v, want %v", name, replace, tt.replaces)
		}
	}
}

// The server stores an empty tls block on an instance that never set one.
func TestRedisStoredEmptyTLSPlansNoChange(t *testing.T) {
	t.Parallel()

	prior := storedRedis()
	prior.TLS = redisBlock("tls", nil)

	plan := planUpdate(t, "cozystack_redis", redisSchema(), prior, withoutRedisSpecValues(prior))
	if want := modelRaw(context.Background(), t, redisSchema(), prior); !plan.Raw.Equal(want) {
		t.Errorf("planned %v, want the stored object %v", plan.Raw, want)
	}
}

func TestRedisRemovedLimitsAreShownInThePlan(t *testing.T) {
	t.Parallel()

	prior := storedRedis()
	config := withoutRedisSpecValues(prior)
	config.Maxmemory, config.MinReplicasToWrite, config.MinReplicasMaxLag = types.StringNull(), types.Int64Null(), types.Int64Null()

	var planned redisResourceModel
	if diags := planUpdate(t, "cozystack_redis", redisSchema(), prior, config).Get(context.Background(), &planned); diags.HasError() {
		t.Fatalf("plan.Get: %v", diags)
	}

	if !planned.Maxmemory.IsNull() || !planned.MinReplicasToWrite.IsNull() || !planned.MinReplicasMaxLag.IsNull() {
		t.Errorf("planned maxmemory %v, min_replicas_to_write %v, min_replicas_max_lag %v, want them null",
			planned.Maxmemory, planned.MinReplicasToWrite, planned.MinReplicasMaxLag)
	}
}

func TestRedisTLSRequiresEnabled(t *testing.T) {
	t.Parallel()

	ctx := context.Background()
	schema := redisSchema()

	attribute, ok := schema.Attributes[specTLS].(rschema.SingleNestedAttribute)
	if !ok {
		t.Fatal("tls is not a single nested attribute")
	}

	for name, tt := range map[string]struct {
		tls     types.Object
		refused bool
	}{
		"enabled set":     {redisTLS(types.BoolValue(false), types.StringNull()), false},
		"enabled missing": {redisTLS(types.BoolNull(), types.StringValue("yes")), true},
		"empty":           {redisBlock("tls", nil), true},
		"enabled unknown": {redisTLS(types.BoolUnknown(), types.StringNull()), false},
		"left out":        {types.ObjectNull(redisBlock("tls", nil).AttributeTypes(ctx)), false},
	} {
		config := withoutRedisSpecValues(storedRedis())
		config.TLS = tt.tls

		req := validator.ObjectRequest{
			Path:           path.Root(specTLS),
			PathExpression: path.MatchRoot(specTLS),
			ConfigValue:    tt.tls,
			Config:         tfsdk.Config{Schema: schema, Raw: modelRaw(ctx, t, schema, config)},
		}
		resp := &validator.ObjectResponse{}

		for _, check := range attribute.Validators {
			check.ValidateObject(ctx, req, resp)
		}

		if resp.Diagnostics.HasError() != tt.refused {
			t.Errorf("%s: %v, want refused %v", name, resp.Diagnostics, tt.refused)
		}
	}
}

func TestRedisClearedSentinelResourcesDropEveryValue(t *testing.T) {
	t.Parallel()

	ctx := context.Background()
	schema := redisSchema()
	prior := storedRedis()

	recorded := *prior
	recorded.Sentinel = redisBlock("sentinel", map[string]attr.Value{
		"resources": schemaBlock(schema, map[string]attr.Value{"cpu": types.StringValue("100m")}, "sentinel", "resources"),
	})

	config := withoutRedisSpecValues(prior)
	config.Sentinel = redisBlock("sentinel", nil)

	res := client.RedisResource()
	api := applicationClient(res, "cache", fullRedisSpec())
	h := newKindServer(t, "cozystack_redis", schema, api, newAppResource[redisResourceModel, *redisResourceModel](res, "redis", redisSchema))

	priorRaw, configRaw := modelRaw(ctx, t, h.schema, prior), modelRaw(ctx, t, h.schema, config)
	applied, _ := h.apply(priorRaw, configRaw, h.plan("plan", priorRaw, configRaw, recordedConfiguration(t, schema, &recorded)))
	h.failOn("apply", applied.Diagnostics)

	got, err := api.Get(ctx, res, "tenant-root", "cache")
	if err != nil {
		t.Fatal(err)
	}

	want := map[string]any{"resourcesPreset": "t1.micro"}
	if !reflect.DeepEqual(got.Spec["sentinel"], want) {
		t.Errorf("sentinel after the update = %v, want %v", got.Spec["sentinel"], want)
	}
}
