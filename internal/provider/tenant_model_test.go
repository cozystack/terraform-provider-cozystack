package provider

import (
	"context"
	"testing"

	"github.com/cozystack/cozystack/api/apps/v1alpha1/tenant"
	"github.com/cozystack/terraform-provider-cozystack/internal/client"
	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/types"
)

func fullModel() tenantModel {
	return tenantModel{
		Name:            types.StringValue("dev"),
		Namespace:       types.StringValue("tenant-root"),
		Host:            types.StringValue("dev.example.test"),
		Etcd:            types.BoolValue(true),
		Monitoring:      types.BoolValue(true),
		TracingCentral:  types.BoolValue(true),
		Ingress:         types.BoolValue(false),
		Gateway:         types.BoolValue(true),
		Seaweedfs:       types.BoolValue(false),
		SchedulingClass: types.StringValue("default"),
		ResourceQuotas: types.MapValueMust(types.StringType, map[string]attr.Value{
			"cpu":    types.StringValue("4"),
			"memory": types.StringValue("8Gi"),
		}),
	}
}

func TestExpand_CoreFields(t *testing.T) {
	t.Parallel()

	model := fullModel()

	got, diags := model.expand(context.Background())
	if diags.HasError() {
		t.Fatalf("expand diagnostics: %v", diags)
	}

	if got.Name != "dev" || got.Namespace != "tenant-root" {
		t.Errorf("identity = %s/%s, want tenant-root/dev", got.Namespace, got.Name)
	}
	if got.Spec["host"] != "dev.example.test" {
		t.Errorf("spec.host = %v, want dev.example.test", got.Spec["host"])
	}
	if got.Spec["etcd"] != true {
		t.Errorf("spec.etcd = %v, want true", got.Spec["etcd"])
	}
	if got.Spec["ingress"] != false {
		t.Errorf("spec.ingress = %v, want false", got.Spec["ingress"])
	}
	if got.Spec["tracingCentral"] != true {
		t.Errorf("spec.tracingCentral = %v, want true", got.Spec["tracingCentral"])
	}
	if got.Spec["schedulingClass"] != "default" {
		t.Errorf("spec.schedulingClass = %v, want default", got.Spec["schedulingClass"])
	}
}

func TestExpand_ResourceQuotas(t *testing.T) {
	t.Parallel()

	model := fullModel()

	got, diags := model.expand(context.Background())
	if diags.HasError() {
		t.Fatalf("expand diagnostics: %v", diags)
	}

	quotas, ok := got.Spec["resourceQuotas"].(map[string]any)
	if !ok {
		t.Fatalf("spec.resourceQuotas type = %T, want map[string]any", got.Spec["resourceQuotas"])
	}
	if quotas["cpu"] != "4" || quotas["memory"] != "8Gi" {
		t.Errorf("resourceQuotas = %v, want cpu=4 memory=8Gi", quotas)
	}
}

func TestExpand_NullQuotasYieldEmptyMap(t *testing.T) {
	t.Parallel()

	model := fullModel()
	model.ResourceQuotas = types.MapNull(types.StringType)

	got, diags := model.expand(context.Background())
	if diags.HasError() {
		t.Fatalf("expand diagnostics: %v", diags)
	}

	quotas, ok := got.Spec["resourceQuotas"].(map[string]any)
	if !ok {
		t.Fatalf("spec.resourceQuotas type = %T, want map[string]any", got.Spec["resourceQuotas"])
	}
	if len(quotas) != 0 {
		t.Errorf("resourceQuotas = %v, want empty", quotas)
	}
}

// gateway is a plain bool with a false default, like the other toggles: both
// values are written, so the spec states the choice instead of leaving it to the
// chart.
func TestExpand_GatewayWritesBothValues(t *testing.T) {
	t.Parallel()

	for _, want := range []bool{true, false} {
		model := fullModel()
		model.Gateway = types.BoolValue(want)

		got, diags := model.expand(context.Background())
		if diags.HasError() {
			t.Fatalf("expand diagnostics: %v", diags)
		}

		if raw, ok := got.Spec["gateway"]; !ok || raw != want {
			t.Errorf("gateway = %v (present %v), want %v", raw, ok, want)
		}
	}
}

func TestFlatten_RoundTrip(t *testing.T) {
	t.Parallel()

	tn := &client.Application{
		Name:      "dev",
		Namespace: "tenant-root",
		Spec: map[string]any{
			"host":            "dev.example.test",
			"etcd":            true,
			"monitoring":      false,
			"tracingCentral":  true,
			"ingress":         true,
			"gateway":         true,
			"seaweedfs":       false,
			"schedulingClass": "default",
			"resourceQuotas":  map[string]any{"cpu": "4"},
		},
		Status: client.ApplicationStatus{
			Version: "1.4.2",
			Ready:   true,
			Raw:     map[string]any{"namespace": "tenant-dev"},
		},
	}

	var model tenantModel

	diags := model.flatten(tn)
	if diags.HasError() {
		t.Fatalf("flatten diagnostics: %v", diags)
	}

	if model.ID.ValueString() != "tenant-root/dev" {
		t.Errorf("id = %q, want tenant-root/dev", model.ID.ValueString())
	}
	if model.Host.ValueString() != "dev.example.test" {
		t.Errorf("host = %q, want dev.example.test", model.Host.ValueString())
	}
	if !model.Etcd.ValueBool() || model.Monitoring.ValueBool() {
		t.Errorf("etcd/monitoring = %v/%v, want true/false", model.Etcd.ValueBool(), model.Monitoring.ValueBool())
	}
	if !model.TracingCentral.ValueBool() {
		t.Errorf("tracing_central = false, want true")
	}
	if !model.Gateway.ValueBool() {
		t.Errorf("gateway = false, want true")
	}
	if !model.Ready.ValueBool() {
		t.Errorf("ready = false, want true")
	}
	if model.StatusNamespace.ValueString() != "tenant-dev" {
		t.Errorf("status_namespace = %q, want tenant-dev", model.StatusNamespace.ValueString())
	}
	if model.Version.ValueString() != "1.4.2" {
		t.Errorf("version = %q, want 1.4.2", model.Version.ValueString())
	}

	quotas := model.ResourceQuotas.Elements()
	if got := quotas["cpu"]; got == nil || got.(types.String).ValueString() != "4" {
		t.Errorf("resource_quotas[cpu] = %v, want 4", got)
	}
}

func TestFlatten_MissingBoolDefaultsFalse(t *testing.T) {
	t.Parallel()

	tn := &client.Application{
		Name:      "dev",
		Namespace: "tenant-root",
		Spec:      map[string]any{},
	}

	var model tenantModel

	if diags := model.flatten(tn); diags.HasError() {
		t.Fatalf("flatten diagnostics: %v", diags)
	}

	if model.Etcd.ValueBool() || model.Monitoring.ValueBool() || model.TracingCentral.ValueBool() {
		t.Errorf("missing bools should default to false")
	}

	// A null here would contradict the schema default the plan carries and fail
	// the apply as an inconsistent result.
	if model.Gateway.IsNull() || model.Gateway.ValueBool() {
		t.Errorf("gateway = %v for an absent key, want false", model.Gateway)
	}
	if model.Host.ValueString() != "" {
		t.Errorf("missing host should default to empty, got %q", model.Host.ValueString())
	}
}

// TestExpandKeysMatchConfigSpec guards against field-name drift: every spec key
// the provider emits must be a json tag on the pinned tenant.ConfigSpec, and the
// provider must cover all of them.
func TestExpandKeysMatchConfigSpec(t *testing.T) {
	t.Parallel()

	model := fullModel()

	got, diags := model.expand(context.Background())
	if diags.HasError() {
		t.Fatalf("expand diagnostics: %v", diags)
	}

	// Added by the pinned API and not modelled yet.
	assertSpecCoverage(t, got.Spec, tenant.ConfigSpec{}, "gatewayClass", "computeplane",
		"allowedSchedulingClasses",
	)
}
