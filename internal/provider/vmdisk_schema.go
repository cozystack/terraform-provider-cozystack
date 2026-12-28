package provider

import (
	"context"
	"maps"

	dsschema "github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	rschema "github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
)

func vmdiskSchema() rschema.Schema {
	attributes := identityResourceAttributes("VMDisk instance name (`metadata.name`). Immutable.")
	attributes[attrSchedulingClass] = appSchedulingClassAttribute()

	maps.Copy(attributes, statusResourceAttributes())
	maps.Copy(attributes, waitBehaviorAttributes())

	wait, _ := attributes["wait_for_ready"].(rschema.BoolAttribute)
	wait.MarkdownDescription = "Block on create/update until the `Ready` condition is true and, where Cozystack reports the " +
		"`WorkloadsReady` condition, until that one is true too: from Cozystack v1.7.0 on, it stays false while the content of " +
		"the disk is imported or cloned, which `ready` does not show. A disk with `source.upload` is not waited for beyond " +
		"`Ready`, because the upload starts once the disk exists. Raise `wait_timeout` for a large image: " +
		"after a create that times out, the next apply replaces the disk. " + updateWritesDescription
	attributes["wait_for_ready"] = wait

	return genVmdiskSchema(attributes)
}

func vmdiskDataSourceSchema() dsschema.Schema {
	attributes := identityDataSourceAttributes("VMDisk instance name.")

	maps.Copy(attributes, statusDataSourceAttributes())

	return genVmdiskDataSourceSchema(attributes)
}

// vmdiskSource treats the source of a disk as one immutable value. It plans a
// configured source as written, without the stored siblings the framework
// proposes beside it, and keeps the stored one when the configuration names
// none.
type vmdiskSource struct{}

func (vmdiskSource) exclusiveMembers() {}

func (vmdiskSource) Description(context.Context) string {
	return "takes at most one source, keeps the stored one when none is configured and replaces the disk when a known one differs, " +
		"except for an upload over an empty source"
}

func (m vmdiskSource) MarkdownDescription(ctx context.Context) string { return m.Description(ctx) }

func (m vmdiskSource) ValidateObject(_ context.Context, req validator.ObjectRequest, resp *validator.ObjectResponse) {
	configured := 0

	for _, source := range req.ConfigValue.Attributes() {
		if !source.IsNull() && !source.IsUnknown() {
			configured++
		}
	}

	if configured > 1 {
		resp.Diagnostics.AddAttributeError(req.Path, "Several disk sources",
			"A disk has one source: set at most one of disk, http, image and upload.")
	}
}

func (vmdiskSource) PlanModifyObject(ctx context.Context, req planmodifier.ObjectRequest, resp *planmodifier.ObjectResponse) {
	if req.ConfigValue.IsUnknown() {
		return
	}

	if !namesVMDiskSource(req.ConfigValue) {
		if !req.StateValue.IsNull() {
			resp.PlanValue = req.StateValue
		} else if !req.ConfigValue.IsNull() {
			resp.PlanValue = req.ConfigValue
		}

		return
	}

	resp.PlanValue = req.ConfigValue

	raw, err := req.ConfigValue.ToTerraformValue(ctx)
	if err != nil {
		resp.Diagnostics.AddAttributeError(req.Path, "Disk source", err.Error())

		return
	}

	// An unknown source may turn out to be the stored one, so it plans an update
	// and not the loss of the disk. Terraform plans again before the apply, once
	// the source is known, and stops at a replacement the plan did not show.
	//
	// An uploaded disk can hold an empty source in its spec. Writing the upload
	// back repairs it, and the chart refuses it for a disk that is really blank,
	// so neither case loses data.
	repairsUpload := !req.ConfigValue.Attributes()["upload"].IsNull() && !namesVMDiskSource(req.StateValue)
	resp.RequiresReplace = !req.State.Raw.IsNull() && raw.IsFullyKnown() &&
		!req.ConfigValue.Equal(req.StateValue) && !repairsUpload
}

func namesVMDiskSource(source types.Object) bool {
	for _, value := range source.Attributes() {
		if !value.IsNull() {
			return true
		}
	}

	return false
}
