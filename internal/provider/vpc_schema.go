package provider

import (
	"maps"

	"github.com/hashicorp/terraform-plugin-framework-validators/listvalidator"
	dsschema "github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	rschema "github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
)

func vpcSubnetsResourceAttribute() rschema.ListNestedAttribute {
	return rschema.ListNestedAttribute{
		Optional:            true,
		MarkdownDescription: "Subnets of the VPC.",
		NestedObject: rschema.NestedAttributeObject{
			Attributes: map[string]rschema.Attribute{
				"name": rschema.StringAttribute{Required: true, MarkdownDescription: "Subnet name."},
				"cidr": rschema.StringAttribute{
					Optional:            true,
					MarkdownDescription: "IP address range (CIDR). While unset, the key is left out of the subnet.",
				},
				"allow_subnets": rschema.ListAttribute{
					Optional: true, ElementType: types.StringType,
					Validators: []validator.List{listvalidator.NoNullValues()},
					MarkdownDescription: "Source CIDRs written to the subnet's `allowSubnets`. While unset, the key is " +
						"left out of the subnet.",
				},
			},
		},
	}
}

func vpcPeersResourceAttribute() rschema.ListNestedAttribute {
	return rschema.ListNestedAttribute{
		Optional:            true,
		MarkdownDescription: "VPC peering connections (bidirectional declaration required).",
		NestedObject: rschema.NestedAttributeObject{
			Attributes: map[string]rschema.Attribute{
				"tenant_namespace": rschema.StringAttribute{Required: true, MarkdownDescription: "Namespace of the remote tenant."},
				"vpc_name":         rschema.StringAttribute{Required: true, MarkdownDescription: "Logical name of the remote VPC."},
			},
		},
	}
}

func vpcRoutesResourceAttribute() rschema.ListNestedAttribute {
	return rschema.ListNestedAttribute{
		Optional:            true,
		MarkdownDescription: "Static routes for the VPC.",
		NestedObject: rschema.NestedAttributeObject{
			Attributes: map[string]rschema.Attribute{
				"cidr":        rschema.StringAttribute{Required: true, MarkdownDescription: "Destination CIDR."},
				"next_hop_ip": rschema.StringAttribute{Required: true, MarkdownDescription: "Next hop IP address."},
			},
		},
	}
}

func vpcSchema() rschema.Schema {
	attributes := identityResourceAttributes("VirtualPrivateCloud instance name (`metadata.name`). Immutable.")

	maps.Copy(attributes, map[string]rschema.Attribute{
		"subnets": vpcSubnetsResourceAttribute(),
		"peers":   vpcPeersResourceAttribute(),
		"routes":  vpcRoutesResourceAttribute(),
	})
	maps.Copy(attributes, statusResourceAttributes())
	maps.Copy(attributes, waitBehaviorAttributes())

	return genVpcSchema(attributes)
}

func vpcDataSourceSchema() dsschema.Schema {
	attributes := identityDataSourceAttributes("VirtualPrivateCloud instance name.")

	maps.Copy(attributes, statusDataSourceAttributes())

	return genVpcDataSourceSchema(attributes)
}
