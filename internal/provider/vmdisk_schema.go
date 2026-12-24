package provider

import (
	"maps"

	dsschema "github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	rschema "github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/booldefault"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringdefault"
)

func vmdiskSourceResourceAttribute() rschema.SingleNestedAttribute {
	return rschema.SingleNestedAttribute{
		Required: true,
		MarkdownDescription: "Source image used to create the disk. Set exactly one of " +
			"`disk`, `http`, or `image`.",
		Attributes: map[string]rschema.Attribute{
			"disk": rschema.SingleNestedAttribute{
				Optional:            true,
				MarkdownDescription: "Clone an existing vm-disk.",
				Attributes: map[string]rschema.Attribute{
					"name": rschema.StringAttribute{Required: true, MarkdownDescription: "Name of the vm-disk to clone."},
				},
			},
			"http": rschema.SingleNestedAttribute{
				Optional:            true,
				MarkdownDescription: "Download an image from an HTTP source.",
				Attributes: map[string]rschema.Attribute{
					"url": rschema.StringAttribute{Required: true, MarkdownDescription: "URL to download the image."},
				},
			},
			"image": rschema.SingleNestedAttribute{
				Optional:            true,
				MarkdownDescription: "Use an image by name from the default collection.",
				Attributes: map[string]rschema.Attribute{
					"name": rschema.StringAttribute{Required: true, MarkdownDescription: "Name of the image to use."},
				},
			},
		},
	}
}

func vmdiskSchema() rschema.Schema {
	attributes := identityResourceAttributes("VMDisk instance name (`metadata.name`). Immutable.")
	attributes[attrSchedulingClass] = appSchedulingClassAttribute()

	maps.Copy(attributes, map[string]rschema.Attribute{
		"source": vmdiskSourceResourceAttribute(),
		"optical": rschema.BoolAttribute{
			Optional: true, Computed: true,
			Default:             booldefault.StaticBool(false),
			MarkdownDescription: "Whether the disk should be considered optical.",
		},
		"storage": rschema.StringAttribute{
			Optional: true, Computed: true,
			Default:             stringdefault.StaticString("5Gi"),
			MarkdownDescription: "Disk size allocated for the virtual machine (quantity, e.g. `5Gi`).",
		},
		attrStorageClass: storageClassAttribute("replicated"),
	})
	maps.Copy(attributes, statusResourceAttributes())
	maps.Copy(attributes, waitBehaviorAttributes())

	return genVmdiskSchema(attributes)
}

func vmdiskDataSourceSchema() dsschema.Schema {
	attributes := identityDataSourceAttributes("VMDisk instance name.")

	maps.Copy(attributes, statusDataSourceAttributes())

	return genVmdiskDataSourceSchema(attributes)
}
