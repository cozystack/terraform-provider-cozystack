package provider

import (
	"context"
	"iter"
	"slices"
	"strings"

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

// validatePlan compares the names in the roles of the planned databases with
// the planned users. A name that the plan drops from users is an error, any
// other missing one a warning. The server always has the root user. The roles
// stored in an object that is replaced do not count: the new one starts without.
func (m *mariadbModel) validatePlan(ctx context.Context, config tfsdk.Config, state tfsdk.State) diag.Diagnostics {
	var diags diag.Diagnostics

	if m.Users.IsNull() || m.Users.IsUnknown() || m.dropsStoredDatabases(ctx, config, state, &diags) {
		return diags
	}

	stored := types.MapNull(m.Users.ElementType(ctx))
	if !state.Raw.IsNull() {
		diags.Append(state.GetAttribute(ctx, path.Root("users"), &stored)...)
	}

	users, before := m.Users.Elements(), stored.Elements()

	var removed, missing []string

	for database, name := range roleMembers(m.Databases) {
		_, planned := users[name]
		_, existed := before[name]

		switch entry := name + " (" + database + ")"; {
		case planned || name == "root":
		case existed:
			removed = append(removed, entry)
		default:
			missing = append(missing, entry)
		}
	}

	slices.Sort(removed)
	slices.Sort(missing)

	if len(removed) > 0 {
		diags.AddAttributeError(path.Root("databases"), "A removed user keeps a role",
			"The plan removes users whom the roles of databases still name: "+strings.Join(slices.Compact(removed), ", ")+". "+
				"Remove the names from the roles too. When the configuration leaves databases out, the stored roles stay, "+
				"so set databases without these names, or keep the users.")
	}

	if len(missing) > 0 {
		diags.AddAttributeWarning(path.Root("databases"), "A role names a user that users lacks",
			"The roles of databases name users without an entry in users: "+strings.Join(slices.Compact(missing), ", ")+". "+
				"Add the users or remove the names.")
	}

	return diags
}

// dropsStoredDatabases reports whether the plan replaces the object while the
// configuration leaves databases out.
func (m *mariadbModel) dropsStoredDatabases(ctx context.Context, config tfsdk.Config, state tfsdk.State, diags *diag.Diagnostics) bool {
	if state.Raw.IsNull() {
		return false
	}

	replaced := false

	for name, planned := range map[string]types.String{attrName: m.Name, attrNamespace: m.Namespace, attrStorageClass: m.StorageClass} {
		var stored types.String

		diags.Append(state.GetAttribute(ctx, path.Root(name), &stored)...)

		replaced = replaced || !planned.Equal(stored)
	}

	if !replaced {
		return false
	}

	var databases types.Map

	diags.Append(config.GetAttribute(ctx, path.Root("databases"), &databases)...)

	return databases.IsNull()
}

// roleMembers yields the entry of a databases map and each known name in its
// roles.
func roleMembers(databases types.Map) iter.Seq2[string, string] {
	return func(yield func(string, string) bool) {
		for database, element := range databases.Elements() {
			entry, _ := element.(types.Object)
			roles, _ := entry.Attributes()["roles"].(types.Object)

			for _, role := range roles.Attributes() {
				list, _ := role.(types.List)

				for _, member := range list.Elements() {
					name, _ := member.(types.String)
					if name.ValueString() != "" && !yield(database, name.ValueString()) {
						return
					}
				}
			}
		}
	}
}
