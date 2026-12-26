package provider

import (
	"context"

	"github.com/cozystack/terraform-provider-cozystack/internal/client"
	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-framework/types"
)

// mariadbModel maps the cozystack_mariadb schema to Go types.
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

// validatePlan checks the configured backup, and the roles of the planned
// databases against the planned users. The values stored in an object that is
// replaced do not count: the new one starts without.
func (m *mariadbModel) validatePlan(ctx context.Context, config tfsdk.Config, state tfsdk.State) diag.Diagnostics {
	var (
		diags  diag.Diagnostics
		backup types.Object
	)

	diags.Append(config.GetAttribute(ctx, path.Root(specBackup), &backup)...)

	databases, plannedBackup := m.Databases, m.Backup
	if replacesStored(ctx, config, state, m.Name, m.Namespace, m.StorageClass, &diags) {
		diags.Append(config.GetAttribute(ctx, path.Root("databases"), &databases)...)

		plannedBackup = backup
	}

	for _, name := range missingMariadbBackupSettings(plannedBackup, backup) {
		diags.AddAttributeError(path.Root(specBackup).AtName(name), "Missing MariaDB backup setting",
			"backup.enabled = true needs backup."+name+", which is unset, empty or the placeholder that Cozystack defaults to. "+
				"Set it, or set enabled = false. If the object already holds it, refresh the state.")
	}

	// The server always has the root user.
	diags.Append(checkRoles(ctx, state, "databases", databases, m.Users, "root")...)

	return diags
}

// missingMariadbBackupSettings names the settings that the chart needs with
// backup.enabled = true and that hold no usable value. The cleanup strategy and
// the schedule have usable API defaults, so only an empty one counts. A
// configuration without a backup block passes, whatever the stored one holds.
func missingMariadbBackupSettings(planned, configured types.Object) []string {
	value := func(name string) attr.Value { return plannedOrConfigured(planned, configured, name) }

	if enabled, _ := value(attrEnabled).(types.Bool); configured.IsNull() || !enabled.ValueBool() {
		return nil
	}

	var missing []string

	for name, placeholder := range backupPlaceholders("mariadb") {
		if setting := value(name); unsetText(setting) || setting.Equal(types.StringValue(placeholder)) {
			missing = append(missing, name)
		}
	}

	for _, name := range []string{"cleanup_strategy", "schedule"} {
		if setting := value(name); setting != nil && setting.Equal(types.StringValue("")) {
			missing = append(missing, name)
		}
	}

	return missing
}
