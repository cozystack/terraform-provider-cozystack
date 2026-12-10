package provider

import (
	"context"

	"github.com/cozystack/terraform-provider-cozystack/internal/client"
	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/types"
)

const specManagementWhitelist = "managementWhitelist"

// harborModel maps the cozystack_harbor schema to Go types.
type harborModel struct {
	ID           types.String `tfsdk:"id"`
	Name         types.String `tfsdk:"name"`
	Namespace    types.String `tfsdk:"namespace"`
	Host         types.String `tfsdk:"host"`
	StorageClass types.String `tfsdk:"storage_class"`

	ManagementWhitelist types.List   `tfsdk:"management_whitelist"`
	Nginx               types.Object `tfsdk:"nginx"`
	Portal              types.Object `tfsdk:"portal"`
	Core                types.Object `tfsdk:"core"`
	Registry            types.Object `tfsdk:"registry"`

	Ready        types.Bool   `tfsdk:"ready"`
	ChartVersion types.String `tfsdk:"chart_version"`
	UID          types.String `tfsdk:"uid"`

	SchedulingClass types.String `tfsdk:"scheduling_class"`
}

type harborResourceModel struct {
	harborModel

	WaitForReady types.Bool   `tfsdk:"wait_for_ready"`
	WaitTimeout  types.String `tfsdk:"wait_timeout"`
}

func (m *harborResourceModel) waitConfig() (types.Bool, types.String) {
	return m.WaitForReady, m.WaitTimeout
}

// components maps each modelled component block, keyed by its spec key, which
// is also its attribute name.
func (m *harborModel) components() map[string]*types.Object {
	return map[string]*types.Object{"nginx": &m.Nginx, "portal": &m.Portal, "core": &m.Core, "registry": &m.Registry}
}

func harborComponentObjectType() map[string]attr.Type {
	return map[string]attr.Type{attrReplicas: types.Int64Type}
}

func (m *harborModel) identity() (string, string) {
	return m.Namespace.ValueString(), m.Name.ValueString()
}

func (m *harborModel) expand(ctx context.Context) (*client.Application, diag.Diagnostics) {
	var diags diag.Diagnostics

	spec := map[string]any{
		specStorageClass: m.StorageClass.ValueString(),
	}

	// An empty host is the API default, from which the chart derives the
	// hostname, so it is left out like an unset one.
	if host := m.Host.ValueString(); host != "" {
		spec[attrHost] = host
	}

	setOptionalString(spec, specSchedulingClass, m.SchedulingClass)
	diags.Append(setOptionalStringList(ctx, spec, specManagementWhitelist, m.ManagementWhitelist)...)

	for key, block := range m.components() {
		replicas, ok := block.Attributes()[attrReplicas].(types.Int64)
		if ok && !replicas.IsNull() && !replicas.IsUnknown() {
			spec[key] = map[string]any{attrReplicas: replicas.ValueInt64()}
		}
	}

	return &client.Application{
		Name:      m.Name.ValueString(),
		Namespace: m.Namespace.ValueString(),
		Spec:      spec,
	}, diags
}

func (m *harborModel) flatten(app *client.Application) diag.Diagnostics {
	var diags diag.Diagnostics

	m.ID = types.StringValue(app.Namespace + "/" + app.Name)
	m.Name = types.StringValue(app.Name)
	m.Namespace = types.StringValue(app.Namespace)
	m.SchedulingClass = specNonEmptyStringOrNull(app.Spec, specSchedulingClass)
	m.Host = types.StringValue(specString(app.Spec, attrHost))
	m.StorageClass = types.StringValue(specString(app.Spec, specStorageClass))
	m.ManagementWhitelist = specStringListOrNull(app.Spec[specManagementWhitelist])

	for key, block := range m.components() {
		*block = flattenHarborComponent(app.Spec[key])
	}

	m.Ready = types.BoolValue(app.Status.Ready)
	m.ChartVersion = types.StringValue(app.Status.Version)
	m.UID = types.StringValue(app.UID)

	return diags
}

func flattenHarborComponent(raw any) types.Object {
	block, ok := raw.(map[string]any)
	if !ok {
		return types.ObjectNull(harborComponentObjectType())
	}

	replicas := types.Int64Null()
	if block[attrReplicas] != nil {
		replicas = types.Int64Value(specInt64(block, attrReplicas))
	}

	return types.ObjectValueMust(harborComponentObjectType(), map[string]attr.Value{attrReplicas: replicas})
}
