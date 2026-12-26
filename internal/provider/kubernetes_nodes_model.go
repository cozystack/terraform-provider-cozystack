package provider

import (
	"context"
	"encoding/json"
	"strings"

	"github.com/cozystack/terraform-provider-cozystack/internal/client"
	"github.com/hashicorp/terraform-plugin-framework-jsontypes/jsontypes"
	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-framework/types/basetypes"
)

const specTalos = "talos"

// kubernetesNodesModel maps the cozystack_kubernetes_nodes schema to Go types.
// A pool is a worker node group of a cozystack_kubernetes cluster.
type kubernetesNodesModel struct {
	kubernetesNodesSpec

	ID           types.String `tfsdk:"id"`
	Name         types.String `tfsdk:"name"`
	Namespace    types.String `tfsdk:"namespace"`
	Cluster      types.String `tfsdk:"cluster"`
	Talos        types.Object `tfsdk:"talos"`
	Ready        types.Bool   `tfsdk:"ready"`
	ChartVersion types.String `tfsdk:"chart_version"`
	UID          types.String `tfsdk:"uid"`
}

type kubernetesNodesResourceModel struct {
	kubernetesNodesModel

	WaitForReady types.Bool   `tfsdk:"wait_for_ready"`
	WaitTimeout  types.String `tfsdk:"wait_timeout"`
}

func (m *kubernetesNodesResourceModel) waitConfig() (types.Bool, types.String) {
	return m.WaitForReady, m.WaitTimeout
}

// flatten leaves the talos values nobody configured out of state. The API
// fills the defaults of the installed Cozystack release into every read;
// written back by the next update, they would hold the pool on that Talos
// release.
//
// The read after an import, when ImportState has left id null, keeps them:
// an override the configuration lacks has to show in the plan before an
// update deletes it.
func (m *kubernetesNodesResourceModel) flatten(app *client.Application) diag.Diagnostics {
	imported, planned := m.ID.IsNull(), m.Talos

	diags := m.kubernetesNodesModel.flatten(app)

	if !imported {
		m.Talos = keepConfiguredFields(planned, m.Talos, k8sNodesTalosObjectType(), &diags)
	}

	return diags
}

// keepConfiguredFields merges a resolved block over the configured one, keeping
// every field the configuration left null. A block that was not configured at
// all stays null, and a block the server dropped entirely or returned empty
// keeps what was configured. A configured field missing from a non-empty block
// the server returns reads back null, so the plan shows it as drift.
func keepConfiguredFields(
	configured, resolved types.Object,
	objectType map[string]attr.Type,
	diags *diag.Diagnostics,
) types.Object {
	if configured.IsNull() {
		return types.ObjectNull(objectType)
	}

	resolvedFields := resolved.Attributes()
	fields := make(map[string]attr.Value, len(objectType))

	for name, value := range configured.Attributes() {
		resolvedValue, answered := resolvedFields[name]
		if value.IsNull() || !answered {
			fields[name] = value

			continue
		}

		fields[name] = resolvedValue
	}

	object, objectDiags := types.ObjectValue(objectType, fields)
	diags.Append(objectDiags...)

	return object
}

func (m *kubernetesNodesModel) identity() (string, string) {
	return m.Namespace.ValueString(), m.Name.ValueString()
}

func k8sNodesTalosObjectType() map[string]attr.Type {
	return map[string]attr.Type{
		"version":              types.StringType,
		"schematic_id":         types.StringType,
		"image_factory_url":    types.StringType,
		"installer_repository": types.StringType,
		"image_factory_ca":     types.StringType,
		"sysctls":              types.MapType{ElemType: types.StringType},
		"registry_mirrors":     jsontypes.NormalizedType{},
	}
}

type k8sNodesTalosData struct {
	Version             types.String         `tfsdk:"version"`
	SchematicID         types.String         `tfsdk:"schematic_id"`
	ImageFactoryURL     types.String         `tfsdk:"image_factory_url"`
	InstallerRepository types.String         `tfsdk:"installer_repository"`
	ImageFactoryCA      types.String         `tfsdk:"image_factory_ca"`
	Sysctls             types.Map            `tfsdk:"sysctls"`
	RegistryMirrors     jsontypes.Normalized `tfsdk:"registry_mirrors"`
}

func (m *kubernetesNodesModel) expand(ctx context.Context) (*client.Application, diag.Diagnostics) {
	spec, diags := m.expandSpec(ctx)
	if diags.HasError() {
		return nil, diags
	}

	talos, talosDiags := expandK8sNodesTalos(ctx, m.Talos)
	diags.Append(talosDiags...)
	diags.Append(m.validateConfig()...)

	if diags.HasError() {
		return nil, diags
	}

	spec["cluster"], spec[specTalos] = m.Cluster.ValueString(), talos

	return &client.Application{
		Name:      m.Name.ValueString(),
		Namespace: m.Namespace.ValueString(),
		Spec:      spec,
	}, diags
}

// The plan-time guard reaches the pool only through this interface, so the
// binding is asserted here: renaming the method would otherwise disable the
// check silently.
var _ configValidator = (*kubernetesNodesResourceModel)(nil)

// validateConfig enforces the pool's naming rule. The chart derives the pool
// name by stripping the parent cluster from the release name and calls fail when
// the prefix is missing, which lands as a HelmRelease that can never install.
//
// It runs while the plan is built, which is what makes it useful: by default a
// replacement destroys the pool before Create runs, so a check that waited for
// Create would fire with the old pool already torn down. Values that are still
// unknown at plan time are left to the apply-time call in expand.
func (m *kubernetesNodesModel) validateConfig() diag.Diagnostics {
	var diags diag.Diagnostics

	if !m.Name.IsUnknown() && !m.Cluster.IsUnknown() {
		name, cluster := m.Name.ValueString(), m.Cluster.ValueString()

		prefix := cluster + "-"
		if cluster != "" && (!strings.HasPrefix(name, prefix) || len(name) <= len(prefix)) {
			diags.AddError(
				"Invalid KubernetesNodes name",
				"name must be \""+cluster+"-<pool>\" so the pool attaches to cluster \""+cluster+"\", got \""+name+"\".",
			)
		}
	}

	return diags
}

func (m *kubernetesNodesModel) validatePlan(ctx context.Context, config tfsdk.Config, _ tfsdk.State) diag.Diagnostics {
	var diags diag.Diagnostics

	if m.RouteTable.ValueString() == "" {
		return diags
	}

	var (
		table   types.String
		network types.Object
	)

	diags.Append(config.GetAttribute(ctx, path.Root("route_table"), &table)...)
	diags.Append(config.GetAttribute(ctx, path.Root("network"), &network)...)

	if diags.HasError() || table.IsNull() && network.IsNull() || network.IsUnknown() {
		return diags
	}

	name, _ := m.Network.Attributes()[attrName].(types.String)
	if configured, _ := network.Attributes()[attrName].(types.String); name.IsUnknown() && configured.IsUnknown() {
		return diags
	}

	if name.ValueString() == "" {
		diags.AddAttributeError(path.Root("route_table"), "Missing network", "A named route_table requires a name in network.")
	}

	return diags
}

// expandK8sNodesTalos renders the talos block into a spec submap. Unset fields
// are left out: the chart's own image factory URL, schematic, and Talos release
// move with the Cozystack release, so pinning them here would freeze a pool on
// whatever those values happened to be when the config was written.
func expandK8sNodesTalos(ctx context.Context, obj types.Object) (map[string]any, diag.Diagnostics) {
	var diags diag.Diagnostics

	out := map[string]any{}

	if obj.IsNull() || obj.IsUnknown() {
		return out, diags
	}

	var data k8sNodesTalosData

	diags.Append(obj.As(ctx, &data, basetypes.ObjectAsOptions{})...)

	if diags.HasError() {
		return out, diags
	}

	setOptionalString(out, attrVersion, data.Version)
	setOptionalString(out, "schematicID", data.SchematicID)
	setOptionalString(out, "imageFactoryURL", data.ImageFactoryURL)
	setOptionalString(out, "installerRepository", data.InstallerRepository)
	setOptionalString(out, "imageFactoryCA", data.ImageFactoryCA)

	if !data.Sysctls.IsNull() && !data.Sysctls.IsUnknown() {
		sysctls := make(map[string]any, len(data.Sysctls.Elements()))
		for name, value := range data.Sysctls.Elements() {
			text, _ := value.(types.String)
			sysctls[name] = text.ValueString()
		}

		out["sysctls"] = sysctls
	}

	if !data.RegistryMirrors.IsNull() && !data.RegistryMirrors.IsUnknown() {
		mirrors, mirrorDiags := decodeK8sNodesRegistryMirrors(data.RegistryMirrors)
		diags.Append(mirrorDiags...)

		if mirrorDiags.HasError() {
			return out, diags
		}

		out["registryMirrors"] = mirrors
	}

	return out, diags
}

func decodeK8sNodesRegistryMirrors(value jsontypes.Normalized) (map[string]any, diag.Diagnostics) {
	var diags diag.Diagnostics

	var mirrors map[string]any
	if err := json.Unmarshal([]byte(value.ValueString()), &mirrors); err != nil || mirrors == nil {
		diags.AddError("Invalid talos.registry_mirrors",
			"registry_mirrors must be a JSON object mapping a registry host to its mirror settings.")
	}

	return mirrors, diags
}

func (m *kubernetesNodesModel) flatten(app *client.Application) diag.Diagnostics {
	diags := m.flattenSpec(context.Background(), app.Spec)

	m.ID = types.StringValue(app.Namespace + "/" + app.Name)
	m.Name = types.StringValue(app.Name)
	m.Namespace = types.StringValue(app.Namespace)
	m.Cluster = types.StringValue(specString(app.Spec, "cluster"))
	m.Ready = types.BoolValue(app.Status.Ready)
	m.ChartVersion = types.StringValue(app.Status.Version)
	m.UID = types.StringValue(app.UID)

	talos, talosDiags := flattenSpecObject(app.Spec[specTalos], k8sNodesTalosObjectType(),
		func(fields map[string]any) map[string]attr.Value {
			return map[string]attr.Value{
				"version":              specStringOrNull(fields, attrVersion),
				"schematic_id":         specStringOrNull(fields, "schematicID"),
				"image_factory_url":    specStringOrNull(fields, "imageFactoryURL"),
				"installer_repository": specStringOrNull(fields, "installerRepository"),
				"image_factory_ca":     specStringOrNull(fields, "imageFactoryCA"),
				"sysctls":              specStringMapOrNull(fields["sysctls"]),
				"registry_mirrors":     specJSONOrNull(fields["registryMirrors"], &diags),
			}
		})
	diags.Append(talosDiags...)

	m.Talos = talos

	return diags
}

// specStringMapOrNull reads a string map, keeping a present empty map empty.
func specStringMapOrNull(raw any) types.Map {
	entries, ok := raw.(map[string]any)
	if !ok {
		return types.MapNull(types.StringType)
	}

	elements := make(map[string]attr.Value, len(entries))
	for name, value := range entries {
		text, _ := value.(string)
		elements[name] = types.StringValue(text)
	}

	return types.MapValueMust(types.StringType, elements)
}

func specJSONOrNull(raw any, diags *diag.Diagnostics) jsontypes.Normalized {
	if raw == nil {
		return jsontypes.NewNormalizedNull()
	}

	encoded, err := json.Marshal(raw)
	if err != nil {
		diags.AddError("Unable to encode a spec document", err.Error())

		return jsontypes.NewNormalizedNull()
	}

	return jsontypes.NewNormalizedValue(string(encoded))
}

// flattenSpecObject builds a single nested object from a spec submap,
// delegating field conversion to build. An absent or empty submap flattens to
// null so an unset block does not drift.
func flattenSpecObject(
	raw any,
	objectType map[string]attr.Type,
	build func(map[string]any) map[string]attr.Value,
) (types.Object, diag.Diagnostics) {
	fields, ok := raw.(map[string]any)
	if !ok || len(fields) == 0 {
		return types.ObjectNull(objectType), nil
	}

	return types.ObjectValue(objectType, build(fields))
}
