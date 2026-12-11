package provider

import (
	"context"
	"maps"

	"github.com/cozystack/terraform-provider-cozystack/internal/client"
	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/types"
)

// postgresqlModel maps the cozystack_postgresql schema to Go types. The
// postgresql tuning, quorum, and bootstrap blocks are not managed (they use
// server defaults), and of the backup block only the system-bucket opt-in is:
// every other backup field is deprecated upstream in favour of the
// platform-managed default BackupClass.
type postgresqlModel struct {
	ID              types.String `tfsdk:"id"`
	Name            types.String `tfsdk:"name"`
	Namespace       types.String `tfsdk:"namespace"`
	Replicas        types.Int64  `tfsdk:"replicas"`
	Resources       types.Object `tfsdk:"resources"`
	ResourcesPreset types.String `tfsdk:"resources_preset"`
	Size            types.String `tfsdk:"size"`
	StorageClass    types.String `tfsdk:"storage_class"`
	External        types.Bool   `tfsdk:"external"`
	TLS             types.Object `tfsdk:"tls"`
	Backup          types.Object `tfsdk:"backup"`
	Version         types.String `tfsdk:"version"`
	Users           types.Map    `tfsdk:"users"`
	Databases       types.Map    `tfsdk:"databases"`
	Ready           types.Bool   `tfsdk:"ready"`
	ChartVersion    types.String `tfsdk:"chart_version"`
	UID             types.String `tfsdk:"uid"`
	Endpoints       types.Object `tfsdk:"endpoints"`

	SchedulingClass types.String `tfsdk:"scheduling_class"`

	Flavor               types.String `tfsdk:"flavor"`
	AllowCollationChange types.Bool   `tfsdk:"allow_collation_change"`
	Audit                types.Object `tfsdk:"audit"`
}

const (
	attrFlavor = "flavor"

	attrAllowCollationChange = "allow_collation_change"
	specAllowCollationChange = "allowCollationChange"

	attrAudit = "audit"
	attrLog   = "log"

	attrRequired = "required"

	attrBypassRLS  = "bypass_rls"
	specBypassRLS  = "bypassRls"
	attrCreateRole = "create_role"
	specCreateRole = "createRole"
)

func pgTLSObjectType() map[string]attr.Type {
	return map[string]attr.Type{attrEnabled: types.BoolType, attrRequired: types.BoolType}
}

func pgAuditObjectType() map[string]attr.Type {
	return map[string]attr.Type{attrEnabled: types.BoolType, attrLog: types.StringType}
}

func pgConnectionObjectType() map[string]attr.Type {
	return map[string]attr.Type{
		"host":      types.StringType,
		"read_host": types.StringType,
		"port":      types.Int64Type,
	}
}

type postgresqlResourceModel struct {
	postgresqlModel

	WaitForReady types.Bool   `tfsdk:"wait_for_ready"`
	WaitTimeout  types.String `tfsdk:"wait_timeout"`
}

func (m *postgresqlResourceModel) waitConfig() (types.Bool, types.String) {
	return m.WaitForReady, m.WaitTimeout
}

// flatten keeps a tls flag the plan left null out of a new instance's state.
// The apiserver fills a new object's spec from the installation's application
// defaults before storing it, completing a tls block the request sends, and
// Terraform rejects an apply whose result differs from a planned value. Only
// create leaves id unknown; the next refresh reads the stored flag, and the plan
// shows it as the removal that the next update would make.
func (m *postgresqlResourceModel) flatten(app *client.Application) diag.Diagnostics {
	created, planned := m.ID.IsUnknown(), m.TLS

	diags := m.postgresqlModel.flatten(app)

	if created && !m.TLS.IsNull() {
		m.TLS = keepPlannedTLSNulls(planned, m.TLS)
	}

	return diags
}

func keepPlannedTLSNulls(planned, resolved types.Object) types.Object {
	if planned.IsNull() {
		return planned
	}

	flags := maps.Clone(resolved.Attributes())

	for name, value := range planned.Attributes() {
		if value.IsNull() {
			flags[name] = value
		}
	}

	return types.ObjectValueMust(pgTLSObjectType(), flags)
}

func (m *postgresqlModel) identity() (string, string) {
	return m.Namespace.ValueString(), m.Name.ValueString()
}

func pgUserObjectType() map[string]attr.Type {
	return map[string]attr.Type{
		"replication":  types.BoolType,
		attrBypassRLS:  types.BoolType,
		attrCreateRole: types.BoolType,
	}
}

func pgDatabaseObjectType() map[string]attr.Type {
	return map[string]attr.Type{
		"extensions": types.ListType{ElemType: types.StringType},
		"roles":      types.ObjectType{AttrTypes: rolesObjectType()},
	}
}

type pgUserData struct {
	Replication types.Bool `tfsdk:"replication"`
	BypassRLS   types.Bool `tfsdk:"bypass_rls"`
	CreateRole  types.Bool `tfsdk:"create_role"`
}

type pgDatabaseData struct {
	Extensions []string  `tfsdk:"extensions"`
	Roles      rolesData `tfsdk:"roles"`
}

func expandPgUsers(ctx context.Context, value types.Map) (map[string]any, diag.Diagnostics) {
	var diags diag.Diagnostics

	out := map[string]any{}

	if value.IsNull() || value.IsUnknown() {
		return out, diags
	}

	elements := map[string]pgUserData{}
	diags.Append(value.ElementsAs(ctx, &elements, false)...)

	if diags.HasError() {
		return out, diags
	}

	for name, user := range elements {
		entry := map[string]any{"replication": user.Replication.ValueBool()}
		setPgBool(entry, specBypassRLS, user.BypassRLS)
		setPgBool(entry, specCreateRole, user.CreateRole)
		out[name] = entry
	}

	return out, diags
}

func flattenPgUsers(raw any) (types.Map, diag.Diagnostics) {
	return flattenObjectMap(raw, pgUserObjectType(), func(user map[string]any) map[string]attr.Value {
		replication, _ := user["replication"].(bool)

		return map[string]attr.Value{
			"replication":  types.BoolValue(replication),
			attrBypassRLS:  pgBoolOrNull(user, specBypassRLS),
			attrCreateRole: pgBoolOrNull(user, specCreateRole),
		}
	})
}

func expandPgDatabases(ctx context.Context, value types.Map) (map[string]any, diag.Diagnostics) {
	var diags diag.Diagnostics

	out := map[string]any{}

	if value.IsNull() || value.IsUnknown() {
		return out, diags
	}

	elements := map[string]pgDatabaseData{}
	diags.Append(value.ElementsAs(ctx, &elements, false)...)

	if diags.HasError() {
		return out, diags
	}

	for name, database := range elements {
		entry := map[string]any{}
		if len(database.Extensions) > 0 {
			entry["extensions"] = stringsToAny(database.Extensions)
		}

		roles := map[string]any{}
		if len(database.Roles.Admin) > 0 {
			roles["admin"] = stringsToAny(database.Roles.Admin)
		}

		if len(database.Roles.Readonly) > 0 {
			roles["readonly"] = stringsToAny(database.Roles.Readonly)
		}

		entry["roles"] = roles
		out[name] = entry
	}

	return out, diags
}

func flattenPgDatabases(raw any) (types.Map, diag.Diagnostics) {
	return flattenObjectMap(raw, pgDatabaseObjectType(), func(database map[string]any) map[string]attr.Value {
		roles, _ := database["roles"].(map[string]any)

		rolesObject := types.ObjectValueMust(rolesObjectType(), map[string]attr.Value{
			"admin":    stringListOrNull(roles["admin"]),
			"readonly": stringListOrNull(roles["readonly"]),
		})

		return map[string]attr.Value{
			"extensions": stringListOrNull(database["extensions"]),
			"roles":      rolesObject,
		}
	})
}

func (m *postgresqlModel) expand(ctx context.Context) (*client.Application, diag.Diagnostics) {
	var diags diag.Diagnostics

	resources, rDiags := expandResources(ctx, m.Resources)
	diags.Append(rDiags...)

	users, uDiags := expandPgUsers(ctx, m.Users)
	diags.Append(uDiags...)

	databases, dDiags := expandPgDatabases(ctx, m.Databases)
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

	setPgTLS(spec, m.TLS)
	setOptionalBackup(spec, m.Backup)

	setOptionalString(spec, specSchedulingClass, m.SchedulingClass)
	setOptionalString(spec, attrFlavor, m.Flavor)
	setPgBool(spec, specAllowCollationChange, m.AllowCollationChange)
	setPgAudit(spec, m.Audit)

	return &client.Application{
		Name:      m.Name.ValueString(),
		Namespace: m.Namespace.ValueString(),
		Spec:      spec,
	}, diags
}

// readOutputs reads the CNPG connection endpoints, which the operator exposes as
// the Services `postgres-<name>-rw` (primary) and `postgres-<name>-ro` (replicas).
// They appear asynchronously, so an absent primary Service leaves endpoints null.
func (m *postgresqlModel) readOutputs(ctx context.Context, api *client.Client) diag.Diagnostics {
	var diags diag.Diagnostics

	m.Endpoints = types.ObjectNull(pgConnectionObjectType())

	namespace, name := m.identity()
	release := "postgres-" + name

	primary, found, err := api.GetServiceEndpoint(ctx, namespace, release+"-rw")
	if err != nil {
		diags.AddError("Unable to read PostgreSQL connection endpoint", err.Error())

		return diags
	}

	if !found {
		return diags
	}

	readHost := types.StringNull()

	replica, replicaFound, replicaErr := api.GetServiceEndpoint(ctx, namespace, release+"-ro")
	if replicaErr != nil {
		diags.AddError("Unable to read PostgreSQL read endpoint", replicaErr.Error())

		return diags
	}

	if replicaFound {
		readHost = types.StringValue(replica.Host)
	}

	m.Endpoints = types.ObjectValueMust(pgConnectionObjectType(), map[string]attr.Value{
		"host":      types.StringValue(primary.Host),
		"read_host": readHost,
		"port":      types.Int64Value(primary.Port),
	})

	return diags
}

// outputsPending reports whether the primary Service is still absent.
func (m *postgresqlModel) outputsPending() bool {
	return m.Endpoints.IsNull()
}

func (m *postgresqlModel) flatten(app *client.Application) diag.Diagnostics {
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
	m.TLS = flattenPgTLS(app.Spec[specTLS])
	m.Backup = flattenBackup(app.Spec[specBackup])
	m.Version = types.StringValue(specString(app.Spec, attrVersion))

	resources, rDiags := flattenResources(app.Spec[attrResources])
	diags.Append(rDiags...)

	m.Resources = resources

	users, uDiags := flattenPgUsers(app.Spec["users"])
	diags.Append(uDiags...)

	m.Users = users

	databases, dDiags := flattenPgDatabases(app.Spec["databases"])
	diags.Append(dDiags...)

	m.Databases = databases
	m.Flavor = specStringOrNull(app.Spec, attrFlavor)
	m.AllowCollationChange = pgBoolOrNull(app.Spec, specAllowCollationChange)
	m.Audit = flattenPgAudit(app.Spec[attrAudit])

	m.Ready = types.BoolValue(app.Status.Ready)
	m.ChartVersion = types.StringValue(app.Status.Version)
	m.UID = types.StringValue(app.UID)

	return diags
}

// setPgBool writes a boolean into spec under key. A null or unknown attribute
// leaves the key out; an explicit false is written.
func setPgBool(spec map[string]any, key string, value types.Bool) {
	if value.IsNull() || value.IsUnknown() {
		return
	}

	spec[key] = value.ValueBool()
}

// pgBoolOrNull reads a boolean from spec, flattening an absent key to null.
func pgBoolOrNull(spec map[string]any, key string) types.Bool {
	value, ok := spec[key].(bool)
	if !ok {
		return types.BoolNull()
	}

	return types.BoolValue(value)
}

// setPgAudit writes the set fields of the audit block, leaving the key out when
// none is set.
func setPgAudit(spec map[string]any, value types.Object) {
	if value.IsNull() || value.IsUnknown() {
		return
	}

	audit := map[string]any{}

	if enabled, ok := value.Attributes()[attrEnabled].(types.Bool); ok {
		setPgBool(audit, attrEnabled, enabled)
	}

	if log, ok := value.Attributes()[attrLog].(types.String); ok {
		setOptionalString(audit, attrLog, log)
	}

	if len(audit) > 0 {
		spec[attrAudit] = audit
	}
}

func flattenPgAudit(raw any) types.Object {
	block, ok := raw.(map[string]any)
	if !ok {
		return types.ObjectNull(pgAuditObjectType())
	}

	return types.ObjectValueMust(pgAuditObjectType(), map[string]attr.Value{
		attrEnabled: pgBoolOrNull(block, attrEnabled),
		attrLog:     specStringOrNull(block, attrLog),
	})
}

// setPgTLS writes the set flags of the tls block. With neither set, the key is
// left out and the chart follows `external` for both.
func setPgTLS(spec map[string]any, value types.Object) {
	if value.IsNull() || value.IsUnknown() {
		return
	}

	tls := map[string]any{}

	for _, name := range []string{attrEnabled, attrRequired} {
		if flag, ok := value.Attributes()[name].(types.Bool); ok {
			setPgBool(tls, name, flag)
		}
	}

	if len(tls) > 0 {
		spec[specTLS] = tls
	}
}

// flattenPgTLS reads a block without flags, the form the server default
// produces, as null.
func flattenPgTLS(raw any) types.Object {
	block, _ := raw.(map[string]any)

	enabled, required := pgBoolOrNull(block, attrEnabled), pgBoolOrNull(block, attrRequired)
	if enabled.IsNull() && required.IsNull() {
		return types.ObjectNull(pgTLSObjectType())
	}

	return types.ObjectValueMust(pgTLSObjectType(), map[string]attr.Value{attrEnabled: enabled, attrRequired: required})
}
