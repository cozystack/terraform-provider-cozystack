package provider

import (
	"github.com/cozystack/terraform-provider-cozystack/internal/client"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/types"
)

// markerModel is the data-source model for a cluster-scoped kind that has
// neither spec nor status (e.g. TenantNamespace).
type markerModel struct {
	ID   types.String `tfsdk:"id"`
	Name types.String `tfsdk:"name"`
	UID  types.String `tfsdk:"uid"`
}

func (m *markerModel) identity() (string, string) {
	return "", m.Name.ValueString()
}

func (m *markerModel) flatten(app *client.Application) diag.Diagnostics {
	m.ID = types.StringValue(app.Name)
	m.Name = types.StringValue(app.Name)
	m.UID = types.StringValue(app.UID)

	return nil
}

// markerNsModel is the data-source model for a namespaced kind that has no spec
// (e.g. TenantModule).
type markerNsModel struct {
	ID           types.String `tfsdk:"id"`
	Name         types.String `tfsdk:"name"`
	Namespace    types.String `tfsdk:"namespace"`
	Ready        types.Bool   `tfsdk:"ready"`
	UID          types.String `tfsdk:"uid"`
	ChartVersion types.String `tfsdk:"chart_version"`
}

func (m *markerNsModel) identity() (string, string) {
	return m.Namespace.ValueString(), m.Name.ValueString()
}

func (m *markerNsModel) flatten(app *client.Application) diag.Diagnostics {
	m.ID = types.StringValue(app.Namespace + "/" + app.Name)
	m.Name = types.StringValue(app.Name)
	m.Namespace = types.StringValue(app.Namespace)
	m.Ready = types.BoolValue(app.Status.Ready)
	m.UID = types.StringValue(app.UID)
	m.ChartVersion = types.StringValue(app.Status.Version)

	return nil
}
