package provider

import (
	"context"
	"fmt"

	"github.com/cozystack/terraform-provider-cozystack/internal/client"
	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/types"
)

// Field names shared between the Terraform schema (attribute name) and the
// Cozystack tenant spec (json key); for these fields the two are identical.
const (
	attrHost       = "host"
	attrEtcd       = "etcd"
	attrMonitoring = "monitoring"
	attrIngress    = "ingress"
	attrSeaweedfs  = "seaweedfs"
)

// tracing_central is the one tenant toggle whose attribute name and spec key
// differ.
const (
	attrTracingCentral = "tracing_central"
	specTracingCentral = "tracingCentral"
)

// tls_options maps to the tlsOptions spec key.
const (
	attrTLSOptions = "tls_options"
	specTLSOptions = "tlsOptions"
)

// tenantModel maps the common cozystack_tenant attributes to Go types. The spec
// attributes mirror the json tags of the pinned tenant.ConfigSpec one-to-one.
// The resource embeds this model and adds its own behaviour attributes.
type tenantModel struct {
	ID              types.String `tfsdk:"id"`
	Name            types.String `tfsdk:"name"`
	Namespace       types.String `tfsdk:"namespace"`
	Host            types.String `tfsdk:"host"`
	Etcd            types.Bool   `tfsdk:"etcd"`
	Monitoring      types.Bool   `tfsdk:"monitoring"`
	TracingCentral  types.Bool   `tfsdk:"tracing_central"`
	Ingress         types.Bool   `tfsdk:"ingress"`
	Gateway         types.Bool   `tfsdk:"gateway"`
	Seaweedfs       types.Bool   `tfsdk:"seaweedfs"`
	SchedulingClass types.String `tfsdk:"scheduling_class"`

	AllowedSchedulingClasses types.List `tfsdk:"allowed_scheduling_classes"`

	ResourceQuotas  types.Map    `tfsdk:"resource_quotas"`
	TLSOptions      types.Map    `tfsdk:"tls_options"`
	StatusNamespace types.String `tfsdk:"status_namespace"`
	Ready           types.Bool   `tfsdk:"ready"`
	Version         types.String `tfsdk:"version"`
	UID             types.String `tfsdk:"uid"`
}

// identity returns the tenant's namespace and name.
func (m *tenantModel) identity() (string, string) {
	return m.Namespace.ValueString(), m.Name.ValueString()
}

// expand converts the Terraform model into a client.Application ready to send.
func (m *tenantModel) expand(ctx context.Context) (*client.Application, diag.Diagnostics) {
	var diags diag.Diagnostics

	quotas, qDiags := expandQuotas(ctx, m.ResourceQuotas)
	diags.Append(qDiags...)

	tlsOptions, tDiags := expandStringMap(ctx, m.TLSOptions)
	diags.Append(tDiags...)

	spec := map[string]any{
		attrHost:           m.Host.ValueString(),
		attrEtcd:           m.Etcd.ValueBool(),
		attrMonitoring:     m.Monitoring.ValueBool(),
		specTracingCentral: m.TracingCentral.ValueBool(),
		attrIngress:        m.Ingress.ValueBool(),
		"gateway":          m.Gateway.ValueBool(),
		attrSeaweedfs:      m.Seaweedfs.ValueBool(),
		"schedulingClass":  m.SchedulingClass.ValueString(),
		"resourceQuotas":   quotas,
	}

	diags.Append(setOptionalStringList(ctx, spec, specAllowedSchedulingClasses, m.AllowedSchedulingClasses)...)

	if diags.HasError() {
		return nil, diags
	}

	// tlsOptions is emitted only when non-empty, so a cluster that predates the
	// field is not sent a key it does not know. An update replaces the spec, so
	// dropping the attribute clears the options.
	if len(tlsOptions) > 0 {
		spec[specTLSOptions] = tlsOptions
	}

	return &client.Application{
		Name:      m.Name.ValueString(),
		Namespace: m.Namespace.ValueString(),
		Spec:      spec,
	}, diags
}

// flatten populates the Terraform model from the server view of a tenant.
func (m *tenantModel) flatten(tenant *client.Application) diag.Diagnostics {
	var diags diag.Diagnostics

	m.ID = types.StringValue(tenant.Namespace + "/" + tenant.Name)
	m.Name = types.StringValue(tenant.Name)
	m.Namespace = types.StringValue(tenant.Namespace)
	m.Host = types.StringValue(specString(tenant.Spec, attrHost))
	m.Etcd = types.BoolValue(specBool(tenant.Spec, attrEtcd))
	m.Monitoring = types.BoolValue(specBool(tenant.Spec, attrMonitoring))
	m.TracingCentral = types.BoolValue(specBool(tenant.Spec, specTracingCentral))
	m.Ingress = types.BoolValue(specBool(tenant.Spec, attrIngress))
	m.Seaweedfs = types.BoolValue(specBool(tenant.Spec, attrSeaweedfs))

	m.Gateway = types.BoolValue(specBool(tenant.Spec, "gateway"))

	m.SchedulingClass = types.StringValue(specString(tenant.Spec, "schedulingClass"))

	m.AllowedSchedulingClasses = stringListOrNull(tenant.Spec[specAllowedSchedulingClasses])

	quotas, qDiags := flattenQuotas(tenant.Spec["resourceQuotas"])
	diags.Append(qDiags...)

	m.ResourceQuotas = quotas

	tlsOptions, tDiags := flattenStringMap(tenant.Spec[specTLSOptions])
	diags.Append(tDiags...)

	m.TLSOptions = tlsOptions

	m.StatusNamespace = types.StringValue(rawStatusString(tenant.Status.Raw, "namespace"))
	m.Ready = types.BoolValue(tenant.Status.Ready)
	m.Version = types.StringValue(tenant.Status.Version)
	m.UID = types.StringValue(tenant.UID)

	return diags
}

// expandStringMap converts a string map into a spec submap; a null or unknown
// map yields an empty one.
func expandStringMap(ctx context.Context, value types.Map) (map[string]string, diag.Diagnostics) {
	var diags diag.Diagnostics

	out := map[string]string{}

	if value.IsNull() || value.IsUnknown() {
		return out, diags
	}

	diags.Append(value.ElementsAs(ctx, &out, false)...)

	return out, diags
}

// flattenStringMap converts a spec string submap into a Terraform map; a
// missing key yields an empty map.
func flattenStringMap(raw any) (types.Map, diag.Diagnostics) {
	elements := map[string]attr.Value{}

	if values, ok := raw.(map[string]any); ok {
		for key, value := range values {
			elements[key] = types.StringValue(fmt.Sprintf("%v", value))
		}
	}

	return types.MapValue(types.StringType, elements)
}

// expandQuotas converts the resource_quotas map into a spec submap. A null or
// unknown map yields an empty (but non-nil) map so the spec key is always set.
func expandQuotas(ctx context.Context, value types.Map) (map[string]any, diag.Diagnostics) {
	var diags diag.Diagnostics

	out := map[string]any{}

	if value.IsNull() || value.IsUnknown() {
		return out, diags
	}

	elements := map[string]string{}
	diags.Append(value.ElementsAs(ctx, &elements, false)...)

	for key, quantity := range elements {
		out[key] = quantity
	}

	return out, diags
}

// flattenQuotas converts a spec resourceQuotas submap into a Terraform map.
func flattenQuotas(raw any) (types.Map, diag.Diagnostics) {
	elements := map[string]attr.Value{}

	if quotas, ok := raw.(map[string]any); ok {
		for key, quantity := range quotas {
			elements[key] = types.StringValue(quantityToString(quantity))
		}
	}

	return types.MapValue(types.StringType, elements)
}

// quantityToString renders a quota quantity, falling back to Go formatting for
// a type quantityString does not handle.
func quantityToString(value any) string {
	if text, ok := quantityString(value); ok {
		return text
	}

	return fmt.Sprintf("%v", value)
}
