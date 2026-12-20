package provider

import (
	"context"
	"maps"

	"github.com/cozystack/terraform-provider-cozystack/internal/client"
	"github.com/hashicorp/terraform-plugin-framework-validators/listvalidator"
	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/booldefault"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/mapdefault"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringdefault"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
)

var (
	_ resource.Resource                = (*tenantResource)(nil)
	_ resource.ResourceWithConfigure   = (*tenantResource)(nil)
	_ resource.ResourceWithImportState = (*tenantResource)(nil)
)

// tenantResource implements the cozystack_tenant managed resource.
type tenantResource struct {
	client *client.Client
}

// tenantResourceModel is the resource model: the shared tenant attributes plus
// the optional create/update wait behaviour.
type tenantResourceModel struct {
	tenantModel

	WaitForReady types.Bool   `tfsdk:"wait_for_ready"`
	WaitTimeout  types.String `tfsdk:"wait_timeout"`
}

// waitConfig exposes the wait-for-ready settings to the shared CRUD helpers.
func (m *tenantResourceModel) waitConfig() (types.Bool, types.String) {
	return m.WaitForReady, m.WaitTimeout
}

// NewTenantResource is the resource factory registered with the provider.
func NewTenantResource() resource.Resource {
	return &tenantResource{}
}

func (r *tenantResource) Metadata(
	_ context.Context,
	req resource.MetadataRequest,
	resp *resource.MetadataResponse,
) {
	resp.TypeName = req.ProviderTypeName + "_tenant"
}

func (r *tenantResource) Schema(
	_ context.Context,
	_ resource.SchemaRequest,
	resp *resource.SchemaResponse,
) {
	resp.Schema = tenantSchema()
}

func (r *tenantResource) Configure(
	_ context.Context,
	req resource.ConfigureRequest,
	resp *resource.ConfigureResponse,
) {
	r.client = providerClient(req.ProviderData, &resp.Diagnostics)
}

func (r *tenantResource) Create(
	ctx context.Context,
	req resource.CreateRequest,
	resp *resource.CreateResponse,
) {
	createOrUpdate[tenantResourceModel](
		ctx, r.client, client.TenantResource(), true, req.Plan, &resp.State, &resp.Diagnostics,
	)
}

func (r *tenantResource) Update(
	ctx context.Context,
	req resource.UpdateRequest,
	resp *resource.UpdateResponse,
) {
	createOrUpdate[tenantResourceModel](
		ctx, r.client, client.TenantResource(), false, req.Plan, &resp.State, &resp.Diagnostics,
	)
}

func (r *tenantResource) Read(
	ctx context.Context,
	_ resource.ReadRequest,
	resp *resource.ReadResponse,
) {
	readResource[tenantResourceModel](ctx, r.client, client.TenantResource(), &resp.State, &resp.Diagnostics)
}

func (r *tenantResource) Delete(
	ctx context.Context,
	_ resource.DeleteRequest,
	resp *resource.DeleteResponse,
) {
	deleteResource[tenantResourceModel](ctx, r.client, client.TenantResource(), &resp.State, &resp.Diagnostics)
}

func (r *tenantResource) ImportState(
	ctx context.Context,
	req resource.ImportStateRequest,
	resp *resource.ImportStateResponse,
) {
	namespace, name, ok := parseImportID(req.ID)
	if !ok {
		resp.Diagnostics.AddError(
			"Invalid import ID",
			`expected "namespace/name", for example "tenant-root/dev"`,
		)

		return
	}

	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root(attrNamespace), namespace)...)
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root(attrName), name)...)
}

// tenantSchema returns the cozystack_tenant resource schema.
func tenantSchema() schema.Schema {
	attributes := map[string]schema.Attribute{}
	maps.Copy(attributes, tenantIdentityAttributes())
	maps.Copy(attributes, tenantSpecAttributes())
	attributes["gpu"] = schema.SingleNestedAttribute{Optional: true, MarkdownDescription: "GPU entitlement settings. Needs a Cozystack server with the vGPU entitlement, which v1.8.0 does not have.", Attributes: map[string]schema.Attribute{"vgpu": schema.BoolAttribute{Optional: true, MarkdownDescription: "Permit vGPU classes when the parent tenant is also entitled. Omit to leave entitlement to the server."}}}
	maps.Copy(attributes, tenantStatusAttributes())
	maps.Copy(attributes, waitBehaviorAttributes())

	return schema.Schema{
		MarkdownDescription: "A Cozystack tenant: an isolated namespace under a parent tenant " +
			"in which other Cozystack applications are deployed. The gpu block needs a Cozystack server with the vGPU entitlement, which v1.8.0 does not have. " +
			"After import, copy any gpu entitlement into configuration before applying; omitting it removes that explicit setting.",
		Attributes: attributes,
	}
}

func tenantIdentityAttributes() map[string]schema.Attribute {
	return map[string]schema.Attribute{
		attrID: schema.StringAttribute{
			Computed:            true,
			MarkdownDescription: "Synthetic identifier in the form `namespace/name`.",
			PlanModifiers:       []planmodifier.String{stringplanmodifier.UseStateForUnknown()},
		},
		attrName: schema.StringAttribute{
			Required:            true,
			MarkdownDescription: "Tenant name (`metadata.name`). Immutable.",
			PlanModifiers:       []planmodifier.String{stringplanmodifier.RequiresReplace()},
		},
		attrNamespace: schema.StringAttribute{
			Required: true,
			MarkdownDescription: "Parent tenant namespace the tenant is created in " +
				"(the cluster root is `tenant-root`). Immutable.",
			PlanModifiers: []planmodifier.String{stringplanmodifier.RequiresReplace()},
		},
	}
}

func tenantSpecAttributes() map[string]schema.Attribute {
	return map[string]schema.Attribute{
		attrHost: schema.StringAttribute{
			Optional:            true,
			Computed:            true,
			Default:             stringdefault.StaticString(""),
			MarkdownDescription: "Hostname used to access tenant services. Defaults to a subdomain of the parent host.",
		},
		attrEtcd:       boolToggle("Deploy a dedicated etcd cluster for the tenant."),
		attrMonitoring: boolToggle("Deploy a dedicated monitoring stack for the tenant."),
		attrTracingCentral: boolToggle("Send the tenant's traces to the shared VictoriaTraces store in " +
			"`tenant-root` instead of a per-tenant backend. Tenants sharing the store cannot read each " +
			"other's traces. Requires `monitoring = true` on this tenant and `tenant-root` hosting the " +
			"store; without them the tenant's monitoring fails to render."),
		attrIngress: boolToggle("Deploy a dedicated ingress controller for the tenant."),
		"gateway": boolToggle("Give the tenant a Gateway API Gateway of its own, with its own Service, " +
			"load-balancer address and certificate, backed by the Cilium Gateway API controller. With " +
			"`false` the tenant publishes through the nearest ancestor that owns one — routing is not " +
			"skipped, only ownership — which is why a tenant whose `host` is an apex the ancestor's " +
			"certificate does not cover has to ask for `true`."),
		attrSeaweedfs: boolToggle("Deploy a dedicated SeaweedFS instance for the tenant."),
		"scheduling_class": schema.StringAttribute{
			Optional: true,
			Computed: true,
			Default:  stringdefault.StaticString(""),
			MarkdownDescription: "Name of a SchedulingClass CR for the tenant's workloads. Cozystack decides which " +
				"class actually applies and may override this value.",
		},
		"allowed_scheduling_classes": schema.ListAttribute{
			Optional:    true,
			ElementType: types.StringType,
			Validators:  []validator.List{listvalidator.SizeAtLeast(1)},
			MarkdownDescription: "SchedulingClasses written to the tenant's `allowedSchedulingClasses`, for its " +
				"applications to select through their own `scheduling_class`. An unset value is left out of " +
				"every request; without an installation default for it, the server's empty default reads back " +
				"as null. An empty list is refused. Cozystack decides which list actually applies and may " +
				"override this value.",
		},
		"resource_quotas": schema.MapAttribute{
			Optional:            true,
			Computed:            true,
			ElementType:         types.StringType,
			Default:             mapdefault.StaticValue(types.MapValueMust(types.StringType, map[string]attr.Value{})),
			MarkdownDescription: "Resource quotas for the tenant, as quantity strings (for example `{cpu = \"4\"}`).",
		},
	}
}

func tenantStatusAttributes() map[string]schema.Attribute {
	return map[string]schema.Attribute{
		"status_namespace": schema.StringAttribute{
			Computed:            true,
			MarkdownDescription: "Namespace created for the tenant (`status.namespace`).",
		},
		attrReady: schema.BoolAttribute{
			Computed:            true,
			MarkdownDescription: "Whether the tenant's `Ready` condition is true.",
		},
		attrUID: schema.StringAttribute{
			Computed:            true,
			MarkdownDescription: "Server-assigned object UID (`metadata.uid`).",
		},
		"version": schema.StringAttribute{
			Computed:            true,
			MarkdownDescription: "Deployed chart version (`status.version`).",
		},
	}
}

// boolToggle builds an optional/computed boolean spec flag defaulting to false.
func boolToggle(description string) schema.BoolAttribute {
	return schema.BoolAttribute{
		Optional:            true,
		Computed:            true,
		Default:             booldefault.StaticBool(false),
		MarkdownDescription: description,
	}
}

func (m *tenantResourceModel) flatten(app *client.Application) diag.Diagnostics {
	configured := m.GPU
	imported := m.ID.IsNull()
	diags := m.tenantModel.flatten(app)
	if !imported {
		m.GPU = keepConfiguredFields(configured, m.GPU, tenantGPUObjectType(), &diags)
	}

	return diags
}
