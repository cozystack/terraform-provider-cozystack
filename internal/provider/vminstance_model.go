package provider

import (
	"context"

	"github.com/cozystack/terraform-provider-cozystack/internal/client"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-framework/types"
)

// vminstanceModel maps the cozystack_vminstance schema to Go types. The
// deprecated subnets list is not managed (use networks instead).
type vminstanceModel struct {
	vminstanceSpec

	ID           types.String `tfsdk:"id"`
	Name         types.String `tfsdk:"name"`
	Namespace    types.String `tfsdk:"namespace"`
	Ready        types.Bool   `tfsdk:"ready"`
	ChartVersion types.String `tfsdk:"chart_version"`
	UID          types.String `tfsdk:"uid"`
	IPAddress    types.String `tfsdk:"ip_address"`
	IPAddresses  types.List   `tfsdk:"ip_addresses"`

	SchedulingClass types.String `tfsdk:"scheduling_class"`
}

type vminstanceResourceModel struct {
	vminstanceModel

	WaitForReady types.Bool   `tfsdk:"wait_for_ready"`
	WaitTimeout  types.String `tfsdk:"wait_timeout"`
}

func (m *vminstanceResourceModel) waitConfig() (types.Bool, types.String) {
	return m.WaitForReady, m.WaitTimeout
}

func (m *vminstanceModel) identity() (string, string) {
	return m.Namespace.ValueString(), m.Name.ValueString()
}

func (m *vminstanceModel) expand(ctx context.Context) (*client.Application, diag.Diagnostics) {
	spec, diags := m.expandSpec(ctx)
	if diags.HasError() {
		return nil, diags
	}

	setOptionalString(spec, specSchedulingClass, m.SchedulingClass)

	return &client.Application{
		Name:      m.Name.ValueString(),
		Namespace: m.Namespace.ValueString(),
		Spec:      spec,
	}, diags
}

func (m *vminstanceModel) flatten(app *client.Application) diag.Diagnostics {
	diags := m.flattenSpec(context.Background(), app.Spec)

	m.ID = types.StringValue(app.Namespace + "/" + app.Name)
	m.Name = types.StringValue(app.Name)
	m.Namespace = types.StringValue(app.Namespace)
	m.SchedulingClass = specNonEmptyStringOrNull(app.Spec, specSchedulingClass)
	m.Ready = types.BoolValue(app.Status.Ready)
	m.ChartVersion = types.StringValue(app.Status.Version)
	m.UID = types.StringValue(app.UID)

	return diags
}

// validatePlan refuses a named route table unless the planned networks have
// an entry. Networks the plan leaves unknown count as configured, or as empty
// when the configuration leaves them out. A table the configuration has no part
// in passes: the chart also accepts one over the deprecated subnets, which the
// provider does not read.
func (m *vminstanceModel) validatePlan(ctx context.Context, config tfsdk.Config, _ tfsdk.State) diag.Diagnostics {
	var diags diag.Diagnostics

	if m.RouteTable.ValueString() == "" {
		return diags
	}

	var (
		table    types.String
		networks types.List
	)

	diags.Append(config.GetAttribute(ctx, path.Root("route_table"), &table)...)
	diags.Append(config.GetAttribute(ctx, path.Root("networks"), &networks)...)

	if table.IsNull() && networks.IsNull() {
		return diags
	}

	if !m.Networks.IsUnknown() {
		networks = m.Networks
	}

	if !diags.HasError() && !networks.IsUnknown() && len(networks.Elements()) == 0 {
		diags.AddAttributeError(path.Root("route_table"), "Missing networks",
			"A named route_table requires an entry in networks.")
	}

	return diags
}

// readOutputs reads the running VM's IP addresses from the backing KubeVirt
// VirtualMachineInstance (`vm-instance-<name>`). Addresses appear only once the
// guest is up, so an absent VMI or one without an address leaves them null.
func (m *vminstanceModel) readOutputs(ctx context.Context, api *client.Client) diag.Diagnostics {
	var diags diag.Diagnostics

	m.IPAddress = types.StringNull()
	m.IPAddresses = types.ListNull(types.StringType)

	namespace, name := m.identity()

	addresses, found, err := api.GetVMIAddresses(ctx, namespace, "vm-instance-"+name)
	if err != nil {
		diags.Append(outputsReadError("Unable to read VMInstance addresses", err))

		return diags
	}

	if !found || len(addresses) == 0 {
		return diags
	}

	m.IPAddress = types.StringValue(addresses[0])
	m.IPAddresses = stringListOrNull(stringsToAny(addresses))

	return diags
}

// outputsPending reports whether an address is still expected. Always,
// RerunOnFailure and Once each start a guest when the object is created, so a
// missing address means "not booted yet"; Manual and Halted start none, so it
// means "not running". A Once or RerunOnFailure guest that exits before its
// address is read leaves no VirtualMachineInstance behind, and the wait then
// runs to the timeout and warns.
func (m *vminstanceModel) outputsPending() bool {
	switch m.RunStrategy.ValueString() {
	case "Always", "RerunOnFailure", "Once":
		return m.IPAddress.IsNull()
	default:
		return false
	}
}
