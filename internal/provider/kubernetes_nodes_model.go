package provider

import (
	"context"
	"encoding/json"
	"strings"

	"github.com/cozystack/terraform-provider-cozystack/internal/client"
	"github.com/hashicorp/terraform-plugin-framework-jsontypes/jsontypes"
	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-framework/types/basetypes"
)

// kubernetesNodesModel maps the cozystack_kubernetes_nodes schema to Go types.
// A pool is a worker node group of a cozystack_kubernetes cluster.
type kubernetesNodesModel struct {
	ID                   types.String `tfsdk:"id"`
	Name                 types.String `tfsdk:"name"`
	Namespace            types.String `tfsdk:"namespace"`
	Cluster              types.String `tfsdk:"cluster"`
	StorageClass         types.String `tfsdk:"storage_class"`
	MinReplicas          types.Int64  `tfsdk:"min_replicas"`
	MaxReplicas          types.Int64  `tfsdk:"max_replicas"`
	InstanceType         types.String `tfsdk:"instance_type"`
	DiskSize             types.String `tfsdk:"disk_size"`
	Roles                types.List   `tfsdk:"roles"`
	Resources            types.Object `tfsdk:"resources"`
	Gpus                 types.List   `tfsdk:"gpus"`
	Kubelet              types.Object `tfsdk:"kubelet"`
	MaxUnhealthy         types.String `tfsdk:"max_unhealthy"`
	NodeStartupTimeout   types.String `tfsdk:"node_startup_timeout"`
	MaxNodeProvisionTime types.String `tfsdk:"max_node_provision_time"`
	ReadyUnknownTimeout  types.String `tfsdk:"ready_unknown_timeout"`
	ReadyFalseTimeout    types.String `tfsdk:"ready_false_timeout"`
	LogSerialConsole     types.Bool   `tfsdk:"log_serial_console"`
	PodCPULimit          types.String `tfsdk:"pod_cpu_limit"`
	PodCPURequest        types.String `tfsdk:"pod_cpu_request"`
	MaxUnavailable       types.Int64  `tfsdk:"max_unavailable"`
	Network              types.Object `tfsdk:"network"`
	RouteTable           types.String `tfsdk:"route_table"`
	KernelModules        types.List   `tfsdk:"kernel_modules"`
	OSImage              types.Object `tfsdk:"os_image"`
	Version              types.String `tfsdk:"version"`
	Talos                types.Object `tfsdk:"talos"`
	Ready                types.Bool   `tfsdk:"ready"`
	ChartVersion         types.String `tfsdk:"chart_version"`
	UID                  types.String `tfsdk:"uid"`
}

type kubernetesNodesResourceModel struct {
	kubernetesNodesModel

	WaitForReady types.Bool   `tfsdk:"wait_for_ready"`
	WaitTimeout  types.String `tfsdk:"wait_timeout"`
}

func (m *kubernetesNodesResourceModel) waitConfig() (types.Bool, types.String) {
	return m.WaitForReady, m.WaitTimeout
}

// flatten keeps the chart-owned fields out of the resource's state.
//
// The aggregated API resolves the chart's defaults into the spec on every read,
// so the server answers with a populated `talos` and `kubelet` even for a pool
// that set neither. Storing what it returns would make the next update write
// those values back as explicit spec keys, freezing the pool on the Talos
// release that was current the day it was created.
// A field the configuration left unset therefore stays null here.
//
// A data source has the opposite job, reporting the values the server resolved,
// so this override is on the resource model alone and the base flatten still
// reports everything the server sent.
//
// The read that follows terraform import is the exception. It is the one call
// that must capture what the pool already has — masking there would hide an
// existing Talos override from the plan and let the next update, which
// replaces the spec whole, delete it. That read is identifiable: ImportState
// writes only the identity, so id is still null, while create leaves it unknown
// and every later call has it known.
//
// Create masks more, not less. The apiserver fills a new object's spec from the
// installation's application defaults before storing it, so the create response
// can carry keys the plan left null, and Terraform rejects an apply whose result
// differs from a planned value. A null the plan held therefore stays null on
// create; for each attribute the created branch masks, the next refresh reads
// the stored value, and the plan shows it as the removal that the next update,
// which replaces the spec whole, would make.
func (m *kubernetesNodesResourceModel) flatten(app *client.Application) diag.Diagnostics {
	imported, created := m.ID.IsNull(), m.ID.IsUnknown()

	planned := m.kubernetesNodesModel

	diags := m.kubernetesNodesModel.flatten(app)

	m.Roles = keepConfiguredList(planned.Roles, m.Roles, types.StringType)
	m.Gpus = keepConfiguredList(planned.Gpus, m.Gpus, types.ObjectType{AttrTypes: vmGpuObjectType()})

	if imported {
		return diags
	}

	if created {
		keepPlannedNull(planned.Roles, &m.Roles)
		keepPlannedNull(planned.Gpus, &m.Gpus)
		keepPlannedNull(planned.Resources, &m.Resources)
		keepPlannedNull(planned.PodCPULimit, &m.PodCPULimit)
		keepPlannedNull(planned.PodCPURequest, &m.PodCPURequest)
		keepPlannedNull(planned.MaxUnavailable, &m.MaxUnavailable)
		keepPlannedNull(planned.Network, &m.Network)
		keepPlannedNull(planned.KernelModules, &m.KernelModules)
		keepPlannedNull(planned.OSImage, &m.OSImage)
	}

	// An os_image with neither source sends the empty object the chart also
	// defaults an unset one to, so the read cannot tell them apart.
	if m.OSImage.IsNull() && k8sNodesOSImageWithoutSource(planned.OSImage) {
		m.OSImage = planned.OSImage
	}

	m.Kubelet = keepConfiguredFields(planned.Kubelet, m.Kubelet, k8sNodesKubeletObjectType(), &diags)
	m.Talos = keepConfiguredFields(planned.Talos, m.Talos, k8sNodesTalosObjectType(), &diags)

	return diags
}

func keepPlannedNull[T attr.Value](planned T, resolved *T) {
	if planned.IsNull() {
		*resolved = planned
	}
}

// keepConfiguredList drops a resolved list the configuration did not ask for.
// The chart defaults both lists to empty, so an empty resolved list is the
// server echoing "unset" and is dropped either way; a populated one is real
// state, which is what lets an import capture the roles and GPUs a pool has.
func keepConfiguredList(configured, resolved types.List, elementType attr.Type) types.List {
	if configured.IsNull() && len(resolved.Elements()) == 0 {
		return types.ListNull(elementType)
	}

	return resolved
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

func k8sNodesKubeletObjectType() map[string]attr.Type {
	return map[string]attr.Type{
		"eviction_hard_memory":   types.StringType,
		"eviction_soft_memory":   types.StringType,
		"kube_reserved_cpu":      types.StringType,
		"kube_reserved_memory":   types.StringType,
		"system_reserved_cpu":    types.StringType,
		"system_reserved_memory": types.StringType,
	}
}

type k8sNodesKubeletData struct {
	EvictionHardMemory   types.String `tfsdk:"eviction_hard_memory"`
	EvictionSoftMemory   types.String `tfsdk:"eviction_soft_memory"`
	KubeReservedCPU      types.String `tfsdk:"kube_reserved_cpu"`
	KubeReservedMemory   types.String `tfsdk:"kube_reserved_memory"`
	SystemReservedCPU    types.String `tfsdk:"system_reserved_cpu"`
	SystemReservedMemory types.String `tfsdk:"system_reserved_memory"`
}

func k8sNodesNetworkObjectType() map[string]attr.Type {
	return map[string]attr.Type{attrName: types.StringType}
}

func k8sNodesKernelModuleObjectType() map[string]attr.Type {
	return map[string]attr.Type{attrName: types.StringType, "parameters": types.ListType{ElemType: types.StringType}}
}

type k8sNodesKernelModuleData struct {
	Name       types.String `tfsdk:"name"`
	Parameters types.List   `tfsdk:"parameters"`
}

func expandK8sNodesKernelModule(module k8sNodesKernelModuleData) map[string]any {
	out := map[string]any{attrName: module.Name.ValueString()}

	if !module.Parameters.IsNull() && !module.Parameters.IsUnknown() {
		parameters := make([]any, 0, len(module.Parameters.Elements()))
		for _, parameter := range module.Parameters.Elements() {
			text, _ := parameter.(types.String)
			parameters = append(parameters, text.ValueString())
		}

		out["parameters"] = parameters
	}

	return out
}

func k8sNodesBuiltinObjectType() map[string]attr.Type {
	return map[string]attr.Type{"schematic_id": types.StringType, attrVersion: types.StringType}
}

func k8sNodesFactoryObjectType() map[string]attr.Type {
	return map[string]attr.Type{
		"image_factory_url": types.StringType, "schematic_id": types.StringType, attrVersion: types.StringType,
	}
}

func k8sNodesOSImageObjectType() map[string]attr.Type {
	return map[string]attr.Type{
		"builtin": types.ObjectType{AttrTypes: k8sNodesBuiltinObjectType()},
		"factory": types.ObjectType{AttrTypes: k8sNodesFactoryObjectType()},
	}
}

func k8sNodesOSImageKeys() map[string]string {
	return map[string]string{"image_factory_url": "imageFactoryURL", "schematic_id": "schematicID", attrVersion: attrVersion}
}

// expandK8sNodesOSImage renders os_image into the osImage spec value. A source
// is written whenever it is set, empty included: the chart tells a present
// empty source from an absent one.
func expandK8sNodesOSImage(image types.Object) (map[string]any, bool) {
	if image.IsNull() || image.IsUnknown() {
		return nil, false
	}

	out := map[string]any{}

	for branch, value := range image.Attributes() {
		source, _ := value.(types.Object)
		if source.IsNull() || source.IsUnknown() {
			continue
		}

		fields := map[string]any{}

		for name, field := range source.Attributes() {
			text, _ := field.(types.String)
			setOptionalString(fields, k8sNodesOSImageKeys()[name], text)
		}

		out[branch] = fields
	}

	return out, true
}

// flattenK8sNodesOSImage reads osImage back, keeping a present source non-null
// even when it is empty. The chart's empty default flattens to null.
func flattenK8sNodesOSImage(raw any) (types.Object, diag.Diagnostics) {
	var diags diag.Diagnostics

	image, ok := raw.(map[string]any)
	if !ok || len(image) == 0 {
		return types.ObjectNull(k8sNodesOSImageObjectType()), diags
	}

	branches := map[string]attr.Value{}

	for branch, branchType := range k8sNodesOSImageObjectType() {
		objectType, _ := branchType.(types.ObjectType)

		source, present := image[branch].(map[string]any)
		if !present {
			branches[branch] = types.ObjectNull(objectType.AttrTypes)

			continue
		}

		fields := map[string]attr.Value{}
		for name := range objectType.AttrTypes {
			fields[name] = specStringOrNull(source, k8sNodesOSImageKeys()[name])
		}

		object, objectDiags := types.ObjectValue(objectType.AttrTypes, fields)
		diags.Append(objectDiags...)

		branches[branch] = object
	}

	value, valueDiags := types.ObjectValue(k8sNodesOSImageObjectType(), branches)
	diags.Append(valueDiags...)

	return value, diags
}

func k8sNodesOSImageWithoutSource(image types.Object) bool {
	if image.IsNull() || image.IsUnknown() {
		return false
	}

	for _, source := range image.Attributes() {
		if !source.IsNull() {
			return false
		}
	}

	return true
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
	var diags diag.Diagnostics

	resources, resourceDiags := expandResources(ctx, m.Resources)
	diags.Append(resourceDiags...)

	kubelet, kubeletDiags := expandK8sNodesKubelet(ctx, m.Kubelet)
	diags.Append(kubeletDiags...)

	talos, talosDiags := expandK8sNodesTalos(ctx, m.Talos)
	diags.Append(talosDiags...)

	diags.Append(m.validateConfig()...)

	spec := map[string]any{
		"cluster":        m.Cluster.ValueString(),
		specStorageClass: m.StorageClass.ValueString(),
		"minReplicas":    m.MinReplicas.ValueInt64(),
		"maxReplicas":    m.MaxReplicas.ValueInt64(),
		"instanceType":   m.InstanceType.ValueString(),
		"diskSize":       m.DiskSize.ValueString(),
		attrResources:    resources,
		"kubelet":        kubelet,
		"maxUnhealthy":   m.MaxUnhealthy.ValueString(),
		attrVersion:      m.Version.ValueString(),
		"talos":          talos,
	}

	m.expandOptionalFields(spec)

	diags.Append(setOptionalStringList(ctx, spec, "roles", m.Roles)...)

	// A pool's GPU entries have the same {name} shape as a VM instance's — the
	// nodes are KubeVirt VMs — so the VM object type and decode struct are reused.
	diags.Append(setOptionalObjectList(ctx, spec, "gpus", m.Gpus, func(gpu vmNameData) map[string]any {
		return map[string]any{attrName: gpu.Name.ValueString()}
	})...)
	diags.Append(setOptionalObjectList(ctx, spec, "kernelModules", m.KernelModules, expandK8sNodesKernelModule)...)

	if diags.HasError() {
		return nil, diags
	}

	return &client.Application{
		Name:      m.Name.ValueString(),
		Namespace: m.Namespace.ValueString(),
		Spec:      spec,
	}, diags
}

// expandOptionalFields writes each optional top-level field it handles only
// when it is set.
func (m *kubernetesNodesModel) expandOptionalFields(spec map[string]any) {
	setOptionalString(spec, "nodeStartupTimeout", m.NodeStartupTimeout)
	setOptionalString(spec, "maxNodeProvisionTime", m.MaxNodeProvisionTime)
	setOptionalString(spec, "readyUnknownTimeout", m.ReadyUnknownTimeout)
	setOptionalString(spec, "readyFalseTimeout", m.ReadyFalseTimeout)
	setOptionalString(spec, "podCpuLimit", m.PodCPULimit)
	setOptionalString(spec, "podCpuRequest", m.PodCPURequest)
	setOptionalString(spec, "routeTable", m.RouteTable)

	if !m.Network.IsNull() && !m.Network.IsUnknown() {
		network := map[string]any{}
		if name, ok := m.Network.Attributes()[attrName].(types.String); ok {
			setOptionalString(network, attrName, name)
		}

		spec["network"] = network
	}

	if !m.LogSerialConsole.IsNull() && !m.LogSerialConsole.IsUnknown() {
		spec["logSerialConsole"] = m.LogSerialConsole.ValueBool()
	}

	if !m.MaxUnavailable.IsNull() && !m.MaxUnavailable.IsUnknown() {
		spec["maxUnavailable"] = m.MaxUnavailable.ValueInt64()
	}

	if image, ok := expandK8sNodesOSImage(m.OSImage); ok {
		spec["osImage"] = image
	}
}

// The plan-time guard reaches the pool only through this interface, so the
// binding is asserted here: renaming the method would otherwise disable the
// check silently.
var _ configValidator = (*kubernetesNodesResourceModel)(nil)

// validateConfig enforces the pool's naming rule. The chart derives the pool
// name by stripping the parent cluster from the release name and calls fail when
// the prefix is missing, which lands as a HelmRelease that can never install.
//
// It also refuses a talos.registry_mirrors that is not a JSON object.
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

	if mirrors, ok := m.Talos.Attributes()["registry_mirrors"].(jsontypes.Normalized); ok &&
		!mirrors.IsNull() && !mirrors.IsUnknown() {
		_, mirrorDiags := decodeK8sNodesRegistryMirrors(mirrors)
		diags.Append(mirrorDiags...)
	}

	return diags
}

// expandK8sNodesKubelet renders the kubelet block into a spec submap. Unset
// fields are left out so the chart keeps computing them from the instance type.
func expandK8sNodesKubelet(ctx context.Context, obj types.Object) (map[string]any, diag.Diagnostics) {
	var diags diag.Diagnostics

	out := map[string]any{}

	if obj.IsNull() || obj.IsUnknown() {
		return out, diags
	}

	var data k8sNodesKubeletData

	diags.Append(obj.As(ctx, &data, basetypes.ObjectAsOptions{})...)

	if diags.HasError() {
		return out, diags
	}

	setOptionalString(out, "evictionHardMemory", data.EvictionHardMemory)
	setOptionalString(out, "evictionSoftMemory", data.EvictionSoftMemory)
	setOptionalString(out, "kubeReservedCpu", data.KubeReservedCPU)
	setOptionalString(out, "kubeReservedMemory", data.KubeReservedMemory)
	setOptionalString(out, "systemReservedCpu", data.SystemReservedCPU)
	setOptionalString(out, "systemReservedMemory", data.SystemReservedMemory)

	return out, diags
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
	var diags diag.Diagnostics

	m.ID = types.StringValue(app.Namespace + "/" + app.Name)
	m.Name = types.StringValue(app.Name)
	m.Namespace = types.StringValue(app.Namespace)
	m.Cluster = types.StringValue(specString(app.Spec, "cluster"))
	m.StorageClass = types.StringValue(specString(app.Spec, specStorageClass))
	m.MinReplicas = types.Int64Value(specInt64(app.Spec, "minReplicas"))
	m.MaxReplicas = types.Int64Value(specInt64(app.Spec, "maxReplicas"))
	m.InstanceType = types.StringValue(specString(app.Spec, "instanceType"))
	m.DiskSize = types.StringValue(specQuantity(app.Spec, "diskSize"))
	m.Roles = specStringListOrNull(app.Spec["roles"])
	m.MaxUnhealthy = types.StringValue(specString(app.Spec, "maxUnhealthy"))
	m.NodeStartupTimeout = types.StringValue(specString(app.Spec, "nodeStartupTimeout"))
	m.Version = types.StringValue(specString(app.Spec, attrVersion))

	resources, resourceDiags := flattenResources(app.Spec[attrResources])
	diags.Append(resourceDiags...)

	m.Resources = resources

	gpus, gpuDiags := specObjectListOrNull(app.Spec["gpus"], vmGpuObjectType(), func(gpu map[string]any) map[string]attr.Value {
		return map[string]attr.Value{attrName: types.StringValue(specString(gpu, attrName))}
	})
	diags.Append(gpuDiags...)

	m.Gpus = gpus

	diags.Append(m.flattenOptionalFields(app.Spec)...)
	diags.Append(m.flattenBlocks(app.Spec)...)

	m.Ready = types.BoolValue(app.Status.Ready)
	m.ChartVersion = types.StringValue(app.Status.Version)
	m.UID = types.StringValue(app.UID)

	return diags
}

func (m *kubernetesNodesModel) flattenOptionalFields(spec map[string]any) diag.Diagnostics {
	var diags diag.Diagnostics

	m.MaxNodeProvisionTime = specStringOrNull(spec, "maxNodeProvisionTime")
	m.ReadyUnknownTimeout = specStringOrNull(spec, "readyUnknownTimeout")
	m.ReadyFalseTimeout = specStringOrNull(spec, "readyFalseTimeout")
	m.LogSerialConsole = types.BoolValue(specBool(spec, "logSerialConsole"))
	m.PodCPULimit = specQuantityOrNull(spec, "podCpuLimit")
	m.PodCPURequest = specQuantityOrNull(spec, "podCpuRequest")
	m.RouteTable = specStringOrNull(spec, "routeTable")
	m.MaxUnavailable = types.Int64Null()

	if spec["maxUnavailable"] != nil {
		m.MaxUnavailable = types.Int64Value(specInt64(spec, "maxUnavailable"))
	}

	network, networkDiags := flattenSpecObject(spec["network"], k8sNodesNetworkObjectType(),
		func(fields map[string]any) map[string]attr.Value {
			return map[string]attr.Value{attrName: types.StringValue(specString(fields, attrName))}
		})
	diags.Append(networkDiags...)

	m.Network = network

	modules, moduleDiags := specObjectListOrNull(spec["kernelModules"], k8sNodesKernelModuleObjectType(),
		func(module map[string]any) map[string]attr.Value {
			return map[string]attr.Value{
				attrName:     types.StringValue(specString(module, attrName)),
				"parameters": specStringListOrNull(module["parameters"]),
			}
		})
	diags.Append(moduleDiags...)

	m.KernelModules = modules

	image, imageDiags := flattenK8sNodesOSImage(spec["osImage"])
	diags.Append(imageDiags...)

	m.OSImage = image

	return diags
}

// flattenBlocks reads the kubelet and talos sub-objects. Each field is
// read back presence-preserving: a key the server never stored flattens to null,
// while a key stored empty keeps its empty value, so an operator who cleared a
// field does not see it reappear as drift on the next plan.
func (m *kubernetesNodesModel) flattenBlocks(spec map[string]any) diag.Diagnostics {
	var diags diag.Diagnostics

	kubelet, kubeletDiags := flattenSpecObject(spec["kubelet"], k8sNodesKubeletObjectType(),
		func(fields map[string]any) map[string]attr.Value {
			return map[string]attr.Value{
				"eviction_hard_memory":   specStringOrNull(fields, "evictionHardMemory"),
				"eviction_soft_memory":   specStringOrNull(fields, "evictionSoftMemory"),
				"kube_reserved_cpu":      specStringOrNull(fields, "kubeReservedCpu"),
				"kube_reserved_memory":   specStringOrNull(fields, "kubeReservedMemory"),
				"system_reserved_cpu":    specStringOrNull(fields, "systemReservedCpu"),
				"system_reserved_memory": specStringOrNull(fields, "systemReservedMemory"),
			}
		})
	diags.Append(kubeletDiags...)

	m.Kubelet = kubelet

	talos, talosDiags := flattenSpecObject(spec["talos"], k8sNodesTalosObjectType(),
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

// specQuantityOrNull reads a quantity the server may return as a string or, when
// it was written as an integer, as a number.
func specQuantityOrNull(spec map[string]any, key string) types.String {
	if spec[key] == nil {
		return types.StringNull()
	}

	return types.StringValue(quantityToString(spec[key]))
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
