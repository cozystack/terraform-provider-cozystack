package provider

import (
	"context"

	"github.com/cozystack/terraform-provider-cozystack/internal/client"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-framework/types"
)

// mariadbModel maps the cozystack_mariadb schema to Go types. The deprecated
// inline `backup` block is not managed (use the BackupClass flow).
type mariadbModel struct {
	mariadbSpec

	ID           types.String `tfsdk:"id"`
	Name         types.String `tfsdk:"name"`
	Namespace    types.String `tfsdk:"namespace"`
	Ready        types.Bool   `tfsdk:"ready"`
	ChartVersion types.String `tfsdk:"chart_version"`
	UID          types.String `tfsdk:"uid"`

	SchedulingClass types.String `tfsdk:"scheduling_class"`
}

// mariadbResourceModel is the resource model with wait behaviour.
type mariadbResourceModel struct {
	mariadbModel

	WaitForReady types.Bool   `tfsdk:"wait_for_ready"`
	WaitTimeout  types.String `tfsdk:"wait_timeout"`
}

func (m *mariadbResourceModel) waitConfig() (types.Bool, types.String) {
	return m.WaitForReady, m.WaitTimeout
}

func (m *mariadbModel) identity() (string, string) {
	return m.Namespace.ValueString(), m.Name.ValueString()
}

func (m *mariadbModel) expand(ctx context.Context) (*client.Application, diag.Diagnostics) {
	spec, diags := m.expandSpec(ctx)
	if diags.HasError() {
		return nil, diags
	}

	setOptionalString(spec, specSchedulingClass, m.SchedulingClass)

	return &client.Application{
		Name:      m.Name.ValueString(),
		Namespace: m.Namespace.ValueString(),
		Spec:      spec,
	}, diags
}

func (m *mariadbModel) flatten(app *client.Application) diag.Diagnostics {
	diags := m.flattenSpec(context.Background(), app.Spec)

	m.ID = types.StringValue(app.Namespace + "/" + app.Name)
	m.Name = types.StringValue(app.Name)
	m.Namespace = types.StringValue(app.Namespace)
	m.SchedulingClass = specNonEmptyStringOrNull(app.Spec, specSchedulingClass)
	m.Ready = types.BoolValue(app.Status.Ready)
	m.ChartVersion = types.StringValue(app.Status.Version)
	m.UID = types.StringValue(app.UID)

	return diags
}

// validatePlan checks the roles of the planned databases against the planned
// users. The roles stored in an object that is replaced do not count: the new
// one starts without.
func (m *mariadbModel) validatePlan(ctx context.Context, config tfsdk.Config, state tfsdk.State) diag.Diagnostics {
	var diags diag.Diagnostics

	databases := m.Databases
	if replacesStored(ctx, config, state, m.Name, m.Namespace, m.StorageClass, &diags) {
		diags.Append(config.GetAttribute(ctx, path.Root("databases"), &databases)...)
	}

	// The server always has the root user.
	diags.Append(checkRoles(ctx, state, "databases", databases, m.Users, "root")...)

	return diags
}
