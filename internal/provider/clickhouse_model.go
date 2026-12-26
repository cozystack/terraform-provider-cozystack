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

// clickhouseModel maps the cozystack_clickhouse schema to Go types.
type clickhouseModel struct {
	clickhouseSpec

	ID           types.String `tfsdk:"id"`
	Name         types.String `tfsdk:"name"`
	Namespace    types.String `tfsdk:"namespace"`
	Ready        types.Bool   `tfsdk:"ready"`
	ChartVersion types.String `tfsdk:"chart_version"`
	UID          types.String `tfsdk:"uid"`

	SchedulingClass types.String `tfsdk:"scheduling_class"`
}

type clickhouseResourceModel struct {
	clickhouseModel

	WaitForReady types.Bool   `tfsdk:"wait_for_ready"`
	WaitTimeout  types.String `tfsdk:"wait_timeout"`
}

func (m *clickhouseResourceModel) waitConfig() (types.Bool, types.String) {
	return m.WaitForReady, m.WaitTimeout
}

func (m *clickhouseModel) identity() (string, string) {
	return m.Namespace.ValueString(), m.Name.ValueString()
}

var _ planValidator = (*clickhouseResourceModel)(nil)

const (
	attrS3PathOverride = "s3_path_override"
	attrResticPassword = "restic_password"
)

// backupPlaceholders returns the API defaults of the restic backup settings of
// an application that name no real bucket or credential.
func backupPlaceholders(application string) map[string]string {
	return map[string]string{
		attrResticPassword: "<password>",
		"s3_access_key":    "<your-access-key>",
		"s3_bucket":        "s3.example.org/" + application + "-backups",
		"s3_secret_key":    "<your-secret-key>",
	}
}

// validatePlan refuses planned backup settings that the chart refuses or that
// would back up with placeholders. A configuration without a backup block
// passes, whatever the stored block holds.
func (m *clickhouseModel) validatePlan(ctx context.Context, config tfsdk.Config, _ tfsdk.State) diag.Diagnostics {
	var configured types.Object

	block := path.Root(specBackup)

	diags := config.GetAttribute(ctx, block, &configured)
	if diags.HasError() || configured.IsNull() {
		return diags
	}

	value := func(name string, below ...string) attr.Value {
		return plannedOrConfigured(m.Backup, configured, name, below...)
	}

	enabled, _ := value(attrEnabled).(types.Bool)
	systemBucket, _ := value(attrUseSystemBucket).(types.Bool)

	switch {
	case !enabled.ValueBool() || systemBucket.IsUnknown():
	case !systemBucket.ValueBool():
		for _, name := range missingClickhouseBackupSettings(value) {
			diags.AddAttributeError(block.AtName(name), "Missing ClickHouse backup setting",
				"backup.enabled = true without backup.use_system_bucket = true needs backup."+name+", which is unset, "+
					"empty or the placeholder that Cozystack defaults to. Set it, or set use_system_bucket = true. "+
					"If the object already holds it, refresh the state.")
		}
	case knownText(value(attrS3PathOverride)):
		diags.AddAttributeError(block.AtName(attrS3PathOverride), "Conflicting ClickHouse backup configuration",
			"The chart refuses backup.s3_path_override together with backup.use_system_bucket = true. "+
				"Set s3_path_override = \"\", or use_system_bucket = false.")
	}

	return diags
}

// missingClickhouseBackupSettings names the settings that backups to a
// per-release bucket read and that hold no usable value. The backup sidecar
// reads them unless a Secret is named; the CronJob of a schedule reads them
// always, and the restic password with them. A schedule not known yet demands
// nothing. The region, for the sidecar, and the cleanup strategy, for the
// CronJob, have usable API defaults, so only an empty one counts.
func missingClickhouseBackupSettings(value func(name string, below ...string) attr.Value) []string {
	scheduled, secretNamed := knownText(value("schedule")), !unsetText(value("s3_credentials_secret", attrName))
	if !scheduled && secretNamed {
		return nil
	}

	needed := []string{"s3_access_key", "s3_bucket", "s3_secret_key"}
	if scheduled {
		needed = append(needed, attrResticPassword)
	}

	placeholders := backupPlaceholders("clickhouse")

	var missing []string

	for _, name := range needed {
		if setting := value(name); unsetText(setting) || setting.Equal(types.StringValue(placeholders[name])) {
			missing = append(missing, name)
		}
	}

	for name, needed := range map[string]bool{"cleanup_strategy": scheduled, "s3_region": !secretNamed} {
		if setting := value(name); needed && setting != nil && setting.Equal(types.StringValue("")) {
			missing = append(missing, name)
		}
	}

	return missing
}

// knownText reports whether value is a known text that is not empty.
func knownText(value attr.Value) bool {
	return !unsetText(value) && !value.IsUnknown()
}

// unsetText reports whether value is null or an empty string; an unknown value
// counts as set.
func unsetText(value attr.Value) bool {
	return value == nil || value.IsNull() || value.Equal(types.StringValue(""))
}

// plannedOrConfigured returns the planned value of the attribute at name, or at
// the path below it, and the configured one where the plan does not know it:
// null if the server fills it in, unknown if the configuration does not know it
// yet.
func plannedOrConfigured(planned, configured types.Object, name string, below ...string) attr.Value {
	value, fallback := planned.Attributes()[name], configured.Attributes()[name]
	if value == nil || value.IsUnknown() {
		value = fallback
	}

	if len(below) == 0 || value == nil || value.IsUnknown() {
		return value
	}

	block, _ := value.(types.Object)
	configuredBlock, _ := fallback.(types.Object)

	return plannedOrConfigured(block, configuredBlock, below[0], below[1:]...)
}

func (m *clickhouseModel) expand(ctx context.Context) (*client.Application, diag.Diagnostics) {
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

func (m *clickhouseModel) flatten(app *client.Application) diag.Diagnostics {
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
