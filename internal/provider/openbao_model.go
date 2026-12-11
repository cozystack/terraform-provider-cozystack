package provider

import (
	"context"

	"github.com/cozystack/terraform-provider-cozystack/internal/client"
	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/types"
)

// openbaoModel maps the cozystack_openbao schema to Go types. The spec
// attributes mirror the json tags of the pinned openbao.ConfigSpec one-to-one.
type openbaoModel struct {
	ID              types.String `tfsdk:"id"`
	Name            types.String `tfsdk:"name"`
	Namespace       types.String `tfsdk:"namespace"`
	Replicas        types.Int64  `tfsdk:"replicas"`
	Size            types.String `tfsdk:"size"`
	StorageClass    types.String `tfsdk:"storage_class"`
	External        types.Bool   `tfsdk:"external"`
	UI              types.Bool   `tfsdk:"ui"`
	ResourcesPreset types.String `tfsdk:"resources_preset"`
	Resources       types.Object `tfsdk:"resources"`
	Seal            types.Object `tfsdk:"seal"`
	Ready           types.Bool   `tfsdk:"ready"`
	ChartVersion    types.String `tfsdk:"chart_version"`
	UID             types.String `tfsdk:"uid"`

	SchedulingClass types.String `tfsdk:"scheduling_class"`
}

// openbaoResourceModel is the resource model: the shared attributes plus the
// optional create/update wait behaviour.
type openbaoResourceModel struct {
	openbaoModel

	WaitForReady types.Bool   `tfsdk:"wait_for_ready"`
	WaitTimeout  types.String `tfsdk:"wait_timeout"`
}

// waitConfig exposes the wait-for-ready settings to the shared CRUD helpers.
func (m *openbaoResourceModel) waitConfig() (types.Bool, types.String) {
	return m.WaitForReady, m.WaitTimeout
}

// identity returns the openbao instance's namespace and name.
func (m *openbaoModel) identity() (string, string) {
	return m.Namespace.ValueString(), m.Name.ValueString()
}

// expand converts the Terraform model into a client.Application ready to send.
func (m *openbaoModel) expand(ctx context.Context) (*client.Application, diag.Diagnostics) {
	var diags diag.Diagnostics

	resources, rDiags := expandResources(ctx, m.Resources)
	diags.Append(rDiags...)

	if diags.HasError() {
		return nil, diags
	}

	spec := map[string]any{
		attrReplicas:        m.Replicas.ValueInt64(),
		attrSize:            m.Size.ValueString(),
		specStorageClass:    m.StorageClass.ValueString(),
		attrExternal:        m.External.ValueBool(),
		"ui":                m.UI.ValueBool(),
		specResourcesPreset: m.ResourcesPreset.ValueString(),
		attrResources:       resources,
	}

	setOptionalString(spec, specSchedulingClass, m.SchedulingClass)

	if seal := expandOpenbaoSeal(m.Seal); len(seal) > 0 {
		spec["seal"] = seal
	}

	return &client.Application{
		Name:      m.Name.ValueString(),
		Namespace: m.Namespace.ValueString(),
		Spec:      spec,
	}, diags
}

// flatten populates the Terraform model from the server view of an openbao.
func (m *openbaoModel) flatten(app *client.Application) diag.Diagnostics {
	var diags diag.Diagnostics

	m.ID = types.StringValue(app.Namespace + "/" + app.Name)
	m.Name = types.StringValue(app.Name)
	m.Namespace = types.StringValue(app.Namespace)
	m.SchedulingClass = specNonEmptyStringOrNull(app.Spec, specSchedulingClass)
	m.Replicas = types.Int64Value(specInt64(app.Spec, attrReplicas))
	m.Size = types.StringValue(specString(app.Spec, attrSize))
	m.StorageClass = types.StringValue(specString(app.Spec, specStorageClass))
	m.External = types.BoolValue(specBool(app.Spec, attrExternal))
	m.UI = types.BoolValue(specBool(app.Spec, "ui"))
	m.ResourcesPreset = types.StringValue(specString(app.Spec, specResourcesPreset))

	resources, rDiags := flattenResources(app.Spec[attrResources])
	diags.Append(rDiags...)

	m.Resources = resources
	m.Seal = flattenOpenbaoSeal(app.Spec["seal"])

	m.Ready = types.BoolValue(app.Status.Ready)
	m.ChartVersion = types.StringValue(app.Status.Version)
	m.UID = types.StringValue(app.UID)

	return diags
}

func openbaoSealStringFields() map[string]string {
	return map[string]string{
		"type":                 "type",
		"secret_name":          "secretName",
		"key_id":               "keyId",
		"previous_secret_name": "previousSecretName",
		"previous_key_id":      "previousKeyId",
	}
}

func openbaoSealObjectType() map[string]attr.Type {
	objectType := map[string]attr.Type{"allow_migration": types.BoolType}
	for name := range openbaoSealStringFields() {
		objectType[name] = types.StringType
	}

	return objectType
}

// expandOpenbaoSeal writes the seal fields that are set, so an unset one keeps
// its server default.
func expandOpenbaoSeal(block types.Object) map[string]any {
	seal := map[string]any{}
	fields := block.Attributes()

	for name, key := range openbaoSealStringFields() {
		if value, ok := fields[name].(types.String); ok {
			setOptionalString(seal, key, value)
		}
	}

	if flag, ok := fields["allow_migration"].(types.Bool); ok && !flag.IsNull() && !flag.IsUnknown() {
		seal["allowMigration"] = flag.ValueBool()
	}

	return seal
}

func flattenOpenbaoSeal(raw any) types.Object {
	block, ok := raw.(map[string]any)
	if !ok {
		return types.ObjectNull(openbaoSealObjectType())
	}

	fields := map[string]attr.Value{"allow_migration": types.BoolNull()}
	if flag, ok := block["allowMigration"].(bool); ok {
		fields["allow_migration"] = types.BoolValue(flag)
	}

	for name, key := range openbaoSealStringFields() {
		fields[name] = specStringOrNull(block, key)
	}

	return types.ObjectValueMust(openbaoSealObjectType(), fields)
}
