package provider

import (
	"context"

	"github.com/cozystack/terraform-provider-cozystack/internal/client"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/types"
)

type tenantModel struct {
	tenantSpec

	ID              types.String `tfsdk:"id"`
	Name            types.String `tfsdk:"name"`
	Namespace       types.String `tfsdk:"namespace"`
	StatusNamespace types.String `tfsdk:"status_namespace"`
	Ready           types.Bool   `tfsdk:"ready"`
	Version         types.String `tfsdk:"version"`
	UID             types.String `tfsdk:"uid"`
}

type tenantResourceModel struct {
	tenantModel

	WaitForReady types.Bool   `tfsdk:"wait_for_ready"`
	WaitTimeout  types.String `tfsdk:"wait_timeout"`
}

func (m *tenantResourceModel) waitConfig() (types.Bool, types.String) {
	return m.WaitForReady, m.WaitTimeout
}

func (m *tenantModel) identity() (string, string) {
	return m.Namespace.ValueString(), m.Name.ValueString()
}

func (m *tenantModel) expand(ctx context.Context) (*client.Application, diag.Diagnostics) {
	spec, diags := m.expandSpec(ctx)
	if diags.HasError() {
		return nil, diags
	}

	return &client.Application{
		Name:      m.Name.ValueString(),
		Namespace: m.Namespace.ValueString(),
		Spec:      spec,
	}, diags
}

func (m *tenantModel) flatten(tenant *client.Application) diag.Diagnostics {
	diags := m.flattenSpec(context.Background(), tenant.Spec)

	m.ID = types.StringValue(tenant.Namespace + "/" + tenant.Name)
	m.Name = types.StringValue(tenant.Name)
	m.Namespace = types.StringValue(tenant.Namespace)
	m.StatusNamespace = types.StringValue(rawStatusString(tenant.Status.Raw, "namespace"))
	m.Ready = types.BoolValue(tenant.Status.Ready)
	m.Version = types.StringValue(tenant.Status.Version)
	m.UID = types.StringValue(tenant.UID)

	return diags
}
