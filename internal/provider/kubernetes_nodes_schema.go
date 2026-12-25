package provider

import (
	"context"
	"maps"

	"github.com/hashicorp/terraform-plugin-framework-jsontypes/jsontypes"
	"github.com/hashicorp/terraform-plugin-framework-validators/mapvalidator"
	"github.com/hashicorp/terraform-plugin-framework-validators/objectvalidator"
	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	dsschema "github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/path"
	rschema "github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/objectplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
)

const k8sNodesNameDescription = "Node pool name (`metadata.name`). Must be `<cluster>-<pool>`, where `<cluster>` " +
	"matches the `cluster` attribute and `<pool>` names the pool — `demo-md1` for pool `md1` of cluster `demo`. " +
	"Immutable."

func k8sNodesClusterAttribute() rschema.StringAttribute {
	return rschema.StringAttribute{
		Required:      true,
		Validators:    []validator.String{stringvalidator.LengthAtLeast(1)},
		PlanModifiers: []planmodifier.String{stringplanmodifier.RequiresReplace()},
		MarkdownDescription: "Name of the parent `cozystack_kubernetes` cluster in the same namespace this " +
			"pool attaches to. A pool cannot be rewired to another cluster in place. Immutable.",
	}
}

func requiresSibling(name string) validator.String {
	return stringvalidator.AlsoRequires(path.MatchRelative().AtParent().AtName(name))
}

func conflictsWithSibling(name string) validator.Object {
	return objectvalidator.ConflictsWith(path.MatchRelative().AtParent().AtName(name))
}

// imageSources keeps the stored image sources of a pool, of which at most one
// may be set.
type imageSources struct{ planmodifier.Object }

func oneImageSource() imageSources {
	return imageSources{objectplanmodifier.UseNonNullStateForUnknown()}
}

func (imageSources) exclusiveMembers() {}

// droppedForSibling is for one of two blocks that exclude each other: left out
// of the configuration, the block plans null when the configuration sets the
// other one, so that a kept value does not end up next to it in the spec.
// While the other one is not known yet, it can still resolve to null, so the
// block stays unknown.
type droppedForSibling string

func (droppedForSibling) Description(context.Context) string {
	return "plans null when the configuration sets the other block instead, unknown while that one is not known yet"
}

func (m droppedForSibling) MarkdownDescription(ctx context.Context) string { return m.Description(ctx) }

func (m droppedForSibling) PlanModifyObject(ctx context.Context, req planmodifier.ObjectRequest, resp *planmodifier.ObjectResponse) {
	if !req.ConfigValue.IsNull() {
		return
	}

	var sibling types.Object

	resp.Diagnostics.Append(req.Config.GetAttribute(ctx, req.Path.ParentPath().AtName(string(m)), &sibling)...)

	switch {
	case sibling.IsUnknown():
		resp.PlanValue = types.ObjectUnknown(req.PlanValue.AttributeTypes(ctx))
	case !sibling.IsNull():
		resp.PlanValue = types.ObjectNull(req.PlanValue.AttributeTypes(ctx))
	}
}

func k8sNodesTalosAttribute() rschema.SingleNestedAttribute {
	return rschema.SingleNestedAttribute{
		Optional: true,
		MarkdownDescription: "Talos worker configuration for this pool. A field that is not set stays out of the " +
			"spec and follows the platform: the chart default of the installed Cozystack release applies, and a " +
			"Cozystack upgrade can change it. Removing a field returns it to that default. The plan does not show a " +
			"value set outside Terraform for a field the configuration leaves out, and the next update drops it.\n\n" +
			"An import reads every value the server returns into state, the chart defaults included. The first plan " +
			"then shows a removal for each field the configuration leaves out, and applying it pins none of them: " +
			"the field leaves the spec and follows the platform. Copy an override the pool has to keep into the " +
			"configuration before that apply.",
		Attributes: map[string]rschema.Attribute{
			attrVersion: k8sNodesChartField("Talos release, written to `talos.version`."),
			"schematic_id": k8sNodesChartField("Talos image-factory schematic ID, written to " +
				"`talos.schematicID`."),
			"image_factory_url": k8sNodesChartField("Base URL of the Talos Image Factory, written to " +
				"`talos.imageFactoryURL`. No trailing slash."),
			"installer_repository": k8sNodesChartField("OCI repository prefix for the Talos installer image, " +
				"written to `talos.installerRepository` and resolved as `<installer_repository>/<schematic>:<release>` " +
				"for the schematic and release the pool resolves, an `os_image` override included. No trailing " +
				"slash."),
			"image_factory_ca": k8sNodesChartField("Complete PEM certificate block(s), written to " +
				"`talos.imageFactoryCA`."),
			"sysctls": rschema.MapAttribute{
				Optional:    true,
				ElementType: types.StringType,
				Validators:  []validator.Map{mapvalidator.NoNullValues()},
				MarkdownDescription: "Sysctl overrides, written to `talos.sysctls` and rendered into Talos " +
					"`machine.sysctls` on this pool's workers, such as `{ \"user.max_user_namespaces\" = \"11255\" }`. Adding, changing, or " +
					"removing an override rolls the pool's workers.",
			},
			"registry_mirrors": rschema.StringAttribute{
				Optional:   true,
				CustomType: jsontypes.NormalizedType{},
				Validators: []validator.String{jsonObject()},
				MarkdownDescription: "Talos `machine.registries.mirrors` for the workers, as a JSON object keyed " +
					"by registry host, written to `talos.registryMirrors`, such as " +
					"`jsonencode({ \"ghcr.io\" = { endpoints = [\"https://mirror.example.com\"] } })`.",
			},
		},
	}
}

// k8sNodesChartField returns a field of a chart-owned nested block. It is
// optional and deliberately not computed: the value the server resolves for an
// unset field must not reach state, or the next update would write it back as
// an explicit spec key and pin the pool to it.
func k8sNodesChartField(description string) rschema.StringAttribute {
	return rschema.StringAttribute{Optional: true, MarkdownDescription: description}
}

func kubernetesNodesSchema() rschema.Schema {
	attributes := identityResourceAttributes(k8sNodesNameDescription)
	attributes["cluster"] = k8sNodesClusterAttribute()
	attributes["talos"] = k8sNodesTalosAttribute()

	maps.Copy(attributes, statusResourceAttributes())
	maps.Copy(attributes, waitBehaviorAttributes())

	return genKubernetesNodesSchema(attributes)
}

func kubernetesNodesDataSourceSchema() dsschema.Schema {
	attributes := identityDataSourceAttributes("Node pool name (`<cluster>-<pool>`).")

	maps.Copy(attributes, statusDataSourceAttributes())

	return genKubernetesNodesDataSourceSchema(attributes)
}
