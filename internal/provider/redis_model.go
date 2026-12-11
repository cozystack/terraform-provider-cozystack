package provider

import (
	"context"

	"github.com/cozystack/terraform-provider-cozystack/internal/client"
	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/types"
)

// redisModel maps the cozystack_redis schema to Go types. The spec attributes
// mirror the json tags of the pinned redis.ConfigSpec one-to-one.
type redisModel struct {
	ID              types.String `tfsdk:"id"`
	Name            types.String `tfsdk:"name"`
	Namespace       types.String `tfsdk:"namespace"`
	Replicas        types.Int64  `tfsdk:"replicas"`
	Size            types.String `tfsdk:"size"`
	StorageClass    types.String `tfsdk:"storage_class"`
	External        types.Bool   `tfsdk:"external"`
	Version         types.String `tfsdk:"version"`
	AuthEnabled     types.Bool   `tfsdk:"auth_enabled"`
	ResourcesPreset types.String `tfsdk:"resources_preset"`
	Resources       types.Object `tfsdk:"resources"`
	TLS             types.Object `tfsdk:"tls"`
	Ready           types.Bool   `tfsdk:"ready"`
	ChartVersion    types.String `tfsdk:"chart_version"`
	UID             types.String `tfsdk:"uid"`

	SchedulingClass types.String `tfsdk:"scheduling_class"`
}

const (
	attrAuthClients = "auth_clients"
	specAuthClients = "authClients"
)

// redisTLSObjectType differs from the shared tls block: Redis adds authClients.
func redisTLSObjectType() map[string]attr.Type {
	return map[string]attr.Type{attrEnabled: types.BoolType, attrAuthClients: types.StringType}
}

// identity returns the redis instance's namespace and name.
func (m *redisModel) identity() (string, string) {
	return m.Namespace.ValueString(), m.Name.ValueString()
}

// expand converts the Terraform model into a client.Application ready to send.
func (m *redisModel) expand(ctx context.Context) (*client.Application, diag.Diagnostics) {
	var diags diag.Diagnostics

	resources, rDiags := expandResources(ctx, m.Resources)
	diags.Append(rDiags...)

	if diags.HasError() {
		return nil, diags
	}

	spec := map[string]any{
		attrReplicas:        m.Replicas.ValueInt64(),
		attrSize:            m.Size.ValueString(),
		specStorageClass:    m.StorageClass.ValueString(),
		attrExternal:        m.External.ValueBool(),
		attrVersion:         m.Version.ValueString(),
		specAuthEnabled:     m.AuthEnabled.ValueBool(),
		specResourcesPreset: m.ResourcesPreset.ValueString(),
		attrResources:       resources,
	}

	setOptionalString(spec, specSchedulingClass, m.SchedulingClass)
	setRedisTLS(spec, m.TLS)

	return &client.Application{
		Name:      m.Name.ValueString(),
		Namespace: m.Namespace.ValueString(),
		Spec:      spec,
	}, diags
}

// flatten populates the Terraform model from the server view of a redis.
func (m *redisModel) flatten(app *client.Application) diag.Diagnostics {
	var diags diag.Diagnostics

	m.ID = types.StringValue(app.Namespace + "/" + app.Name)
	m.Name = types.StringValue(app.Name)
	m.Namespace = types.StringValue(app.Namespace)
	m.SchedulingClass = specNonEmptyStringOrNull(app.Spec, specSchedulingClass)
	m.Replicas = types.Int64Value(specInt64(app.Spec, attrReplicas))
	m.Size = types.StringValue(specQuantity(app.Spec, attrSize))
	m.StorageClass = types.StringValue(specString(app.Spec, specStorageClass))
	m.External = types.BoolValue(specBool(app.Spec, attrExternal))
	m.Version = types.StringValue(specString(app.Spec, attrVersion))
	m.AuthEnabled = types.BoolValue(specBool(app.Spec, specAuthEnabled))
	m.ResourcesPreset = types.StringValue(specString(app.Spec, specResourcesPreset))

	resources, rDiags := flattenResources(app.Spec[attrResources])
	diags.Append(rDiags...)

	m.Resources = resources
	m.TLS = flattenRedisTLS(app.Spec[specTLS])

	m.Ready = types.BoolValue(app.Status.Ready)
	m.ChartVersion = types.StringValue(app.Status.Version)
	m.UID = types.StringValue(app.UID)

	return diags
}

// setRedisTLS writes the set fields of the tls block. A null or unknown block
// leaves the key out; a block with no field set writes an empty object.
func setRedisTLS(spec map[string]any, value types.Object) {
	if value.IsNull() || value.IsUnknown() {
		return
	}

	tls := map[string]any{}

	if enabled, ok := value.Attributes()[attrEnabled].(types.Bool); ok && !enabled.IsNull() && !enabled.IsUnknown() {
		tls[attrEnabled] = enabled.ValueBool()
	}

	if authClients, ok := value.Attributes()[attrAuthClients].(types.String); ok {
		setOptionalString(tls, specAuthClients, authClients)
	}

	spec[specTLS] = tls
}

// flattenRedisTLS reads the empty block the schema default produces as an empty
// object rather than null, unlike flattenTLS.
func flattenRedisTLS(raw any) types.Object {
	block, ok := raw.(map[string]any)
	if !ok {
		return types.ObjectNull(redisTLSObjectType())
	}

	enabled := types.BoolNull()
	if flag, ok := block[attrEnabled].(bool); ok {
		enabled = types.BoolValue(flag)
	}

	return types.ObjectValueMust(redisTLSObjectType(), map[string]attr.Value{
		attrEnabled:     enabled,
		attrAuthClients: specStringOrNull(block, specAuthClients),
	})
}
