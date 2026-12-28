package provider

import (
	"context"

	"github.com/cozystack/terraform-provider-cozystack/internal/client"
	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-framework/types"
)

// postgresqlModel maps the cozystack_postgres schema to Go types.
type postgresqlModel struct {
	postgresSpec

	ID           types.String `tfsdk:"id"`
	Name         types.String `tfsdk:"name"`
	Namespace    types.String `tfsdk:"namespace"`
	Ready        types.Bool   `tfsdk:"ready"`
	ChartVersion types.String `tfsdk:"chart_version"`
	UID          types.String `tfsdk:"uid"`
	Endpoints    types.Object `tfsdk:"endpoints"`

	SchedulingClass types.String `tfsdk:"scheduling_class"`
}

const attrBootstrap = "bootstrap"

func pgConnectionObjectType() map[string]attr.Type {
	return map[string]attr.Type{
		"host":      types.StringType,
		"read_host": types.StringType,
		"port":      types.Int64Type,
	}
}

type postgresqlResourceModel struct {
	postgresqlModel

	WaitForReady types.Bool   `tfsdk:"wait_for_ready"`
	WaitTimeout  types.String `tfsdk:"wait_timeout"`
}

func (m *postgresqlResourceModel) waitConfig() (types.Bool, types.String) {
	return m.WaitForReady, m.WaitTimeout
}

func (m *postgresqlModel) identity() (string, string) {
	return m.Namespace.ValueString(), m.Name.ValueString()
}

func (m *postgresqlModel) expand(ctx context.Context) (*client.Application, diag.Diagnostics) {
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

// readOutputs reads the CNPG connection endpoints, which the operator exposes as
// the Services `postgres-<name>-rw` (primary) and `postgres-<name>-ro` (replicas).
// They appear asynchronously, so an absent primary Service leaves endpoints null.
func (m *postgresqlModel) readOutputs(ctx context.Context, api *client.Client) diag.Diagnostics {
	var diags diag.Diagnostics

	m.Endpoints = types.ObjectNull(pgConnectionObjectType())

	namespace, name := m.identity()
	release := "postgres-" + name

	primary, found, err := api.GetServiceEndpoint(ctx, namespace, release+"-rw")
	if err != nil {
		diags.Append(outputsReadError("Unable to read PostgreSQL connection endpoint", err))

		return diags
	}

	if !found {
		return diags
	}

	readHost := types.StringNull()

	replica, replicaFound, replicaErr := api.GetServiceEndpoint(ctx, namespace, release+"-ro")
	if replicaErr != nil {
		diags.Append(outputsReadError("Unable to read PostgreSQL read endpoint", replicaErr))

		return diags
	}

	if replicaFound {
		readHost = types.StringValue(replica.Host)
	}

	m.Endpoints = types.ObjectValueMust(pgConnectionObjectType(), map[string]attr.Value{
		"host":      types.StringValue(primary.Host),
		"read_host": readHost,
		"port":      types.Int64Value(primary.Port),
	})

	return diags
}

// outputsPending reports whether the primary Service is still absent.
func (m *postgresqlModel) outputsPending() bool {
	return m.Endpoints.IsNull()
}

func (m *postgresqlModel) flatten(app *client.Application) diag.Diagnostics {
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

// unplannedLive reports a bootstrap block that changed since the state was
// read. A restore writes the block when it starts and when it ends, together
// with users, databases and the S3 settings, and the update would put the
// values from before that back.
func (m *postgresqlResourceModel) unplannedLive(ctx context.Context, state tfsdk.State, diags *diag.Diagnostics) func(live map[string]any) []string {
	var stored types.Object

	diags.Append(state.GetAttribute(ctx, path.Root(attrBootstrap), &stored)...)

	return func(live map[string]any) []string {
		var current postgresSpec

		liveDiags := current.flattenSpec(ctx, map[string]any{attrBootstrap: live[attrBootstrap]})
		if stored.IsNull() || !liveDiags.HasError() && current.Bootstrap.Equal(stored) {
			return nil
		}

		return []string{attrBootstrap}
	}
}
