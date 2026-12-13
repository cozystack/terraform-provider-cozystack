package provider

import (
	"context"
	"reflect"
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
		AllowedSchedulingClasses: types.ListValueMust(types.StringType, []attr.Value{
			types.StringValue("gpu-west"),
		}),
		ResourceQuotas: types.MapValueMust(types.StringType, map[string]attr.Value{
			"cpu":    types.StringValue("4"),
			"memory": types.StringValue("8Gi"),
		}),
		TLSOptions: types.MapValueMust(types.StringType, map[string]attr.Value{
			"example.com/tls-groups": types.StringValue("group-a,group-b"),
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
			"tlsOptions":      map[string]any{"example.com/tls-groups": "group-a"},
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
	if got := model.TLSOptions.Elements()["example.com/tls-groups"]; got != types.StringValue("group-a") {
		t.Errorf("tls_options = %v, want example.com/tls-groups = group-a", model.TLSOptions)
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
// the provider emits must be a json tag on the pinned tenant.ConfigSpec, and
// every tag outside the listed omissions must be emitted.
func TestExpandKeysMatchConfigSpec(t *testing.T) {
	t.Parallel()

	model := fullModel()

	got, diags := model.expand(context.Background())
	if diags.HasError() {
		t.Fatalf("expand diagnostics: %v", diags)
	}

	// tlsOptions is newer than the pinned API module; drop this line when the pin
	// moves to a release that has it.
	delete(got.Spec, "tlsOptions")

	// Added by the pinned API and not modelled yet.
	assertSpecCoverage(t, got.Spec, tenant.ConfigSpec{}, "gatewayClass", "computeplane")
}

// An unset list leaves the key out of the spec.
func TestExpand_AllowedSchedulingClasses(t *testing.T) {
	t.Parallel()

	model := fullModel()

	got, diags := model.expand(context.Background())
	if diags.HasError() {
		t.Fatalf("expand diagnostics: %v", diags)
	}

	if classes := got.Spec[specAllowedSchedulingClasses]; !reflect.DeepEqual(classes, []any{"gpu-west"}) {
		t.Errorf("allowedSchedulingClasses = %#v, want [gpu-west]", classes)
	}

	model.AllowedSchedulingClasses = types.ListNull(types.StringType)

	got, diags = model.expand(context.Background())
	if diags.HasError() {
		t.Fatalf("expand diagnostics: %v", diags)
	}

	if classes, ok := got.Spec[specAllowedSchedulingClasses]; ok {
		t.Errorf("allowedSchedulingClasses = %#v for an unset attribute, want the key left out", classes)
	}
}

// The server's empty default reads back as null, so an unset attribute does not
// drift.
func TestFlatten_AllowedSchedulingClasses(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name string
		spec map[string]any
		want types.List
	}{
		{name: "absent key", spec: map[string]any{}, want: types.ListNull(types.StringType)},
		{
			name: "empty server default",
			spec: map[string]any{specAllowedSchedulingClasses: []any{}},
			want: types.ListNull(types.StringType),
		},
		{
			name: "listed classes",
			spec: map[string]any{specAllowedSchedulingClasses: []any{"gpu-west", "gpu-east"}},
			want: types.ListValueMust(types.StringType, []attr.Value{
				types.StringValue("gpu-west"), types.StringValue("gpu-east"),
			}),
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			var model tenantModel

			if diags := model.flatten(&client.Application{Spec: tt.spec}); diags.HasError() {
				t.Fatalf("flatten diagnostics: %v", diags)
			}

			if !model.AllowedSchedulingClasses.Equal(tt.want) {
				t.Errorf("allowed_scheduling_classes = %v, want %v", model.AllowedSchedulingClasses, tt.want)
			}
		})
	}
}

func TestExpand_TLSOptions(t *testing.T) {
	t.Parallel()

	model := fullModel()

	got, diags := model.expand(context.Background())
	if diags.HasError() {
		t.Fatalf("expand diagnostics: %v", diags)
	}

	opts, ok := got.Spec["tlsOptions"].(map[string]string)
	if !ok || opts["example.com/tls-groups"] != "group-a,group-b" {
		t.Errorf("spec.tlsOptions = %v, want example.com/tls-groups = group-a,group-b", got.Spec["tlsOptions"])
	}

	// An empty or null map leaves the key out, and a missing key reads back as empty.
	for _, empty := range []types.Map{types.MapNull(types.StringType), types.MapValueMust(types.StringType, nil)} {
		model.TLSOptions = empty

		got, diags = model.expand(context.Background())
		if diags.HasError() {
			t.Fatalf("expand diagnostics: %v", diags)
		}

		if _, present := got.Spec["tlsOptions"]; present {
			t.Errorf("spec.tlsOptions = %v for %v, want the key omitted", got.Spec["tlsOptions"], empty)
		}

		var back tenantModel
		if d := back.flatten(got); d.HasError() || back.TLSOptions.IsNull() || len(back.TLSOptions.Elements()) != 0 {
			t.Errorf("flatten without tlsOptions = %v (%v), want an empty map", back.TLSOptions, d)
		}
	}
}
