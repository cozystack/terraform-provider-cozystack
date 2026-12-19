package provider

import (
	"context"
	"encoding/json"
	"maps"

	"github.com/cozystack/terraform-provider-cozystack/internal/client"
	"github.com/hashicorp/terraform-plugin-framework-jsontypes/jsontypes"
	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/types"
)

// rabbitmqModel maps the cozystack_rabbitmq schema to Go types.
type rabbitmqModel struct {
	ID              types.String `tfsdk:"id"`
	Name            types.String `tfsdk:"name"`
	Namespace       types.String `tfsdk:"namespace"`
	Replicas        types.Int64  `tfsdk:"replicas"`
	Resources       types.Object `tfsdk:"resources"`
	ResourcesPreset types.String `tfsdk:"resources_preset"`
	Size            types.String `tfsdk:"size"`
	StorageClass    types.String `tfsdk:"storage_class"`
	External        types.Bool   `tfsdk:"external"`
	Version         types.String `tfsdk:"version"`
	Users           types.Map    `tfsdk:"users"`
	Vhosts          types.Map    `tfsdk:"vhosts"`
	Ready           types.Bool   `tfsdk:"ready"`
	ChartVersion    types.String `tfsdk:"chart_version"`
	UID             types.String `tfsdk:"uid"`

	SchedulingClass types.String `tfsdk:"scheduling_class"`

	TLS      types.Object         `tfsdk:"tls"`
	Affinity jsontypes.Normalized `tfsdk:"affinity"`
}

const (
	attrDisableNonTLSListeners = "disable_non_tls_listeners"
	specDisableNonTLSListeners = "disableNonTLSListeners"

	specAffinity = "affinity"
)

func rabbitmqTLSObjectType() map[string]attr.Type {
	return map[string]attr.Type{attrEnabled: types.BoolType, attrDisableNonTLSListeners: types.BoolType}
}

// rabbitmqTLSKeys maps each tls attribute to its spec key.
func rabbitmqTLSKeys() map[string]string {
	return map[string]string{attrEnabled: attrEnabled, attrDisableNonTLSListeners: specDisableNonTLSListeners}
}

type rabbitmqResourceModel struct {
	rabbitmqModel

	WaitForReady types.Bool   `tfsdk:"wait_for_ready"`
	WaitTimeout  types.String `tfsdk:"wait_timeout"`
}

func (m *rabbitmqResourceModel) waitConfig() (types.Bool, types.String) {
	return m.WaitForReady, m.WaitTimeout
}

// flatten keeps a tls flag the plan left null out of a new instance's state.
// The apiserver can fill a new object's spec from the installation's
// application defaults before storing it, completing a tls block the request
// sends, and Terraform rejects an apply whose result differs from a planned
// value. Only create leaves id unknown; the next refresh reads the stored flag,
// and the plan shows it as the removal that the next update would make.
func (m *rabbitmqResourceModel) flatten(app *client.Application) diag.Diagnostics {
	created, planned := m.ID.IsUnknown(), m.TLS

	diags := m.rabbitmqModel.flatten(app)

	if !created || m.TLS.IsNull() {
		return diags
	}

	if planned.IsNull() {
		m.TLS = planned

		return diags
	}

	flags := maps.Clone(m.TLS.Attributes())

	for name, value := range planned.Attributes() {
		if value.IsNull() {
			flags[name] = value
		}
	}

	m.TLS = types.ObjectValueMust(rabbitmqTLSObjectType(), flags)

	return diags
}

func (m *rabbitmqModel) identity() (string, string) {
	return m.Namespace.ValueString(), m.Name.ValueString()
}

func (m *rabbitmqModel) expand(ctx context.Context) (*client.Application, diag.Diagnostics) {
	var diags diag.Diagnostics

	resources, rDiags := expandResources(ctx, m.Resources)
	diags.Append(rDiags...)

	users, uDiags := expandPasswordUsers(ctx, m.Users)
	diags.Append(uDiags...)

	vhosts, vDiags := expandRolesMap(ctx, m.Vhosts)
	diags.Append(vDiags...)

	if diags.HasError() {
		return nil, diags
	}

	spec := map[string]any{
		attrReplicas:        m.Replicas.ValueInt64(),
		attrResources:       resources,
		specResourcesPreset: m.ResourcesPreset.ValueString(),
		attrSize:            m.Size.ValueString(),
		specStorageClass:    m.StorageClass.ValueString(),
		attrExternal:        m.External.ValueBool(),
		attrVersion:         m.Version.ValueString(),
		"users":             users,
		"vhosts":            vhosts,
	}

	setOptionalString(spec, specSchedulingClass, m.SchedulingClass)
	setRabbitmqTLS(spec, m.TLS)

	if !m.Affinity.IsNull() && !m.Affinity.IsUnknown() {
		affinity, affinityDiags := decodeRabbitmqAffinity(m.Affinity)
		diags.Append(affinityDiags...)

		if affinityDiags.HasError() {
			return nil, diags
		}

		spec[specAffinity] = affinity
	}

	return &client.Application{
		Name:      m.Name.ValueString(),
		Namespace: m.Namespace.ValueString(),
		Spec:      spec,
	}, diags
}

func (m *rabbitmqModel) flatten(app *client.Application) diag.Diagnostics {
	var diags diag.Diagnostics

	m.ID = types.StringValue(app.Namespace + "/" + app.Name)
	m.Name = types.StringValue(app.Name)
	m.Namespace = types.StringValue(app.Namespace)
	m.SchedulingClass = specNonEmptyStringOrNull(app.Spec, specSchedulingClass)
	m.Replicas = types.Int64Value(specInt64(app.Spec, attrReplicas))
	m.ResourcesPreset = types.StringValue(specString(app.Spec, specResourcesPreset))
	m.Size = types.StringValue(specQuantity(app.Spec, attrSize))
	m.StorageClass = types.StringValue(specString(app.Spec, specStorageClass))
	m.External = types.BoolValue(specBool(app.Spec, attrExternal))
	m.Version = types.StringValue(specString(app.Spec, attrVersion))

	resources, rDiags := flattenResources(app.Spec[attrResources])
	diags.Append(rDiags...)

	m.Resources = resources

	users, uDiags := flattenPasswordUsers(app.Spec["users"])
	diags.Append(uDiags...)

	m.Users = users

	vhosts, vDiags := flattenRolesMap(app.Spec["vhosts"])
	diags.Append(vDiags...)

	m.Vhosts = vhosts
	m.TLS = flattenRabbitmqTLS(app.Spec[specTLS])
	m.Affinity = specJSONOrNull(app.Spec[specAffinity], &diags)

	m.Ready = types.BoolValue(app.Status.Ready)
	m.ChartVersion = types.StringValue(app.Status.Version)
	m.UID = types.StringValue(app.UID)

	return diags
}

// setRabbitmqTLS writes the set flags of the tls block. With neither set, the
// key is left out.
func setRabbitmqTLS(spec map[string]any, value types.Object) {
	if value.IsNull() || value.IsUnknown() {
		return
	}

	tls := map[string]any{}

	for name, key := range rabbitmqTLSKeys() {
		flag, ok := value.Attributes()[name].(types.Bool)
		if ok && !flag.IsNull() && !flag.IsUnknown() {
			tls[key] = flag.ValueBool()
		}
	}

	if len(tls) > 0 {
		spec[specTLS] = tls
	}
}

// flattenRabbitmqTLS reads a block without flags, the form the server default
// produces, as null.
func flattenRabbitmqTLS(raw any) types.Object {
	block, _ := raw.(map[string]any)

	flags := make(map[string]attr.Value, len(rabbitmqTLSKeys()))
	set := false

	for name, key := range rabbitmqTLSKeys() {
		flags[name] = types.BoolNull()

		if flag, ok := block[key].(bool); ok {
			flags[name], set = types.BoolValue(flag), true
		}
	}

	if !set {
		return types.ObjectNull(rabbitmqTLSObjectType())
	}

	return types.ObjectValueMust(rabbitmqTLSObjectType(), flags)
}

var _ configValidator = (*rabbitmqResourceModel)(nil)

func decodeRabbitmqAffinity(value jsontypes.Normalized) (map[string]any, diag.Diagnostics) {
	var diags diag.Diagnostics

	var affinity map[string]any
	if err := json.Unmarshal([]byte(value.ValueString()), &affinity); err != nil || affinity == nil {
		diags.AddError("Invalid affinity", "affinity must be a JSON object, got "+value.ValueString())
	}

	return affinity, diags
}

// validateConfig refuses an affinity that is not a JSON object, before a
// replacement destroys the instance, and the tls combinations the chart refuses
// to render. It reads the configuration only and leaves unknown values alone.
func (m *rabbitmqModel) validateConfig() diag.Diagnostics {
	var diags diag.Diagnostics

	if !m.Affinity.IsNull() && !m.Affinity.IsUnknown() {
		_, affinityDiags := decodeRabbitmqAffinity(m.Affinity)
		diags.Append(affinityDiags...)
	}

	// ValueBool and Elements read a null or unknown value as false or empty.
	closed, _ := m.TLS.Attributes()[attrDisableNonTLSListeners].(types.Bool)
	if !closed.ValueBool() {
		return diags
	}

	field := path.Root(specTLS).AtName(attrDisableNonTLSListeners)

	if enabled, _ := m.TLS.Attributes()[attrEnabled].(types.Bool); !enabled.IsUnknown() && !enabled.ValueBool() {
		diags.AddAttributeError(field, "Plaintext listeners closed without TLS",
			"disable_non_tls_listeners = true needs enabled = true in the same block; "+
				"the RabbitMQ chart refuses to render the release otherwise.")
	}

	for _, entries := range []types.Map{m.Users, m.Vhosts} {
		if len(entries.Elements()) > 0 {
			diags.AddAttributeError(field, "Plaintext listeners closed with users or vhosts",
				"disable_non_tls_listeners = true cannot be combined with users or vhosts; "+
					"the RabbitMQ chart refuses to render the release otherwise.")

			break
		}
	}

	return diags
}
