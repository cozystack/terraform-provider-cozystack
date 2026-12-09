package provider

import (
	"context"

	"github.com/cozystack/terraform-provider-cozystack/internal/client"
	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-framework/types/basetypes"
)

// kafkaModel maps the cozystack_kafka schema to Go types. Per-topic opaque
// tuning (`config`) is not managed.
type kafkaModel struct {
	ID           types.String `tfsdk:"id"`
	Name         types.String `tfsdk:"name"`
	Namespace    types.String `tfsdk:"namespace"`
	External     types.Bool   `tfsdk:"external"`
	TLS          types.Object `tfsdk:"tls"`
	Users        types.Map    `tfsdk:"users"`
	Topics       types.List   `tfsdk:"topics"`
	Kafka        types.Object `tfsdk:"kafka"`
	Ready        types.Bool   `tfsdk:"ready"`
	ChartVersion types.String `tfsdk:"chart_version"`
	UID          types.String `tfsdk:"uid"`

	SchedulingClass types.String `tfsdk:"scheduling_class"`
}

type kafkaResourceModel struct {
	kafkaModel

	WaitForReady types.Bool   `tfsdk:"wait_for_ready"`
	WaitTimeout  types.String `tfsdk:"wait_timeout"`
}

func (m *kafkaResourceModel) waitConfig() (types.Bool, types.String) {
	return m.WaitForReady, m.WaitTimeout
}

func (m *kafkaModel) identity() (string, string) {
	return m.Namespace.ValueString(), m.Name.ValueString()
}

// kafkaUserObjectType is empty because a Kafka user carries no settings: its
// password is always generated.
func kafkaUserObjectType() map[string]attr.Type {
	return map[string]attr.Type{}
}

func kafkaTopicObjectType() map[string]attr.Type {
	return map[string]attr.Type{
		"name":       types.StringType,
		"partitions": types.Int64Type,
		"replicas":   types.Int64Type,
	}
}

func kafkaBrokerObjectType() map[string]attr.Type {
	return map[string]attr.Type{
		"replicas":         types.Int64Type,
		"resources":        types.ObjectType{AttrTypes: resourcesObjectType()},
		"resources_preset": types.StringType,
		"size":             types.StringType,
		"storage_class":    types.StringType,
	}
}

type kafkaTopicData struct {
	Name       types.String `tfsdk:"name"`
	Partitions types.Int64  `tfsdk:"partitions"`
	Replicas   types.Int64  `tfsdk:"replicas"`
}

type kafkaBrokerData struct {
	Replicas        types.Int64  `tfsdk:"replicas"`
	Resources       types.Object `tfsdk:"resources"`
	ResourcesPreset types.String `tfsdk:"resources_preset"`
	Size            types.String `tfsdk:"size"`
	StorageClass    types.String `tfsdk:"storage_class"`
}

func (m *kafkaModel) expand(ctx context.Context) (*client.Application, diag.Diagnostics) {
	var diags diag.Diagnostics

	topics, tDiags := expandObjectList(ctx, m.Topics, func(t kafkaTopicData) map[string]any {
		return map[string]any{
			"name":       t.Name.ValueString(),
			"partitions": t.Partitions.ValueInt64(),
			"replicas":   t.Replicas.ValueInt64(),
		}
	})
	diags.Append(tDiags...)

	kafka, kDiags := expandKafkaBroker(ctx, m.Kafka)
	diags.Append(kDiags...)

	if diags.HasError() {
		return nil, diags
	}

	spec := map[string]any{
		attrExternal: m.External.ValueBool(),
		"topics":     topics,
		"kafka":      kafka,
	}

	setOptionalTLS(spec, m.TLS)

	setOptionalString(spec, specSchedulingClass, m.SchedulingClass)

	if !m.Users.IsNull() && !m.Users.IsUnknown() {
		users := make(map[string]any, len(m.Users.Elements()))
		for name := range m.Users.Elements() {
			users[name] = map[string]any{}
		}

		spec["users"] = users
	}

	return &client.Application{
		Name:      m.Name.ValueString(),
		Namespace: m.Namespace.ValueString(),
		Spec:      spec,
	}, diags
}

func expandKafkaBroker(ctx context.Context, value types.Object) (map[string]any, diag.Diagnostics) {
	var diags diag.Diagnostics

	out := map[string]any{}

	if value.IsNull() || value.IsUnknown() {
		return out, diags
	}

	var data kafkaBrokerData

	diags.Append(value.As(ctx, &data, basetypes.ObjectAsOptions{})...)

	if diags.HasError() {
		return out, diags
	}

	resources, rDiags := expandResources(ctx, data.Resources)
	diags.Append(rDiags...)

	out["replicas"] = data.Replicas.ValueInt64()
	out["resources"] = resources
	out["resourcesPreset"] = data.ResourcesPreset.ValueString()
	out["size"] = data.Size.ValueString()
	out[specStorageClass] = data.StorageClass.ValueString()

	return out, diags
}

func (m *kafkaModel) flatten(app *client.Application) diag.Diagnostics {
	var diags diag.Diagnostics

	m.ID = types.StringValue(app.Namespace + "/" + app.Name)
	m.Name = types.StringValue(app.Name)
	m.Namespace = types.StringValue(app.Namespace)
	m.SchedulingClass = specNonEmptyStringOrNull(app.Spec, specSchedulingClass)
	m.External = types.BoolValue(specBool(app.Spec, attrExternal))
	m.TLS = flattenTLS(app.Spec[specTLS])
	m.Users = flattenKafkaUsers(app.Spec["users"])

	topics, tDiags := flattenObjectList(app.Spec["topics"], kafkaTopicObjectType(), func(topic map[string]any) map[string]attr.Value {
		name, _ := topic["name"].(string)

		return map[string]attr.Value{
			"name":       types.StringValue(name),
			"partitions": types.Int64Value(anyToInt64(topic["partitions"])),
			"replicas":   types.Int64Value(anyToInt64(topic["replicas"])),
		}
	})
	diags.Append(tDiags...)

	m.Topics = topics

	kafka, kDiags := flattenKafkaBroker(app.Spec["kafka"])
	diags.Append(kDiags...)

	m.Kafka = kafka

	m.Ready = types.BoolValue(app.Status.Ready)
	m.ChartVersion = types.StringValue(app.Status.Version)
	m.UID = types.StringValue(app.UID)

	return diags
}

// flattenKafkaUsers keeps an empty map distinct from an absent one, unlike
// flattenObjectMap: the server fills the empty schema default on every read.
func flattenKafkaUsers(raw any) types.Map {
	elementType := types.ObjectType{AttrTypes: kafkaUserObjectType()}

	items, ok := raw.(map[string]any)
	if !ok {
		return types.MapNull(elementType)
	}

	elements := make(map[string]attr.Value, len(items))
	for name := range items {
		elements[name] = types.ObjectValueMust(kafkaUserObjectType(), map[string]attr.Value{})
	}

	return types.MapValueMust(elementType, elements)
}

func flattenKafkaBroker(raw any) (types.Object, diag.Diagnostics) {
	var diags diag.Diagnostics

	broker, ok := raw.(map[string]any)
	if !ok {
		return types.ObjectNull(kafkaBrokerObjectType()), diags
	}

	resources, rDiags := flattenResources(broker["resources"])
	diags.Append(rDiags...)

	object, oDiags := types.ObjectValue(kafkaBrokerObjectType(), map[string]attr.Value{
		"replicas":         types.Int64Value(anyToInt64(broker["replicas"])),
		"resources":        resources,
		"resources_preset": types.StringValue(specString(broker, "resourcesPreset")),
		"size":             types.StringValue(specQuantity(broker, "size")),
		"storage_class":    types.StringValue(specString(broker, specStorageClass)),
	})
	diags.Append(oDiags...)

	return object, diags
}
