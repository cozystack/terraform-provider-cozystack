package provider

import (
	"context"

	"github.com/cozystack/terraform-provider-cozystack/internal/client"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-framework/types"
)

const (
	attrDisableNonTLSListeners = "disable_non_tls_listeners"
	attrVhosts                 = "vhosts"
)

// rabbitmqModel maps the cozystack_rabbitmq schema to Go types.
type rabbitmqModel struct {
	rabbitmqSpec

	ID           types.String `tfsdk:"id"`
	Name         types.String `tfsdk:"name"`
	Namespace    types.String `tfsdk:"namespace"`
	Ready        types.Bool   `tfsdk:"ready"`
	ChartVersion types.String `tfsdk:"chart_version"`
	UID          types.String `tfsdk:"uid"`

	SchedulingClass types.String `tfsdk:"scheduling_class"`
}

// rabbitmqResourceModel is the resource model with wait behaviour.
type rabbitmqResourceModel struct {
	rabbitmqModel

	WaitForReady types.Bool   `tfsdk:"wait_for_ready"`
	WaitTimeout  types.String `tfsdk:"wait_timeout"`
}

func (m *rabbitmqResourceModel) waitConfig() (types.Bool, types.String) {
	return m.WaitForReady, m.WaitTimeout
}

func (m *rabbitmqModel) identity() (string, string) {
	return m.Namespace.ValueString(), m.Name.ValueString()
}

func (m *rabbitmqModel) expand(ctx context.Context) (*client.Application, diag.Diagnostics) {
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

func (m *rabbitmqModel) flatten(app *client.Application) diag.Diagnostics {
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

// validatePlan refuses a plan that removes a user whom the roles of vhosts
// still name, and the tls combinations that the chart refuses to render. The
// virtual hosts and flags stored in an object that is replaced do not count.
func (m *rabbitmqModel) validatePlan(ctx context.Context, config tfsdk.Config, state tfsdk.State) diag.Diagnostics {
	var (
		diags                       diag.Diagnostics
		configuredTLS               types.Object
		configuredUsers, configured types.Map
	)

	diags.Append(config.GetAttribute(ctx, path.Root(specTLS), &configuredTLS)...)
	diags.Append(config.GetAttribute(ctx, path.Root(attrUsers), &configuredUsers)...)
	diags.Append(config.GetAttribute(ctx, path.Root(attrVhosts), &configured)...)

	tls, vhosts := m.TLS, m.Vhosts
	if replacesStored(ctx, config, state, m.Name, m.Namespace, m.StorageClass, &diags) {
		tls, vhosts = configuredTLS, configured
	}

	if diags.HasError() {
		return diags
	}

	diags.Append(checkRoles(ctx, state, attrVhosts, vhosts, m.Users)...)

	// A configuration that sets none of the attributes involved is left alone.
	if configuredTLS.IsNull() && configuredUsers.IsNull() && configured.IsNull() {
		return diags
	}

	closed, _ := plannedOrConfigured(tls, configuredTLS, attrDisableNonTLSListeners).(types.Bool)
	if !closed.ValueBool() {
		return diags
	}

	field := path.Root(specTLS).AtName(attrDisableNonTLSListeners)

	if enabled, _ := plannedOrConfigured(tls, configuredTLS, attrEnabled).(types.Bool); !enabled.IsUnknown() && !enabled.ValueBool() {
		diags.AddAttributeError(field, "Plaintext listeners closed without TLS",
			"tls.disable_non_tls_listeners = true needs tls.enabled = true: "+
				"the RabbitMQ chart refuses to render the release otherwise.")
	}

	if len(m.Users.Elements()) > 0 || len(vhosts.Elements()) > 0 {
		diags.AddAttributeError(field, "Plaintext listeners closed with users or vhosts",
			"tls.disable_non_tls_listeners = true cannot be combined with users or vhosts, stored virtual hosts included: "+
				"the RabbitMQ chart refuses to render the release otherwise. Set disable_non_tls_listeners = false, "+
				"or first apply without users and with vhosts = {}, which deletes the virtual hosts with their messages.")
	}

	return diags
}
