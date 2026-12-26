package provider

import (
	"context"
	"strings"
	"testing"

	"github.com/cozystack/terraform-provider-cozystack/internal/client"
	"github.com/hashicorp/terraform-plugin-framework/datasource"
	fwprovider "github.com/hashicorp/terraform-plugin-framework/provider"
	"github.com/hashicorp/terraform-plugin-framework/providerserver"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	rschema "github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-go/tfprotov6"
	"github.com/hashicorp/terraform-plugin-go/tftypes"
)

// fakeAPIProvider serves one resource against a fake API.
type fakeAPIProvider struct {
	api         *client.Client
	newResource func() resource.Resource
}

func (fakeAPIProvider) Metadata(_ context.Context, _ fwprovider.MetadataRequest, resp *fwprovider.MetadataResponse) {
	resp.TypeName = "cozystack"
}

func (fakeAPIProvider) Schema(context.Context, fwprovider.SchemaRequest, *fwprovider.SchemaResponse) {
}

func (p fakeAPIProvider) Configure(_ context.Context, _ fwprovider.ConfigureRequest, resp *fwprovider.ConfigureResponse) {
	resp.ResourceData = p.api
}

func (p fakeAPIProvider) Resources(context.Context) []func() resource.Resource {
	return []func() resource.Resource{p.newResource}
}

func (fakeAPIProvider) DataSources(context.Context) []func() datasource.DataSource { return nil }

// kindServer drives one resource through the provider server against a fake API.
type kindServer struct {
	t          *testing.T
	server     tfprotov6.ProviderServer
	typeName   string
	schema     rschema.Schema
	objectType tftypes.Type
}

func newKindServer(t *testing.T, typeName string, schema rschema.Schema, api *client.Client, newResource func() resource.Resource) *kindServer {
	t.Helper()

	ctx := context.Background()
	h := &kindServer{
		t: t, server: providerserver.NewProtocol6(fakeAPIProvider{api: api, newResource: newResource})(),
		typeName: typeName, schema: schema, objectType: schema.Type().TerraformType(ctx),
	}

	providerConfig, err := tfprotov6.NewDynamicValue(tftypes.Object{}, tftypes.NewValue(tftypes.Object{}, map[string]tftypes.Value{}))
	if err != nil {
		t.Fatal(err)
	}

	configured, err := h.server.ConfigureProvider(ctx, &tfprotov6.ConfigureProviderRequest{Config: &providerConfig})
	if err != nil {
		t.Fatal(err)
	}

	h.failOn("configure", configured.Diagnostics)

	return h
}

func (h *kindServer) dynamic(value tftypes.Value) *tfprotov6.DynamicValue {
	encoded, err := tfprotov6.NewDynamicValue(h.objectType, value)
	if err != nil {
		h.t.Fatal(err)
	}

	return &encoded
}

func (h *kindServer) failOn(step string, diagnostics []*tfprotov6.Diagnostic) {
	for _, diagnostic := range diagnostics {
		if diagnostic.Severity == tfprotov6.DiagnosticSeverityError {
			h.t.Fatalf("%s: %s: %s", step, diagnostic.Summary, diagnostic.Detail)
		}
	}
}

func (h *kindServer) plan(step string, prior, config tftypes.Value, private []byte) *tfprotov6.PlanResourceChangeResponse {
	planned := h.planUnchecked(prior, config, private)
	h.failOn(step, planned.Diagnostics)

	return planned
}

// planUnchecked returns a plan with its errors.
func (h *kindServer) planUnchecked(prior, config tftypes.Value, private []byte) *tfprotov6.PlanResourceChangeResponse {
	proposed := config
	if !prior.IsNull() {
		proposed = proposedNewState(context.Background(), h.t, h.schema, prior, config)
	}

	planned, err := h.server.PlanResourceChange(context.Background(), &tfprotov6.PlanResourceChangeRequest{
		TypeName: h.typeName, PriorState: h.dynamic(prior), Config: h.dynamic(config),
		ProposedNewState: h.dynamic(proposed), PriorPrivate: private,
	})
	if err != nil {
		h.t.Fatal(err)
	}

	return planned
}

// apply also fails on what Terraform reports as an inconsistent result.
func (h *kindServer) apply(prior, config tftypes.Value, planned *tfprotov6.PlanResourceChangeResponse) (*tfprotov6.ApplyResourceChangeResponse, tftypes.Value) {
	applied, state, inconsistent := h.applyUnchecked(prior, config, planned)
	for _, difference := range inconsistent {
		h.t.Errorf("inconsistent result after apply: %s", difference)
	}

	if !strings.Contains(summaries(applied.Diagnostics), "ERROR") && !state.IsFullyKnown() {
		h.t.Errorf("the state holds unknown values after apply: %s", state)
	}

	return applied, state
}

// applyUnchecked returns what Terraform reports as an inconsistent result: a
// value the plan knows that the new state does not hold.
func (h *kindServer) applyUnchecked(
	prior, config tftypes.Value,
	planned *tfprotov6.PlanResourceChangeResponse,
) (*tfprotov6.ApplyResourceChangeResponse, tftypes.Value, []tftypes.ValueDiff) {
	applied, err := h.server.ApplyResourceChange(context.Background(), &tfprotov6.ApplyResourceChangeRequest{
		TypeName: h.typeName, PriorState: h.dynamic(prior), PlannedState: planned.PlannedState,
		Config: h.dynamic(config), PlannedPrivate: planned.PlannedPrivate,
	})
	if err != nil {
		h.t.Fatal(err)
	}

	state, err := applied.NewState.Unmarshal(h.objectType)
	if err != nil {
		h.t.Fatal(err)
	}

	expected, err := planned.PlannedState.Unmarshal(h.objectType)
	if err != nil {
		h.t.Fatal(err)
	}

	differences, err := expected.Diff(state)
	if err != nil {
		h.t.Fatal(err)
	}

	var inconsistent []tftypes.ValueDiff

	for _, difference := range differences {
		// Diff compares only the length or the keys of a collection; each
		// element is a difference of its own.
		if len(applied.Diagnostics) == 0 && difference.Value1 != nil && difference.Value1.IsKnown() {
			inconsistent = append(inconsistent, difference)
		}
	}

	return applied, state, inconsistent
}
