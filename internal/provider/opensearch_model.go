package provider

import (
	"context"

	"github.com/cozystack/terraform-provider-cozystack/internal/client"
	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/types"
)

// opensearchModel maps the cozystack_opensearch schema to Go types. The
// nodeRoles and dashboards blocks are not managed.
type opensearchModel struct {
	ID                   types.String `tfsdk:"id"`
	Name                 types.String `tfsdk:"name"`
	Namespace            types.String `tfsdk:"namespace"`
	Replicas             types.Int64  `tfsdk:"replicas"`
	Resources            types.Object `tfsdk:"resources"`
	ResourcesPreset      types.String `tfsdk:"resources_preset"`
	Size                 types.String `tfsdk:"size"`
	StorageClass         types.String `tfsdk:"storage_class"`
	External             types.Bool   `tfsdk:"external"`
	TopologySpreadPolicy types.String `tfsdk:"topology_spread_policy"`
	Version              types.String `tfsdk:"version"`
	Users                types.Map    `tfsdk:"users"`
	Ready                types.Bool   `tfsdk:"ready"`
	ChartVersion         types.String `tfsdk:"chart_version"`
	UID                  types.String `tfsdk:"uid"`

	SchedulingClass types.String `tfsdk:"scheduling_class"`

	TLS types.Object `tfsdk:"tls"`
}

const attrIssuer = "issuer"

func opensearchTLSObjectType() map[string]attr.Type {
	return map[string]attr.Type{attrIssuer: types.StringType}
}

type opensearchResourceModel struct {
	opensearchModel

	WaitForReady types.Bool   `tfsdk:"wait_for_ready"`
	WaitTimeout  types.String `tfsdk:"wait_timeout"`
}

func (m *opensearchResourceModel) waitConfig() (types.Bool, types.String) {
	return m.WaitForReady, m.WaitTimeout
}

func (m *opensearchModel) identity() (string, string) {
	return m.Namespace.ValueString(), m.Name.ValueString()
}

func opensearchUserObjectType() map[string]attr.Type {
	return map[string]attr.Type{
		"password": types.StringType,
		"roles":    types.ListType{ElemType: types.StringType},
	}
}

type opensearchUserData struct {
	Password types.String `tfsdk:"password"`
	Roles    []string     `tfsdk:"roles"`
}

func expandOpensearchUsers(ctx context.Context, value types.Map) (map[string]any, diag.Diagnostics) {
	var diags diag.Diagnostics

	out := map[string]any{}

	if value.IsNull() || value.IsUnknown() {
		return out, diags
	}

	elements := map[string]opensearchUserData{}
	diags.Append(value.ElementsAs(ctx, &elements, false)...)

	if diags.HasError() {
		return out, diags
	}

	for name, user := range elements {
		entry := map[string]any{}
		if password := user.Password.ValueString(); password != "" {
			entry["password"] = password
		}

		if len(user.Roles) > 0 {
			entry["roles"] = stringsToAny(user.Roles)
		}

		out[name] = entry
	}

	return out, diags
}

func flattenOpensearchUsers(raw any) (types.Map, diag.Diagnostics) {
	return flattenObjectMap(raw, opensearchUserObjectType(), func(user map[string]any) map[string]attr.Value {
		password, _ := user["password"].(string)

		return map[string]attr.Value{
			"password": types.StringValue(password),
			"roles":    stringListOrNull(user["roles"]),
		}
	})
}

func (m *opensearchModel) expand(ctx context.Context) (*client.Application, diag.Diagnostics) {
	var diags diag.Diagnostics

	resources, rDiags := expandResources(ctx, m.Resources)
	diags.Append(rDiags...)

	users, uDiags := expandOpensearchUsers(ctx, m.Users)
	diags.Append(uDiags...)

	if diags.HasError() {
		return nil, diags
	}

	spec := map[string]any{
		attrReplicas:           m.Replicas.ValueInt64(),
		attrResources:          resources,
		specResourcesPreset:    m.ResourcesPreset.ValueString(),
		attrSize:               m.Size.ValueString(),
		specStorageClass:       m.StorageClass.ValueString(),
		attrExternal:           m.External.ValueBool(),
		"topologySpreadPolicy": m.TopologySpreadPolicy.ValueString(),
		"users":                users,
	}

	setOptionalString(spec, specSchedulingClass, m.SchedulingClass)
	setOptionalString(spec, attrVersion, m.Version)

	if issuer, ok := optionalBlockString(m.TLS, attrIssuer); ok {
		spec[specTLS] = map[string]any{attrIssuer: issuer}
	}

	return &client.Application{
		Name:      m.Name.ValueString(),
		Namespace: m.Namespace.ValueString(),
		Spec:      spec,
	}, diags
}

func (m *opensearchModel) flatten(app *client.Application) diag.Diagnostics {
	var diags diag.Diagnostics

	m.ID = types.StringValue(app.Namespace + "/" + app.Name)
	m.Name = types.StringValue(app.Name)
	m.Namespace = types.StringValue(app.Namespace)
	m.SchedulingClass = specNonEmptyStringOrNull(app.Spec, specSchedulingClass)
	m.Replicas = types.Int64Value(specInt64(app.Spec, attrReplicas))
	m.ResourcesPreset = types.StringValue(specString(app.Spec, specResourcesPreset))
	m.Size = types.StringValue(specQuantity(app.Spec, attrSize))
	m.StorageClass = types.StringValue(specString(app.Spec, specStorageClass))
	m.External = types.BoolValue(specBool(app.Spec, attrExternal))
	m.TopologySpreadPolicy = types.StringValue(specString(app.Spec, "topologySpreadPolicy"))
	m.Version = specStringOrNull(app.Spec, attrVersion)

	resources, rDiags := flattenResources(app.Spec[attrResources])
	diags.Append(rDiags...)

	m.Resources = resources

	users, uDiags := flattenOpensearchUsers(app.Spec["users"])
	diags.Append(uDiags...)

	m.Users = users
	m.TLS = flattenOpensearchTLS(app.Spec[specTLS])

	m.Ready = types.BoolValue(app.Status.Ready)
	m.ChartVersion = types.StringValue(app.Status.Version)
	m.UID = types.StringValue(app.UID)

	return diags
}

// optionalBlockString reads a string field of a block, reporting whether both
// the block and the field are set.
func optionalBlockString(value types.Object, name string) (string, bool) {
	if value.IsNull() || value.IsUnknown() {
		return "", false
	}

	field, ok := value.Attributes()[name].(types.String)
	if !ok || field.IsNull() || field.IsUnknown() {
		return "", false
	}

	return field.ValueString(), true
}

// flattenOpensearchTLS reads the empty block the schema default produces as
// null, so an untouched instance does not drift.
func flattenOpensearchTLS(raw any) types.Object {
	block, _ := raw.(map[string]any)

	issuer, ok := block[attrIssuer].(string)
	if !ok {
		return types.ObjectNull(opensearchTLSObjectType())
	}

	return types.ObjectValueMust(opensearchTLSObjectType(), map[string]attr.Value{attrIssuer: types.StringValue(issuer)})
}
