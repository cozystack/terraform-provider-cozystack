package provider

import (
	"context"
	"reflect"
	"testing"

	"github.com/cozystack/cozystack/api/apps/v1alpha1/kafka"
	"github.com/cozystack/terraform-provider-cozystack/internal/client"
	"github.com/hashicorp/terraform-plugin-framework-jsontypes/jsontypes"
	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/path"
	rschema "github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-go/tftypes"
)

func kafkaBlock(values map[string]attr.Value, names ...string) types.Object {
	return schemaBlock(kafkaSchema(), values, names...)
}

func kafkaUsers(names ...string) types.Map {
	entries := map[string]map[string]attr.Value{}
	for _, name := range names {
		entries[name] = nil
	}

	return schemaEntries(kafkaSchema(), "users", entries)
}

func kafkaTopic(name string, partitions, replicas int64) map[string]attr.Value {
	return map[string]attr.Value{
		"name": types.StringValue(name), "partitions": types.Int64Value(partitions), "replicas": types.Int64Value(replicas),
	}
}

func kafkaTopics(topics ...map[string]attr.Value) types.List {
	return schemaObjects(kafkaSchema(), "topics", topics...)
}

func fullKafkaModel() kafkaModel {
	str, number := types.StringValue, types.Int64Value

	events, payments := kafkaTopic("events", 3, 2), kafkaTopic("payments", 6, 1)
	events["config"] = jsontypes.NewNormalizedValue(`{"cleanup.policy":"compact","min.insync.replicas":2}`)
	payments["config"] = jsontypes.NewNormalizedValue(`{}`)

	return kafkaModel{
		Name:            str("queue"),
		Namespace:       str("tenant-root"),
		SchedulingClass: str("gpu-west"),
		kafkaSpec: kafkaSpec{
			External: types.BoolValue(true),
			Kafka: kafkaBlock(map[string]attr.Value{
				"controller_storage_size": str("7Gi"),
				"replicas":                number(5),
				"resources":               kafkaBlock(map[string]attr.Value{"cpu": str("500m"), "memory": str("512Mi")}, "kafka", "resources"),
				"resources_preset":        str("t1.medium"),
				"size":                    str("20Gi"),
				"storage_class":           str("local"),
			}, "kafka"),
			TLS:     kafkaBlock(map[string]attr.Value{"enabled": types.BoolValue(false)}, "tls"),
			Topics:  kafkaTopics(events, payments),
			Users:   kafkaUsers("app", "analytics"),
			Version: str("v4.2"),
		},
	}
}

func fullKafkaSpec() map[string]any {
	return map[string]any{
		"external": true,
		"kafka": map[string]any{
			"controllerStorageSize": "7Gi",
			"replicas":              int64(5),
			"resources":             map[string]any{"cpu": "500m", "memory": "512Mi"},
			"resourcesPreset":       "t1.medium",
			"size":                  "20Gi",
			"storageClass":          "local",
		},
		"tls": map[string]any{"enabled": false},
		"topics": []any{
			map[string]any{
				"name": "events", "partitions": int64(3), "replicas": int64(2),
				"config": map[string]any{"cleanup.policy": "compact", "min.insync.replicas": int64(2)},
			},
			map[string]any{"name": "payments", "partitions": int64(6), "replicas": int64(1), "config": map[string]any{}},
		},
		"users":           map[string]any{"app": map[string]any{}, "analytics": map[string]any{}},
		"version":         "v4.2",
		"schedulingClass": "gpu-west",
	}
}

func TestKafkaExpand(t *testing.T) {
	t.Parallel()

	model := fullKafkaModel()

	got, diags := model.expand(context.Background())
	if diags.HasError() {
		t.Fatalf("expand diagnostics: %v", diags)
	}

	if want := fullKafkaSpec(); !reflect.DeepEqual(got.Spec, want) {
		t.Errorf("spec = %#v, want %#v", got.Spec, want)
	}
}

func TestKafkaFlatten_RoundTrip(t *testing.T) {
	t.Parallel()

	var model kafkaModel

	app := &client.Application{Name: "queue", Namespace: "tenant-root", Spec: fullKafkaSpec()}
	if diags := model.flatten(app); diags.HasError() {
		t.Fatalf("flatten diagnostics: %v", diags)
	}

	want := fullKafkaModel()
	if !reflect.DeepEqual(model.kafkaSpec, want.kafkaSpec) || !model.SchedulingClass.Equal(want.SchedulingClass) {
		t.Errorf("model = %v, want %v", model, want)
	}
}

func TestKafkaFlattenReportsAValueOfAnotherType(t *testing.T) {
	t.Parallel()

	var model kafkaModel

	if diags := model.flatten(&client.Application{Spec: map[string]any{"topics": "events"}}); !diags.HasError() {
		t.Error("no error for topics that are not a list")
	}
}

func TestKafkaFlattenReadsAbsentValuesAsNull(t *testing.T) {
	t.Parallel()

	var model kafkaModel

	app := &client.Application{Spec: map[string]any{
		"tls":    map[string]any{},
		"topics": []any{map[string]any{"name": "events", "partitions": int64(3), "replicas": int64(2)}},
		"users":  map[string]any{},
	}}
	if diags := model.flatten(app); diags.HasError() {
		t.Fatalf("flatten diagnostics: %v", diags)
	}

	if want := kafkaTopics(kafkaTopic("events", 3, 2)); !model.Topics.Equal(want) {
		t.Errorf("topics = %v, want %v", model.Topics, want)
	}

	if !model.TLS.Equal(kafkaBlock(nil, "tls")) || !model.Users.Equal(kafkaUsers()) || !model.Version.IsNull() {
		t.Errorf("tls = %v, users = %v and version = %v, want an object with a null flag, an empty map and null", model.TLS, model.Users, model.Version)
	}
}

func TestKafkaExpandKeysMatchConfigSpec(t *testing.T) {
	t.Parallel()

	model := fullKafkaModel()

	got, diags := model.expand(context.Background())
	if diags.HasError() {
		t.Fatalf("expand diagnostics: %v", diags)
	}

	assertManagedKeys(t, got.Spec, client.KafkaResource())
	assertSpecCoverage(t, got.Spec, kafka.ConfigSpec{})
	assertSpecCoverage(t, nestedSpec(t, got.Spec, "users", "app"), kafka.User{})

	topics, _ := got.Spec["topics"].([]any)
	topic, _ := topics[0].(map[string]any)
	assertSpecCoverage(t, topic, kafka.Topic{})
}

func TestKafkaModelFitsBothSchemas(t *testing.T) {
	t.Parallel()

	ctx := context.Background()
	model := fullKafkaModel()

	dataSource := kafkaDataSourceSchema()
	dataSourceState := tfsdk.State{Schema: dataSource, Raw: tftypes.NewValue(dataSource.Type().TerraformType(ctx), nil)}

	if diags := dataSourceState.Set(ctx, &model); diags.HasError() {
		t.Fatalf("data source state.Set: %v", diags)
	}

	resource := kafkaSchema()
	resourceState := tfsdk.State{Schema: resource, Raw: tftypes.NewValue(resource.Type().TerraformType(ctx), nil)}

	if diags := resourceState.Set(ctx, &kafkaResourceModel{kafkaModel: model}); diags.HasError() {
		t.Fatalf("resource state.Set: %v", diags)
	}
}

func storedKafka() *kafkaResourceModel {
	prior := &kafkaResourceModel{
		kafkaModel:   fullKafkaModel(),
		WaitForReady: types.BoolValue(false),
		WaitTimeout:  types.StringValue("10m"),
	}
	prior.ID = types.StringValue("tenant-root/queue")
	prior.Ready = types.BoolValue(true)
	prior.ChartVersion = types.StringValue("1.0.0")
	prior.UID = types.StringValue("uid-1")

	return prior
}

func withoutKafkaSpec(model *kafkaResourceModel) {
	withoutComputedValues(kafkaSchema(), &model.kafkaSpec)
	withTypedNullsIn(context.Background(), kafkaSchema(), &model.kafkaModel)
}

// withoutKafkaSpecValues is the stored object's configuration after every
// computed generated spec attribute but the users is removed from it.
func withoutKafkaSpecValues(prior *kafkaResourceModel) *kafkaResourceModel {
	config := *prior
	config.ID, config.UID, config.ChartVersion = types.StringNull(), types.StringNull(), types.StringNull()
	config.Ready = types.BoolNull()
	withoutKafkaSpec(&config)
	config.Users = prior.Users

	return &config
}

func TestKafkaRemovedValuesPlanNoChange(t *testing.T) {
	t.Parallel()

	prior := storedKafka()

	plan, replace := planUpdateReplacing(t, "cozystack_kafka", kafkaSchema(), prior, withoutKafkaSpecValues(prior))
	if want := modelRaw(context.Background(), t, kafkaSchema(), prior); !plan.Raw.Equal(want) {
		t.Errorf("planned %v, want the stored object %v", plan.Raw, want)
	}

	if len(replace) > 0 {
		t.Errorf("replacement planned for %v", replace)
	}
}

func TestKafkaUpdateWritesTheLiveSpec(t *testing.T) {
	t.Parallel()

	unchanged := func(*kafkaResourceModel) {}
	otherChange := func(config *kafkaResourceModel) { config.WaitTimeout = types.StringValue("20m") }
	topicOf := func(spec map[string]any, index int) map[string]any {
		return spec["topics"].([]any)[index].(map[string]any)
	}

	for name, tt := range map[string]struct {
		prior, config func(*kafkaResourceModel)
		unrecorded    bool
		want          func(spec map[string]any)
	}{
		"the configuration leaves everything out of an imported object": {unchanged, otherChange, true, func(map[string]any) {}},
		"the configuration leaves everything out":                       {unchanged, otherChange, false, func(map[string]any) {}},
		"state lacks the spec": {
			func(prior *kafkaResourceModel) {
				withoutKafkaSpec(prior)
				prior.Users = types.MapNull(prior.Users.ElementType(context.Background()))
			},
			func(config *kafkaResourceModel) {
				otherChange(config)
				config.Users = types.MapNull(config.Users.ElementType(context.Background()))
			}, true, func(map[string]any) {},
		},
		"state lacks the version and the controller storage, the configuration sets another value": {
			func(prior *kafkaResourceModel) {
				prior.Version = types.StringNull()
				prior.Kafka = storedBlockWithout(kafkaSchema(), prior.Kafka, "kafka", "controller_storage_size")
			},
			func(config *kafkaResourceModel) {
				config.Kafka = kafkaBlock(map[string]attr.Value{"replicas": types.Int64Value(7)}, "kafka")
			}, true,
			func(spec map[string]any) { spec["kafka"].(map[string]any)["replicas"] = int64(7) },
		},
		"the configuration empties the resources and the tls block": {
			unchanged,
			func(config *kafkaResourceModel) {
				config.Kafka = kafkaBlock(map[string]attr.Value{"resources": kafkaBlock(nil, "kafka", "resources")}, "kafka")
				config.TLS = kafkaBlock(nil, "tls")
			}, false,
			func(spec map[string]any) {
				spec["kafka"].(map[string]any)["resources"] = map[string]any{}
				spec["tls"] = map[string]any{}
			},
		},
		"the configuration empties the resources and leaves out the topic settings": {
			unchanged,
			func(config *kafkaResourceModel) {
				config.Kafka = kafkaBlock(map[string]attr.Value{"resources": kafkaBlock(nil, "kafka", "resources")}, "kafka")
				config.Topics = kafkaTopics(kafkaTopic("events", 3, 2), kafkaTopic("payments", 6, 1))
			}, false,
			func(spec map[string]any) { spec["kafka"].(map[string]any)["resources"] = map[string]any{} },
		},
		"the configuration replaces the resources with a preset": {
			unchanged,
			func(config *kafkaResourceModel) {
				config.Kafka = kafkaBlock(map[string]attr.Value{"resources_preset": types.StringValue("t1.large")}, "kafka")
			}, false,
			func(spec map[string]any) { spec["kafka"].(map[string]any)["resourcesPreset"] = "t1.large" },
		},
		"the configuration empties the blocks of an imported object": {
			unchanged,
			func(config *kafkaResourceModel) {
				otherChange(config)
				config.Kafka = kafkaBlock(map[string]attr.Value{"resources": kafkaBlock(nil, "kafka", "resources")}, "kafka")
				config.TLS = kafkaBlock(nil, "tls")
			}, true, func(map[string]any) {},
		},
		"the configuration reorders the topics, changes one and leaves out their settings": {
			unchanged,
			func(config *kafkaResourceModel) {
				config.Topics = kafkaTopics(kafkaTopic("payments", 6, 1), kafkaTopic("events", 9, 2))
			},
			true,
			func(spec map[string]any) {
				events, payments := topicOf(spec, 0), topicOf(spec, 1)
				events["partitions"] = int64(9)
				delete(events, "config")
				delete(payments, "config")
				spec["topics"] = []any{payments, events}
			},
		},
		"the configuration drops one topic and changes the settings of the other": {
			unchanged,
			func(config *kafkaResourceModel) {
				events := kafkaTopic("events", 3, 2)
				events["config"] = jsontypes.NewNormalizedValue(`{"retention.ms":604800000}`)
				config.Topics = kafkaTopics(events)
			}, true,
			func(spec map[string]any) {
				topicOf(spec, 0)["config"] = map[string]any{"retention.ms": int64(604800000)}
				spec["topics"] = spec["topics"].([]any)[:1]
			},
		},
		"the configuration empties the topics": {
			unchanged, func(config *kafkaResourceModel) { config.Topics = kafkaTopics() }, true,
			func(spec map[string]any) { spec["topics"] = []any{} },
		},
		"the configuration adds one user and drops another": {
			unchanged, func(config *kafkaResourceModel) { config.Users = kafkaUsers("app", "billing") }, true,
			func(spec map[string]any) {
				spec["users"] = map[string]any{"app": map[string]any{}, "billing": map[string]any{}}
			},
		},
		"the configuration closes the external listener": {
			unchanged, func(config *kafkaResourceModel) { config.External = types.BoolValue(false) }, true,
			func(spec map[string]any) { spec["external"] = false },
		},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			ctx := context.Background()
			res := client.KafkaResource()

			api := applicationClient(res, "queue", fullKafkaSpec())
			h := newKindServer(t, "cozystack_kafka", kafkaSchema(), api,
				newAppResource[kafkaResourceModel, *kafkaResourceModel](res, "kafka", kafkaSchema))

			prior := storedKafka()
			config := withoutKafkaSpecValues(prior)

			var private []byte
			if !tt.unrecorded {
				private = recordedConfiguration(t, kafkaSchema(), prior)
			}

			tt.prior(prior)
			tt.config(config)

			priorRaw, configRaw := modelRaw(ctx, t, h.schema, prior), modelRaw(ctx, t, h.schema, config)

			applied, state := h.apply(h.writing(priorRaw), configRaw, h.plan("plan", priorRaw, configRaw, private))
			h.failOn("apply", applied.Diagnostics)

			got, err := api.Get(ctx, res, "tenant-root", "queue")
			if err != nil {
				t.Fatal(err)
			}

			want := fullKafkaSpec()
			tt.want(want)

			if !reflect.DeepEqual(got.Spec, want) {
				t.Errorf("spec after update = %v, want %v", got.Spec, want)
			}

			// Users left out over a state without them are planned for removal next.
			if config.Users.IsNull() {
				return
			}

			again, err := h.plan("plan again", state, configRaw, applied.Private).PlannedState.Unmarshal(h.objectType)
			if err != nil {
				t.Fatal(err)
			}

			if !again.Equal(state) {
				t.Errorf("the plan after the update changes %v to %v", state, again)
			}
		})
	}
}

func TestKafkaStorageClassReplaces(t *testing.T) {
	t.Parallel()

	for name, tt := range map[string]struct {
		configured types.String
		replaces   bool
	}{
		"another class": {types.StringValue("replicated"), true},
		"empty":         {types.StringValue(""), true},
		"the same":      {types.StringValue("local"), false},
		"left out":      {types.StringNull(), false},
	} {
		prior := storedKafka()
		config := withoutKafkaSpecValues(prior)
		config.Kafka = kafkaBlock(map[string]attr.Value{"storage_class": tt.configured}, "kafka")

		if _, replace := planUpdateReplacing(t, "cozystack_kafka", kafkaSchema(), prior, config); (len(replace) > 0) != tt.replaces {
			t.Errorf("%s: replacement planned for %v, want %v", name, replace, tt.replaces)
		}
	}
}

// The chart refuses to render a user name outside its pattern, so such a name
// fails at plan time rather than leaving the release failed after apply.
func TestKafkaUsersNameValidator(t *testing.T) {
	t.Parallel()

	ctx := context.Background()

	attribute, ok := kafkaSchema().Attributes["users"].(rschema.MapNestedAttribute)
	if !ok {
		t.Fatalf("users is not a map nested attribute")
	}

	for name, wantError := range map[string]bool{
		"app": false, "a": false, "app-2": false, "0app": false,
		"App": true, "-app": true, "app-": true, "my.app": true, "my_app": true,
	} {
		failed := false

		for _, check := range attribute.Validators {
			response := &validator.MapResponse{}
			check.ValidateMap(ctx, validator.MapRequest{
				Path:        path.Root("users"),
				ConfigValue: kafkaUsers(name),
			}, response)

			if response.Diagnostics.HasError() {
				failed = true
			}
		}

		if failed != wantError {
			t.Errorf("user name %q rejected = %v, want %v", name, failed, wantError)
		}
	}
}
