package provider

import (
	"context"
	"reflect"
	"testing"

	"github.com/cozystack/cozystack/api/apps/v1alpha1/kafka"
	"github.com/cozystack/terraform-provider-cozystack/internal/client"
	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/path"
	rschema "github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
)

func kafkaUsers(names ...string) types.Map {
	elements := make(map[string]attr.Value, len(names))
	for _, name := range names {
		elements[name] = types.ObjectValueMust(kafkaUserObjectType(), map[string]attr.Value{})
	}

	return types.MapValueMust(types.ObjectType{AttrTypes: kafkaUserObjectType()}, elements)
}

func fullKafkaModel() kafkaModel {
	topic := types.ObjectValueMust(kafkaTopicObjectType(), map[string]attr.Value{
		"name":       types.StringValue("events"),
		"partitions": types.Int64Value(3),
		"replicas":   types.Int64Value(2),
	})

	broker := kafkaBrokerDefault("10Gi").Attributes()
	broker["resources"] = resourcesBlock()

	return kafkaModel{
		Name:      types.StringValue("queue"),
		Namespace: types.StringValue("tenant-root"),
		External:  types.BoolValue(false),
		TLS:       tlsBlock(true),
		Topics:    types.ListValueMust(types.ObjectType{AttrTypes: kafkaTopicObjectType()}, []attr.Value{topic}),
		Kafka:     types.ObjectValueMust(kafkaBrokerObjectType(), broker),
		Users:     kafkaUsers("app"),

		SchedulingClass: types.StringValue("gpu-west"),
	}
}

// TestKafkaExpand_TopicsAndBrokers guards a topic explicitly because slices stop
// recursive ConfigSpec traversal; only the unexposed topic config is omitted.
func TestKafkaExpand_TopicsAndBrokers(t *testing.T) {
	t.Parallel()

	model := fullKafkaModel()

	got, diags := model.expand(context.Background())
	if diags.HasError() {
		t.Fatalf("expand diagnostics: %v", diags)
	}

	topics, _ := got.Spec["topics"].([]any)
	if len(topics) != 1 {
		t.Fatalf("topics = %v, want one element", topics)
	}

	topic, _ := topics[0].(map[string]any)
	if topic["name"] != "events" || topic["partitions"] != int64(3) {
		t.Errorf("topic = %v, want {name:events, partitions:3}", topic)
	}
	assertSpecCoverage(t, topic, kafka.Topic{}, "config")

	kafkaSpec, _ := got.Spec["kafka"].(map[string]any)
	if kafkaSpec["size"] != "10Gi" {
		t.Errorf("kafka.size = %v, want 10Gi", kafkaSpec["size"])
	}
}

func TestKafkaFlatten_RoundTrip(t *testing.T) {
	t.Parallel()

	app := &client.Application{
		Name:      "queue",
		Namespace: "tenant-root",
		Spec: map[string]any{
			"external": true,
			"topics":   []any{map[string]any{"name": "events", "partitions": int64(3), "replicas": int64(2)}},
			"kafka": map[string]any{
				"replicas": int64(3), "resourcesPreset": "c1.small", "size": "10Gi", "storageClass": "", "resources": map[string]any{},
			},
		},
		Status: client.ApplicationStatus{Version: "1.0.0", Ready: true},
	}

	var model kafkaModel

	if diags := model.flatten(app); diags.HasError() {
		t.Fatalf("flatten diagnostics: %v", diags)
	}

	if !model.External.ValueBool() {
		t.Errorf("external = false, want true")
	}

	if len(model.Topics.Elements()) != 1 {
		t.Errorf("topics = %v, want one element", model.Topics.Elements())
	}

	kafkaAttrs := model.Kafka.Attributes()
	if kafkaAttrs["size"].(types.String).ValueString() != "10Gi" {
		t.Errorf("kafka.size = %v, want 10Gi", kafkaAttrs["size"])
	}
}

// TestKafkaExpandKeysMatchConfigSpec populates broker resources for nested
// coverage; version and controller storage remain unmodelled.
func TestKafkaExpandKeysMatchConfigSpec(t *testing.T) {
	t.Parallel()

	model := fullKafkaModel()

	got, diags := model.expand(context.Background())
	if diags.HasError() {
		t.Fatalf("expand diagnostics: %v", diags)
	}

	assertManagedKeys(t, got.Spec, client.KafkaResource())
	assertSpecCoverage(t, got.Spec, kafka.ConfigSpec{}, "version", "kafka.controllerStorageSize")
	assertSpecCoverage(t, nestedSpec(t, got.Spec, "users", "app"), kafka.User{})
}

func TestKafkaExpand_Users(t *testing.T) {
	t.Parallel()

	userType := types.ObjectType{AttrTypes: kafkaUserObjectType()}

	tests := []struct {
		name  string
		users types.Map
		want  any
	}{
		{name: "null leaves the key to the server", users: types.MapNull(userType), want: nil},
		{name: "unknown leaves the key to the server", users: types.MapUnknown(userType), want: nil},
		{name: "explicit empty map is written", users: kafkaUsers(), want: map[string]any{}},
		{
			name:  "each user is an empty object",
			users: kafkaUsers("app", "analytics"),
			want:  map[string]any{"app": map[string]any{}, "analytics": map[string]any{}},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			model := fullKafkaModel()
			model.Users = tt.users

			got := expandSpec(t, &model)

			value, present := got["users"]

			switch {
			case tt.want == nil && present:
				t.Errorf("spec.users = %v, want the key left out", value)
			case tt.want != nil && !reflect.DeepEqual(value, tt.want):
				t.Errorf("spec.users = %#v, want %#v", value, tt.want)
			}
		})
	}
}

// The server fills the `users: {}` schema default on every read, so the empty
// map must survive as an empty map: flattening it to null breaks an explicit
// `users = {}` with an inconsistent result after apply.
func TestKafkaFlatten_Users(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name string
		spec map[string]any
		want types.Map
	}{
		{name: "absent key is null", spec: map[string]any{}, want: types.MapNull(types.ObjectType{AttrTypes: kafkaUserObjectType()})},
		{name: "schema default is an empty map", spec: map[string]any{"users": map[string]any{}}, want: kafkaUsers()},
		{
			name: "declared users are kept",
			spec: map[string]any{"users": map[string]any{"app": map[string]any{}, "analytics": map[string]any{}}},
			want: kafkaUsers("app", "analytics"),
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			var model kafkaModel

			flattenSpec(t, &model, tt.spec)

			if !model.Users.Equal(tt.want) {
				t.Errorf("users = %v, want %v", model.Users, tt.want)
			}
		})
	}
}

// plannedKafkaUsers replays the framework's plan for `users`: a configured value
// is kept, an unconfigured one is unknown, and the plan modifiers run last.
func plannedKafkaUsers(ctx context.Context, t *testing.T, stateValue, configValue types.Map) types.Map {
	t.Helper()

	attribute, ok := kafkaSchema().Attributes["users"].(rschema.MapNestedAttribute)
	if !ok {
		t.Fatalf("users is not a map nested attribute")
	}

	if !attribute.Optional || !attribute.Computed || attribute.Default != nil {
		t.Fatalf("users must be Optional and Computed without a provider default")
	}

	planValue := configValue
	if configValue.IsNull() {
		planValue = types.MapUnknown(configValue.ElementType(ctx))
	}

	request := planmodifier.MapRequest{StateValue: stateValue, PlanValue: planValue, ConfigValue: configValue}
	response := &planmodifier.MapResponse{PlanValue: planValue}

	for _, modifier := range attribute.PlanModifiers {
		modifier.PlanModifyMap(ctx, request, response)
	}

	return response.PlanValue
}

// An unconfigured users map must carry the users the instance already has
// instead of falling back to the empty server default.
func TestKafkaUsersPlannedIntoSpec(t *testing.T) {
	t.Parallel()

	userType := types.ObjectType{AttrTypes: kafkaUserObjectType()}

	tests := []struct {
		name        string
		stateValue  types.Map
		configValue types.Map
		want        any
	}{
		{
			name:        "unset users without a prior value are left to the server",
			stateValue:  types.MapNull(userType),
			configValue: types.MapNull(userType),
			want:        nil,
		},
		{
			name:        "unset users keep the users the instance has",
			stateValue:  kafkaUsers("app"),
			configValue: types.MapNull(userType),
			want:        map[string]any{"app": map[string]any{}},
		},
		{
			name:        "explicit empty map removes every user",
			stateValue:  kafkaUsers("app"),
			configValue: kafkaUsers(),
			want:        map[string]any{},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			ctx := context.Background()

			model := fullKafkaModel()
			model.Users = plannedKafkaUsers(ctx, t, tt.stateValue, tt.configValue)

			got := expandSpec(t, &model)

			value, present := got["users"]

			switch {
			case tt.want == nil && present:
				t.Errorf("spec.users = %v, want the key left out", value)
			case tt.want != nil && !reflect.DeepEqual(value, tt.want):
				t.Errorf("spec.users = %#v, want %#v", value, tt.want)
			}
		})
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
