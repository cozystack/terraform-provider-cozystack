package provider

import (
	"context"
	"maps"

	"github.com/cozystack/terraform-provider-cozystack/internal/client"
	dsschema "github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/types"
)

// moduleIdentity holds the attributes that the data sources of the Kinds the
// platform creates share. These Kinds have no resource: deleting one through
// the provider would delete a part of the platform.
type moduleIdentity struct {
	ID           types.String `tfsdk:"id"`
	Name         types.String `tfsdk:"name"`
	Namespace    types.String `tfsdk:"namespace"`
	Ready        types.Bool   `tfsdk:"ready"`
	ChartVersion types.String `tfsdk:"chart_version"`
	UID          types.String `tfsdk:"uid"`
}

func (m *moduleIdentity) identity() (string, string) {
	return m.Namespace.ValueString(), m.Name.ValueString()
}

func (m *moduleIdentity) flattenIdentity(app *client.Application) {
	m.ID = types.StringValue(app.Namespace + "/" + app.Name)
	m.Name = types.StringValue(app.Name)
	m.Namespace = types.StringValue(app.Namespace)
	m.Ready = types.BoolValue(app.Status.Ready)
	m.ChartVersion = types.StringValue(app.Status.Version)
	m.UID = types.StringValue(app.UID)
}

func moduleSchema(name string, generated func(map[string]dsschema.Attribute) dsschema.Schema) func() dsschema.Schema {
	return func() dsschema.Schema {
		attributes := identityDataSourceAttributes("Object name, `" + name + "` for the one that Cozystack creates.")
		maps.Copy(attributes, statusDataSourceAttributes())

		return generated(attributes)
	}
}

type etcdModel struct {
	etcdSpec
	moduleIdentity
}

func (m *etcdModel) flatten(app *client.Application) diag.Diagnostics {
	m.flattenIdentity(app)

	diags := m.flattenSpec(context.Background(), app.Spec)
	m.SchedulingClass = specNonEmptyStringOrNull(app.Spec, specSchedulingClass)

	return diags
}

type ingressModel struct {
	ingressSpec
	moduleIdentity
}

func (m *ingressModel) flatten(app *client.Application) diag.Diagnostics {
	m.flattenIdentity(app)

	diags := m.flattenSpec(context.Background(), app.Spec)
	m.SchedulingClass = specNonEmptyStringOrNull(app.Spec, specSchedulingClass)

	return diags
}

type computeplaneModel struct {
	computeplaneSpec
	moduleIdentity
}

func (m *computeplaneModel) flatten(app *client.Application) diag.Diagnostics {
	m.flattenIdentity(app)

	diags := m.flattenSpec(context.Background(), app.Spec)

	return diags
}

type bootboxModel struct {
	bootboxSpec
	moduleIdentity
}

func (m *bootboxModel) flatten(app *client.Application) diag.Diagnostics {
	m.flattenIdentity(app)

	diags := m.flattenSpec(context.Background(), app.Spec)
	m.SchedulingClass = specNonEmptyStringOrNull(app.Spec, specSchedulingClass)

	return diags
}

type infoModel struct {
	infoSpec
	moduleIdentity
}

func (m *infoModel) flatten(app *client.Application) diag.Diagnostics {
	m.flattenIdentity(app)

	diags := m.flattenSpec(context.Background(), app.Spec)

	return diags
}

type monitoringModel struct {
	monitoringSpec
	moduleIdentity
}

func (m *monitoringModel) flatten(app *client.Application) diag.Diagnostics {
	m.flattenIdentity(app)

	diags := m.flattenSpec(context.Background(), app.Spec)
	m.SchedulingClass = specNonEmptyStringOrNull(app.Spec, specSchedulingClass)

	return diags
}

type seaweedfsModel struct {
	seaweedfsSpec
	moduleIdentity
}

func (m *seaweedfsModel) flatten(app *client.Application) diag.Diagnostics {
	m.flattenIdentity(app)

	diags := m.flattenSpec(context.Background(), app.Spec)
	m.SchedulingClass = specNonEmptyStringOrNull(app.Spec, specSchedulingClass)

	return diags
}
