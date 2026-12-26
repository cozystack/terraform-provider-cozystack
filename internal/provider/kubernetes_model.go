package provider

import (
	"context"

	"github.com/cozystack/terraform-provider-cozystack/internal/client"
	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-framework/types/basetypes"
	"github.com/hashicorp/terraform-plugin-go/tftypes"
)

// The oidc block's Terraform attribute name and spec key are the same word, so
// one constant serves the schema, expand, and flatten alike.
const attrOIDC = "oidc"

const (
	specCustomConfig = "customConfig"
	specSecretRef    = "secretRef"
)

// kubernetesModel maps the cozystack_kubernetes schema to Go types. Worker
// pools, and with them the Talos image settings, are not part of this Kind:
// they are cozystack_kubernetes_nodes resources.
type kubernetesModel struct {
	kubernetesSpec

	ID        types.String `tfsdk:"id"`
	Name      types.String `tfsdk:"name"`
	Namespace types.String `tfsdk:"namespace"`

	OIDC types.Object `tfsdk:"oidc"`

	Ready        types.Bool   `tfsdk:"ready"`
	ChartVersion types.String `tfsdk:"chart_version"`
	UID          types.String `tfsdk:"uid"`
	Kubeconfig   types.String `tfsdk:"kubeconfig"`

	SchedulingClass types.String `tfsdk:"scheduling_class"`
}

type kubernetesResourceModel struct {
	kubernetesModel

	WaitForReady types.Bool   `tfsdk:"wait_for_ready"`
	WaitTimeout  types.String `tfsdk:"wait_timeout"`
}

func (m *kubernetesResourceModel) waitConfig() (types.Bool, types.String) {
	return m.WaitForReady, m.WaitTimeout
}

// flatten leaves the API defaults of an oidc block nobody configured out of
// state, where the next update would write them back and stop them from
// following the platform. Every other value the server holds goes into state,
// so that the plan shows its removal.
func (m *kubernetesResourceModel) flatten(app *client.Application) diag.Diagnostics {
	ctx := context.Background()
	held := m.OIDC
	applying := m.Ready.IsUnknown()

	diags := m.kubernetesModel.flatten(app)
	server := m.OIDC

	trimmed, trimDiags := keepConfiguredAttributes(ctx, held, server)
	diags.Append(trimDiags...)

	// The result of an apply has to match the plan, whatever the installation's
	// defaults filled in.
	if !applying {
		trimmed = withSetOIDC(ctx, trimmed, withoutOIDCDefaults(ctx, server))
	}

	m.OIDC = trimmed

	return diags
}

// withoutOIDCDefaults returns the block with each value that equals the API
// default set to null, and null when none is left.
func withoutOIDCDefaults(ctx context.Context, block types.Object) types.Object {
	values := block.Attributes()
	left := false

	for name, value := range values {
		switch typed := value.(type) {
		case types.String:
			if text := typed.ValueString(); text == "" || name == "mode" && text == "None" {
				values[name] = types.StringNull()
			}
		case types.List:
			if len(typed.Elements()) == 0 {
				values[name] = types.ListNull(typed.ElementType(ctx))
			}
		case types.Object:
			values[name] = withoutOIDCDefaults(ctx, typed)
		}

		left = left || !values[name].IsNull()
	}

	if !left {
		return types.ObjectNull(block.AttributeTypes(ctx))
	}

	return types.ObjectValueMust(block.AttributeTypes(ctx), values)
}

func withSetOIDC(ctx context.Context, held, set types.Object) types.Object {
	if held.IsNull() {
		return set
	}

	if set.IsNull() {
		return held
	}

	values := held.Attributes()

	for name, value := range values {
		if block, ok := value.(types.Object); ok {
			other, _ := set.Attributes()[name].(types.Object)
			values[name] = withSetOIDC(ctx, block, other)
		} else if value.IsNull() {
			values[name] = set.Attributes()[name]
		}
	}

	return types.ObjectValueMust(held.AttributeTypes(ctx), values)
}

func (m *kubernetesResourceModel) unplannedLive(ctx context.Context, state tfsdk.State, diags *diag.Diagnostics) func(live map[string]any) []string {
	var stored types.Object

	diags.Append(state.GetAttribute(ctx, path.Root(attrOIDC), &stored)...)

	return func(live map[string]any) []string {
		block, liveDiags := flattenOIDC(live[attrOIDC])
		if liveDiags.HasError() {
			return []string{attrOIDC}
		}

		return unplannedOIDC(m.OIDC, stored, withoutOIDCDefaults(ctx, block), path.Root(attrOIDC))
	}
}

func unplannedOIDC(planned, stored, live types.Object, blockPath path.Path) []string {
	if live.IsNull() {
		return nil
	}

	if planned.IsNull() && stored.IsNull() {
		return []string{blockPath.String()}
	}

	var out []string

	for name, value := range live.Attributes() {
		plannedValue, storedValue := planned.Attributes()[name], stored.Attributes()[name]

		if block, ok := value.(types.Object); ok {
			plannedBlock, _ := plannedValue.(types.Object)
			storedBlock, _ := storedValue.(types.Object)
			out = append(out, unplannedOIDC(plannedBlock, storedBlock, block, blockPath.AtName(name))...)
		} else if !value.IsNull() && (plannedValue == nil || plannedValue.IsNull()) && (storedValue == nil || storedValue.IsNull()) {
			out = append(out, blockPath.AtName(name).String())
		}
	}

	return out
}

// keepConfiguredAttributes returns the server's view of a block without the
// attributes that are null in configured.
func keepConfiguredAttributes(ctx context.Context, configured, server types.Object) (types.Object, diag.Diagnostics) {
	var diags diag.Diagnostics

	if configured.IsNull() || configured.IsUnknown() {
		return types.ObjectNull(server.AttributeTypes(ctx)), diags
	}

	kept := make(map[string]attr.Value, len(configured.Attributes()))

	for name, value := range configured.Attributes() {
		// A server that does not report the key at all — an older cluster, or a
		// block it does not default — leaves the attribute null rather than
		// carrying a configured value that may still be unknown.
		fromServer, ok := server.Attributes()[name]
		if !ok {
			null, nullDiags := nullOf(ctx, value)
			diags.Append(nullDiags...)

			kept[name] = null

			continue
		}

		if nested, isObject := value.(types.Object); isObject {
			serverNested, sameShape := fromServer.(types.Object)
			if !sameShape {
				// The two sides are built from one AttrTypes, so this cannot
				// happen; keeping the configured value beats recursing into a
				// value whose attribute types are unknown.
				kept[name] = nested

				continue
			}

			trimmed, nestedDiags := keepConfiguredAttributes(ctx, nested, serverNested)
			diags.Append(nestedDiags...)

			kept[name] = trimmed

			continue
		}

		if value.IsNull() {
			kept[name] = value

			continue
		}

		kept[name] = fromServer
	}

	value, valueDiags := types.ObjectValue(configured.AttributeTypes(ctx), kept)
	diags.Append(valueDiags...)

	return value, diags
}

// nullOf returns the null of value's own type, for an attribute the server did
// not report back. It works off the value's type rather than a switch over the
// kinds these blocks happen to use today, so adding a bool or a number to one of
// them cannot quietly produce a value of the wrong type.
func nullOf(ctx context.Context, value attr.Value) (attr.Value, diag.Diagnostics) {
	var diags diag.Diagnostics

	valueType := value.Type(ctx)

	null, err := valueType.ValueFromTerraform(ctx, tftypes.NewValue(valueType.TerraformType(ctx), nil))
	if err != nil {
		diags.AddError("Unable to build a null value", err.Error())

		return value, diags
	}

	return null, diags
}

func (m *kubernetesModel) identity() (string, string) {
	return m.Namespace.ValueString(), m.Name.ValueString()
}

func (m *kubernetesModel) expand(ctx context.Context) (*client.Application, diag.Diagnostics) {
	spec, diags := m.expandSpec(ctx)
	if diags.HasError() {
		return nil, diags
	}

	oidc, oidcDiags := expandOIDC(ctx, m.OIDC)
	diags.Append(oidcDiags...)

	if diags.HasError() {
		return nil, diags
	}

	if oidc != nil {
		spec[attrOIDC] = oidc
	}

	setOptionalString(spec, specSchedulingClass, m.SchedulingClass)

	return &client.Application{
		Name:      m.Name.ValueString(),
		Namespace: m.Namespace.ValueString(),
		Spec:      spec,
	}, diags
}

func (m *kubernetesModel) flatten(app *client.Application) diag.Diagnostics {
	diags := m.flattenSpec(context.Background(), app.Spec)

	m.ID = types.StringValue(app.Namespace + "/" + app.Name)
	m.Name = types.StringValue(app.Name)
	m.Namespace = types.StringValue(app.Namespace)
	m.SchedulingClass = specNonEmptyStringOrNull(app.Spec, specSchedulingClass)

	oidc, oidcDiags := flattenOIDC(app.Spec[attrOIDC])
	diags.Append(oidcDiags...)

	m.OIDC = oidc

	m.Ready = types.BoolValue(app.Status.Ready)
	m.ChartVersion = types.StringValue(app.Status.Version)
	m.UID = types.StringValue(app.UID)

	return diags
}

// readOutputs reads the cluster's admin kubeconfig, which the chart materialises
// as the Secret `kubernetes-<name>-admin-kubeconfig` (key `super-admin.conf`). It
// is created asynchronously, so an absent Secret leaves the attribute null.
func (m *kubernetesModel) readOutputs(ctx context.Context, api *client.Client) diag.Diagnostics {
	var diags diag.Diagnostics

	m.Kubeconfig = types.StringNull()

	namespace, name := m.identity()

	data, found, err := api.GetSecretData(ctx, namespace, "kubernetes-"+name+"-admin-kubeconfig")
	if err != nil {
		diags.AddError("Unable to read Kubernetes admin kubeconfig", err.Error())

		return diags
	}

	if found {
		if conf, ok := data["super-admin.conf"]; ok {
			m.Kubeconfig = types.StringValue(string(conf))
		}
	}

	return diags
}

// outputsPending reports whether the admin kubeconfig Secret is still absent.
func (m *kubernetesModel) outputsPending() bool {
	return m.Kubeconfig.IsNull()
}

func k8sOIDCObjectType() map[string]attr.Type {
	return map[string]attr.Type{
		"mode":          types.StringType,
		"users":         types.ListType{ElemType: types.ObjectType{AttrTypes: k8sOIDCUserObjectType()}},
		"custom_config": types.ObjectType{AttrTypes: k8sOIDCCustomConfigObjectType()},
	}
}

func k8sOIDCUserObjectType() map[string]attr.Type {
	return map[string]attr.Type{
		"email": types.StringType,
		"role":  types.StringType,
	}
}

func k8sOIDCCustomConfigObjectType() map[string]attr.Type {
	return map[string]attr.Type{
		"config":     types.StringType,
		"secret_ref": types.ObjectType{AttrTypes: k8sOIDCSecretRefObjectType()},
	}
}

func k8sOIDCSecretRefObjectType() map[string]attr.Type {
	return map[string]attr.Type{attrName: types.StringType}
}

type k8sOIDCData struct {
	Mode         types.String `tfsdk:"mode"`
	Users        types.List   `tfsdk:"users"`
	CustomConfig types.Object `tfsdk:"custom_config"`
}

type k8sOIDCUserData struct {
	Email types.String `tfsdk:"email"`
	Role  types.String `tfsdk:"role"`
}

type k8sOIDCCustomConfigData struct {
	Config    types.String `tfsdk:"config"`
	SecretRef types.Object `tfsdk:"secret_ref"`
}

type k8sOIDCSecretRefData struct {
	Name types.String `tfsdk:"name"`
}

// expandOIDC renders the oidc block into a spec submap, or nil when the block
// is unset. An explicitly empty users list is written as written — the chart
// ranges over the list and defaults it to empty, so it lands the same as an
// absent key on the cluster, but sending what the configuration says keeps the
// request a faithful copy of it.
func expandOIDC(ctx context.Context, obj types.Object) (map[string]any, diag.Diagnostics) {
	var diags diag.Diagnostics

	if obj.IsNull() || obj.IsUnknown() {
		return nil, diags
	}

	var data k8sOIDCData

	diags.Append(obj.As(ctx, &data, basetypes.ObjectAsOptions{})...)

	if diags.HasError() {
		return nil, diags
	}

	out := map[string]any{}

	setOptionalString(out, "mode", data.Mode)
	diags.Append(setOptionalObjectList(ctx, out, "users", data.Users, buildOIDCUser)...)

	custom, customDiags := expandOIDCCustomConfig(ctx, data.CustomConfig)
	diags.Append(customDiags...)

	if custom != nil {
		out[specCustomConfig] = custom
	}

	return out, diags
}

func buildOIDCUser(user k8sOIDCUserData) map[string]any {
	return map[string]any{
		"email": user.Email.ValueString(),
		"role":  user.Role.ValueString(),
	}
}

// expandOIDCCustomConfig renders the oidc.customConfig block, or nil when it is
// unset.
func expandOIDCCustomConfig(ctx context.Context, obj types.Object) (map[string]any, diag.Diagnostics) {
	var diags diag.Diagnostics

	if obj.IsNull() || obj.IsUnknown() {
		return nil, diags
	}

	var data k8sOIDCCustomConfigData

	diags.Append(obj.As(ctx, &data, basetypes.ObjectAsOptions{})...)

	if diags.HasError() {
		return nil, diags
	}

	out := map[string]any{}

	setOptionalString(out, "config", data.Config)

	if data.SecretRef.IsNull() || data.SecretRef.IsUnknown() {
		return out, diags
	}

	var ref k8sOIDCSecretRefData

	diags.Append(data.SecretRef.As(ctx, &ref, basetypes.ObjectAsOptions{})...)

	if diags.HasError() {
		return nil, diags
	}

	secretRef := map[string]any{}
	setOptionalString(secretRef, attrName, ref.Name)

	if len(secretRef) > 0 {
		out[specSecretRef] = secretRef
	}

	return out, diags
}

// flattenOIDC builds the oidc block from a spec submap. An absent key flattens
// to null; every other value is read presence-preserving, since the platform
// materialises this block's defaults on read and an empty string there is a
// real value rather than an unset field.
func flattenOIDC(raw any) (types.Object, diag.Diagnostics) {
	var diags diag.Diagnostics

	oidc, ok := raw.(map[string]any)
	if !ok {
		return types.ObjectNull(k8sOIDCObjectType()), diags
	}

	users, userDiags := specObjectListOrNull(oidc["users"], k8sOIDCUserObjectType(), flattenOIDCUser)
	diags.Append(userDiags...)

	custom, customDiags := flattenOIDCCustomConfig(oidc[specCustomConfig])
	diags.Append(customDiags...)

	value, valueDiags := types.ObjectValue(k8sOIDCObjectType(), map[string]attr.Value{
		"mode":          specStringOrNull(oidc, "mode"),
		"users":         users,
		"custom_config": custom,
	})
	diags.Append(valueDiags...)

	return value, diags
}

func flattenOIDCUser(user map[string]any) map[string]attr.Value {
	return map[string]attr.Value{
		"email": types.StringValue(specString(user, "email")),
		"role":  types.StringValue(specString(user, "role")),
	}
}

func flattenOIDCCustomConfig(raw any) (types.Object, diag.Diagnostics) {
	var diags diag.Diagnostics

	custom, ok := raw.(map[string]any)
	if !ok {
		return types.ObjectNull(k8sOIDCCustomConfigObjectType()), diags
	}

	secretRef := types.ObjectNull(k8sOIDCSecretRefObjectType())

	if ref, ok := custom[specSecretRef].(map[string]any); ok {
		value, refDiags := types.ObjectValue(k8sOIDCSecretRefObjectType(), map[string]attr.Value{
			attrName: specStringOrNull(ref, attrName),
		})
		diags.Append(refDiags...)

		secretRef = value
	}

	value, valueDiags := types.ObjectValue(k8sOIDCCustomConfigObjectType(), map[string]attr.Value{
		"config":     specStringOrNull(custom, "config"),
		"secret_ref": secretRef,
	})
	diags.Append(valueDiags...)

	return value, diags
}
