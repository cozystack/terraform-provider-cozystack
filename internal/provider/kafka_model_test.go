package provider

import (
	"context"
	"testing"

	"github.com/cozystack/cozystack/api/apps/v1alpha1/kafka"
	"github.com/cozystack/terraform-provider-cozystack/internal/client"
	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/types"
)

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

	assertSpecCoverage(t, got.Spec, kafka.ConfigSpec{}, "version", "kafka.controllerStorageSize",
		"users",
	)
}
