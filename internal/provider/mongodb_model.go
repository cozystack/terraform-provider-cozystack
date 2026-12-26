package provider

import (
	"context"

	"github.com/cozystack/terraform-provider-cozystack/internal/client"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-framework/types"
)

// mongodbModel maps the cozystack_mongodb schema to Go types.
type mongodbModel struct {
	mongodbSpec

	ID           types.String `tfsdk:"id"`
	Name         types.String `tfsdk:"name"`
	Namespace    types.String `tfsdk:"namespace"`
	Ready        types.Bool   `tfsdk:"ready"`
	ChartVersion types.String `tfsdk:"chart_version"`
	UID          types.String `tfsdk:"uid"`

	SchedulingClass types.String `tfsdk:"scheduling_class"`
}

// mongodbResourceModel is the resource model with wait behaviour.
type mongodbResourceModel struct {
	mongodbModel

	WaitForReady types.Bool   `tfsdk:"wait_for_ready"`
	WaitTimeout  types.String `tfsdk:"wait_timeout"`
}

func (m *mongodbResourceModel) waitConfig() (types.Bool, types.String) {
	return m.WaitForReady, m.WaitTimeout
}

func (m *mongodbModel) identity() (string, string) {
	return m.Namespace.ValueString(), m.Name.ValueString()
}

func (m *mongodbModel) expand(ctx context.Context) (*client.Application, diag.Diagnostics) {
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

func (m *mongodbModel) flatten(app *client.Application) diag.Diagnostics {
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

// validatePlan refuses a configured backup block that turns on the system
// bucket without the backup agents, as the chart does.
func (m *mongodbModel) validatePlan(ctx context.Context, config tfsdk.Config, _ tfsdk.State) diag.Diagnostics {
	var configured types.Object

	block := path.Root(specBackup)

	diags := config.GetAttribute(ctx, block, &configured)
	if diags.HasError() || configured.IsNull() {
		return diags
	}

	enabled, _ := plannedOrConfigured(m.Backup, configured, attrEnabled).(types.Bool)
	systemBucket, _ := plannedOrConfigured(m.Backup, configured, attrUseSystemBucket).(types.Bool)

	if systemBucket.ValueBool() && !enabled.IsUnknown() && !enabled.ValueBool() {
		diags.AddAttributeError(block.AtName(attrEnabled), "Conflicting MongoDB backup configuration",
			"backup.use_system_bucket = true needs backup.enabled = true: the backup agents run only then. "+
				"Set enabled = true, or use_system_bucket = false.")
	}

	return diags
}
