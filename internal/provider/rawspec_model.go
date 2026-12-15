package provider

import (
	"context"
	"encoding/json"

	"github.com/cozystack/terraform-provider-cozystack/internal/client"
	"github.com/hashicorp/terraform-plugin-framework-jsontypes/jsontypes"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/types"
)

// rawSpecModel is the shared model for cluster-scoped cozystack.io kinds whose
// spec is a deeply-nested platform document (PackageSource, ApplicationDefinition,
// SchedulingClass). Rather than enumerate dozens of nested, version-coupled
// fields, the whole spec is carried as a normalized JSON object, fully managed
// and diffed semantically.
type rawSpecModel struct {
	ID           types.String         `tfsdk:"id"`
	Name         types.String         `tfsdk:"name"`
	Spec         jsontypes.Normalized `tfsdk:"spec"`
	Ready        types.Bool           `tfsdk:"ready"`
	UID          types.String         `tfsdk:"uid"`
	ChartVersion types.String         `tfsdk:"chart_version"`
}

type rawSpecResourceModel struct {
	rawSpecModel

	WaitForReady types.Bool   `tfsdk:"wait_for_ready"`
	WaitTimeout  types.String `tfsdk:"wait_timeout"`
}

func (m *rawSpecResourceModel) waitConfig() (types.Bool, types.String) {
	return m.WaitForReady, m.WaitTimeout
}

// identity returns an empty namespace (cluster-scoped) and the object name.
func (m *rawSpecModel) identity() (string, string) {
	return "", m.Name.ValueString()
}

func (m *rawSpecModel) expand(_ context.Context) (*client.Application, diag.Diagnostics) {
	var diags diag.Diagnostics

	spec := map[string]any{}

	if !m.Spec.IsNull() && !m.Spec.IsUnknown() {
		if err := json.Unmarshal([]byte(m.Spec.ValueString()), &spec); err != nil {
			diags.AddError("Invalid spec JSON", err.Error())

			return nil, diags
		}
	}

	return &client.Application{Name: m.Name.ValueString(), Spec: spec}, diags
}

func (m *rawSpecModel) flatten(app *client.Application) diag.Diagnostics {
	var diags diag.Diagnostics

	m.ID = types.StringValue(app.Name)
	m.Name = types.StringValue(app.Name)
	m.Spec = flattenRawSpec(app.Spec)
	m.Ready = types.BoolValue(app.Status.Ready)
	m.UID = types.StringValue(app.UID)
	m.ChartVersion = types.StringValue(app.Status.Version)

	return diags
}

// rawSpecNsModel is the namespaced counterpart of rawSpecModel, for cozystack.io
// group kinds that live inside a tenant namespace (e.g. Backup, Plan, RestoreJob).
type rawSpecNsModel struct {
	ID           types.String         `tfsdk:"id"`
	Name         types.String         `tfsdk:"name"`
	Namespace    types.String         `tfsdk:"namespace"`
	Spec         jsontypes.Normalized `tfsdk:"spec"`
	Ready        types.Bool           `tfsdk:"ready"`
	UID          types.String         `tfsdk:"uid"`
	ChartVersion types.String         `tfsdk:"chart_version"`
}

type rawSpecNsResourceModel struct {
	rawSpecNsModel

	WaitForReady types.Bool   `tfsdk:"wait_for_ready"`
	WaitTimeout  types.String `tfsdk:"wait_timeout"`
}

func (m *rawSpecNsResourceModel) waitConfig() (types.Bool, types.String) {
	return m.WaitForReady, m.WaitTimeout
}

func (m *rawSpecNsModel) identity() (string, string) {
	return m.Namespace.ValueString(), m.Name.ValueString()
}

func (m *rawSpecNsModel) expand(_ context.Context) (*client.Application, diag.Diagnostics) {
	var diags diag.Diagnostics

	spec := map[string]any{}

	if !m.Spec.IsNull() && !m.Spec.IsUnknown() {
		if err := json.Unmarshal([]byte(m.Spec.ValueString()), &spec); err != nil {
			diags.AddError("Invalid spec JSON", err.Error())

			return nil, diags
		}
	}

	return &client.Application{
		Name:      m.Name.ValueString(),
		Namespace: m.Namespace.ValueString(),
		Spec:      spec,
	}, diags
}

func (m *rawSpecNsModel) flatten(app *client.Application) diag.Diagnostics {
	var diags diag.Diagnostics

	m.ID = types.StringValue(app.Namespace + "/" + app.Name)
	m.Name = types.StringValue(app.Name)
	m.Namespace = types.StringValue(app.Namespace)
	m.Spec = flattenRawSpec(app.Spec)
	m.Ready = types.BoolValue(app.Status.Ready)
	m.UID = types.StringValue(app.UID)
	m.ChartVersion = types.StringValue(app.Status.Version)

	return diags
}

// flattenRawSpec reads an absent spec as null and a present one, even empty, as
// JSON: an explicit empty spec has to read back as the {} it was planned as.
func flattenRawSpec(spec map[string]any) jsontypes.Normalized {
	if spec != nil && len(spec) == 0 {
		return jsontypes.NewNormalizedValue("{}")
	}

	return flattenJSONMap(spec)
}
