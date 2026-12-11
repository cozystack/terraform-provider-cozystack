package provider

import (
	"context"
	"maps"

	"github.com/cozystack/terraform-provider-cozystack/internal/client"
	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/types"
)

// mariadbModel maps the cozystack_mariadb schema to Go types. The deprecated
// inline `backup` block is intentionally not managed (use the BackupClass flow).
type mariadbModel struct {
	ID              types.String `tfsdk:"id"`
	Name            types.String `tfsdk:"name"`
	Namespace       types.String `tfsdk:"namespace"`
	Replicas        types.Int64  `tfsdk:"replicas"`
	Resources       types.Object `tfsdk:"resources"`
	ResourcesPreset types.String `tfsdk:"resources_preset"`
	Size            types.String `tfsdk:"size"`
	StorageClass    types.String `tfsdk:"storage_class"`
	External        types.Bool   `tfsdk:"external"`
	Version         types.String `tfsdk:"version"`
	Users           types.Map    `tfsdk:"users"`
	Databases       types.Map    `tfsdk:"databases"`
	Ready           types.Bool   `tfsdk:"ready"`
	ChartVersion    types.String `tfsdk:"chart_version"`
	UID             types.String `tfsdk:"uid"`

	SchedulingClass types.String `tfsdk:"scheduling_class"`

	TLS types.Object `tfsdk:"tls"`
}

const attrIssuer = "issuer"

func mariadbTLSObjectType() map[string]attr.Type {
	return map[string]attr.Type{attrIssuer: types.StringType, attrRequired: types.BoolType}
}

type mariadbResourceModel struct {
	mariadbModel

	WaitForReady types.Bool   `tfsdk:"wait_for_ready"`
	WaitTimeout  types.String `tfsdk:"wait_timeout"`
}

func (m *mariadbResourceModel) waitConfig() (types.Bool, types.String) {
	return m.WaitForReady, m.WaitTimeout
}

// flatten keeps tls.required out of a new instance's state when the plan left
// it null. The apiserver fills a new object's spec from the installation's
// application defaults before storing it, completing a tls block the request
// sends, and Terraform rejects an apply whose result differs from a planned
// value. Only create leaves id unknown; the next refresh reads the stored flag,
// and the plan shows it as the removal that the next update would make.
func (m *mariadbResourceModel) flatten(app *client.Application) diag.Diagnostics {
	created, planned := m.ID.IsUnknown(), m.TLS

	diags := m.mariadbModel.flatten(app)

	if !created || planned.IsNull() || planned.IsUnknown() || m.TLS.IsNull() {
		return diags
	}

	if required, _ := planned.Attributes()[attrRequired].(types.Bool); required.IsNull() {
		fields := maps.Clone(m.TLS.Attributes())
		fields[attrRequired] = required
		m.TLS = types.ObjectValueMust(mariadbTLSObjectType(), fields)
	}

	return diags
}

func (m *mariadbModel) identity() (string, string) {
	return m.Namespace.ValueString(), m.Name.ValueString()
}

func mariadbUserObjectType() map[string]attr.Type {
	return map[string]attr.Type{
		"max_user_connections": types.Int64Type,
	}
}

type mariadbUserData struct {
	MaxUserConnections types.Int64 `tfsdk:"max_user_connections"`
}

func expandMariadbUsers(ctx context.Context, value types.Map) (map[string]any, diag.Diagnostics) {
	var diags diag.Diagnostics

	out := map[string]any{}

	if value.IsNull() || value.IsUnknown() {
		return out, diags
	}

	elements := map[string]mariadbUserData{}
	diags.Append(value.ElementsAs(ctx, &elements, false)...)

	if diags.HasError() {
		return out, diags
	}

	for name, user := range elements {
		out[name] = map[string]any{"maxUserConnections": user.MaxUserConnections.ValueInt64()}
	}

	return out, diags
}

func flattenMariadbUsers(raw any) (types.Map, diag.Diagnostics) {
	return flattenObjectMap(raw, mariadbUserObjectType(), func(user map[string]any) map[string]attr.Value {
		return map[string]attr.Value{
			"max_user_connections": types.Int64Value(anyToInt64(user["maxUserConnections"])),
		}
	})
}

func anyToInt64(value any) int64 {
	switch v := value.(type) {
	case int64:
		return v
	case int:
		return int64(v)
	case float64:
		return int64(v)
	default:
		return 0
	}
}

func (m *mariadbModel) expand(ctx context.Context) (*client.Application, diag.Diagnostics) {
	var diags diag.Diagnostics

	resources, rDiags := expandResources(ctx, m.Resources)
	diags.Append(rDiags...)

	users, uDiags := expandMariadbUsers(ctx, m.Users)
	diags.Append(uDiags...)

	databases, dDiags := expandRolesMap(ctx, m.Databases)
	diags.Append(dDiags...)

	if diags.HasError() {
		return nil, diags
	}

	spec := map[string]any{
		attrReplicas:        m.Replicas.ValueInt64(),
		attrResources:       resources,
		specResourcesPreset: m.ResourcesPreset.ValueString(),
		attrSize:            m.Size.ValueString(),
		specStorageClass:    m.StorageClass.ValueString(),
		attrExternal:        m.External.ValueBool(),
		attrVersion:         m.Version.ValueString(),
		"users":             users,
		"databases":         databases,
	}

	setOptionalString(spec, specSchedulingClass, m.SchedulingClass)
	setMariadbTLS(spec, m.TLS)

	return &client.Application{
		Name:      m.Name.ValueString(),
		Namespace: m.Namespace.ValueString(),
		Spec:      spec,
	}, diags
}

func (m *mariadbModel) flatten(app *client.Application) diag.Diagnostics {
	var diags diag.Diagnostics

	m.ID = types.StringValue(app.Namespace + "/" + app.Name)
	m.Name = types.StringValue(app.Name)
	m.Namespace = types.StringValue(app.Namespace)
	m.SchedulingClass = specNonEmptyStringOrNull(app.Spec, specSchedulingClass)
	m.Replicas = types.Int64Value(specInt64(app.Spec, attrReplicas))
	m.ResourcesPreset = types.StringValue(specString(app.Spec, specResourcesPreset))
	m.Size = types.StringValue(specString(app.Spec, attrSize))
	m.StorageClass = types.StringValue(specString(app.Spec, specStorageClass))
	m.External = types.BoolValue(specBool(app.Spec, attrExternal))
	m.Version = types.StringValue(specString(app.Spec, attrVersion))

	resources, rDiags := flattenResources(app.Spec[attrResources])
	diags.Append(rDiags...)

	m.Resources = resources

	users, uDiags := flattenMariadbUsers(app.Spec["users"])
	diags.Append(uDiags...)

	m.Users = users

	databases, dDiags := flattenRolesMap(app.Spec["databases"])
	diags.Append(dDiags...)

	m.Databases = databases
	m.TLS = flattenMariadbTLS(app.Spec[specTLS])

	m.Ready = types.BoolValue(app.Status.Ready)
	m.ChartVersion = types.StringValue(app.Status.Version)
	m.UID = types.StringValue(app.UID)

	return diags
}

// setMariadbTLS writes the set fields of the tls block, leaving the key out
// when none is set.
func setMariadbTLS(spec map[string]any, value types.Object) {
	if value.IsNull() || value.IsUnknown() {
		return
	}

	tls := map[string]any{}

	if issuer, ok := value.Attributes()[attrIssuer].(types.String); ok {
		setOptionalString(tls, attrIssuer, issuer)
	}

	if required, ok := value.Attributes()[attrRequired].(types.Bool); ok && !required.IsNull() && !required.IsUnknown() {
		tls[attrRequired] = required.ValueBool()
	}

	if len(tls) > 0 {
		spec[specTLS] = tls
	}
}

func flattenMariadbTLS(raw any) types.Object {
	block, ok := raw.(map[string]any)
	if !ok {
		return types.ObjectNull(mariadbTLSObjectType())
	}

	required := types.BoolNull()
	if flag, ok := block[attrRequired].(bool); ok {
		required = types.BoolValue(flag)
	}

	return types.ObjectValueMust(mariadbTLSObjectType(), map[string]attr.Value{
		attrIssuer:   specStringOrNull(block, attrIssuer),
		attrRequired: required,
	})
}
