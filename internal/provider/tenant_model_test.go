package provider

import (
	"context"
	"reflect"
	"testing"

	"github.com/cozystack/cozystack/api/apps/v1alpha1/tenant"
	"github.com/cozystack/terraform-provider-cozystack/internal/client"
	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-go/tftypes"
)

func tenantQuotas(quotas map[string]attr.Value) types.Map {
	return types.MapValueMust(types.StringType, quotas)
}

func fullTenantModel() tenantModel {
	str, flag := types.StringValue, types.BoolValue

	return tenantModel{
		Name:      str("dev"),
		Namespace: str("tenant-root"),
		tenantSpec: tenantSpec{
			AllowedSchedulingClasses: types.ListValueMust(types.StringType, []attr.Value{str("gpu-west"), str("gpu-east")}),
			Computeplane:             flag(true),
			Etcd:                     flag(true),
			Gateway:                  flag(true),
			GatewayClass:             str("edge"),
			Host:                     str("dev.example.test"),
			Ingress:                  flag(true),
			Monitoring:               flag(true),
			ResourceQuotas:           tenantQuotas(map[string]attr.Value{"cpu": str("4"), "memory": str("8Gi")}),
			SchedulingClass:          str("default"),
			Seaweedfs:                flag(true),
			TracingCentral:           flag(true),
		},
	}
}

func fullTenantSpec() map[string]any {
	return map[string]any{
		"allowedSchedulingClasses": []any{"gpu-west", "gpu-east"},
		"computeplane":             true,
		"etcd":                     true,
		"gateway":                  true,
		"gatewayClass":             "edge",
		"host":                     "dev.example.test",
		"ingress":                  true,
		"monitoring":               true,
		"resourceQuotas":           map[string]any{"cpu": "4", "memory": "8Gi"},
		"schedulingClass":          "default",
		"seaweedfs":                true,
		"tracingCentral":           true,
	}
}

func TestTenantExpand(t *testing.T) {
	t.Parallel()

	model := fullTenantModel()

	got, diags := model.expand(context.Background())
	if diags.HasError() {
		t.Fatalf("expand diagnostics: %v", diags)
	}

	if want := fullTenantSpec(); !reflect.DeepEqual(got.Spec, want) {
		t.Errorf("spec = %#v, want %#v", got.Spec, want)
	}

	if got.Name != "dev" || got.Namespace != "tenant-root" {
		t.Errorf("identity = %s/%s, want tenant-root/dev", got.Namespace, got.Name)
	}

	assertManagedKeys(t, got.Spec, client.TenantResource())
	assertSpecCoverage(t, got.Spec, tenant.ConfigSpec{})
}

func TestTenantFlatten_RoundTrip(t *testing.T) {
	t.Parallel()

	var model tenantModel

	app := &client.Application{
		Name: "dev", Namespace: "tenant-root", UID: "uid-1", Spec: fullTenantSpec(),
		Status: client.ApplicationStatus{Version: "1.4.2", Ready: true, Raw: map[string]any{"namespace": "tenant-dev"}},
	}
	if diags := model.flatten(app); diags.HasError() {
		t.Fatalf("flatten diagnostics: %v", diags)
	}

	want := fullTenantModel()
	want.ID, want.UID = types.StringValue("tenant-root/dev"), types.StringValue("uid-1")
	want.StatusNamespace, want.Version, want.Ready = types.StringValue("tenant-dev"), types.StringValue("1.4.2"), types.BoolValue(true)

	if !reflect.DeepEqual(model, want) {
		t.Errorf("model = %v, want %v", model, want)
	}
}

func TestTenantFlattenReadsEmptyCollections(t *testing.T) {
	t.Parallel()

	var model tenantModel

	app := &client.Application{Spec: map[string]any{"allowedSchedulingClasses": []any{}, "resourceQuotas": map[string]any{}}}
	if diags := model.flatten(app); diags.HasError() {
		t.Fatalf("flatten diagnostics: %v", diags)
	}

	if want := types.ListValueMust(types.StringType, []attr.Value{}); !model.AllowedSchedulingClasses.Equal(want) {
		t.Errorf("allowed_scheduling_classes = %v, want an empty list", model.AllowedSchedulingClasses)
	}

	if want := tenantQuotas(nil); !model.ResourceQuotas.Equal(want) {
		t.Errorf("resource_quotas = %v, want an empty map", model.ResourceQuotas)
	}
}

func TestTenantFlattenReportsAValueOfAnotherType(t *testing.T) {
	t.Parallel()

	var model tenantModel

	if diags := model.flatten(&client.Application{Spec: map[string]any{"etcd": "yes"}}); !diags.HasError() {
		t.Error("no error for an etcd flag that is not a boolean")
	}
}

func TestTenantModelFitsBothSchemas(t *testing.T) {
	t.Parallel()

	ctx := context.Background()
	model := fullTenantModel()

	dataSource := tenantDataSourceSchema()
	dataSourceState := tfsdk.State{Schema: dataSource, Raw: tftypes.NewValue(dataSource.Type().TerraformType(ctx), nil)}

	if diags := dataSourceState.Set(ctx, &model); diags.HasError() {
		t.Fatalf("data source state.Set: %v", diags)
	}

	resource := tenantSchema()
	resourceState := tfsdk.State{Schema: resource, Raw: tftypes.NewValue(resource.Type().TerraformType(ctx), nil)}

	if diags := resourceState.Set(ctx, storedTenant()); diags.HasError() {
		t.Fatalf("resource state.Set: %v", diags)
	}
}

func storedTenant() *tenantResourceModel {
	prior := &tenantResourceModel{
		tenantModel:  fullTenantModel(),
		WaitForReady: types.BoolValue(false),
		WaitTimeout:  types.StringValue("10m"),
	}
	prior.ID = types.StringValue("tenant-root/dev")
	prior.Ready = types.BoolValue(true)
	prior.Version = types.StringValue("1.0.0")
	prior.StatusNamespace = types.StringValue("tenant-dev")
	prior.UID = types.StringValue("uid-1")

	return prior
}

func withoutTenantSpec(model *tenantResourceModel) {
	withoutComputedValues(tenantSchema(), &model.tenantSpec)
	withTypedNullsIn(context.Background(), tenantSchema(), &model.tenantModel)
}

func withoutTenantSpecValues(prior *tenantResourceModel) *tenantResourceModel {
	config := *prior
	config.ID, config.UID, config.Version, config.StatusNamespace = types.StringNull(), types.StringNull(), types.StringNull(), types.StringNull()
	config.Ready = types.BoolNull()
	withoutTenantSpec(&config)

	return &config
}

func TestTenantRemovedValuesPlanNoChange(t *testing.T) {
	t.Parallel()

	prior := storedTenant()

	plan, replace := planUpdateReplacing(t, "cozystack_tenant", tenantSchema(), prior, withoutTenantSpecValues(prior))
	if want := modelRaw(context.Background(), t, tenantSchema(), prior); !plan.Raw.Equal(want) {
		t.Errorf("planned %v, want the stored object %v", plan.Raw, want)
	}

	if len(replace) > 0 {
		t.Errorf("replacement planned for %v", replace)
	}
}

func TestTenantUpdateWritesTheLiveSpec(t *testing.T) {
	t.Parallel()

	unchanged := func(*tenantResourceModel) {}
	otherChange := func(config *tenantResourceModel) { config.WaitTimeout = types.StringValue("20m") }

	for name, tt := range map[string]struct {
		prior, config func(*tenantResourceModel)
		want          func(spec map[string]any)
	}{
		"the configuration leaves everything out": {unchanged, otherChange, func(map[string]any) {}},
		"state lacks the spec": {
			withoutTenantSpec,
			func(config *tenantResourceModel) { config.Ingress = types.BoolValue(false) },
			func(spec map[string]any) { spec["ingress"] = false },
		},
		"state lacks the new attributes": {
			func(prior *tenantResourceModel) {
				prior.Computeplane, prior.GatewayClass = types.BoolNull(), types.StringNull()
			},
			func(config *tenantResourceModel) { config.Ingress = types.BoolValue(false) },
			func(spec map[string]any) { spec["ingress"] = false },
		},
		"the configuration turns the services off": {
			unchanged,
			func(config *tenantResourceModel) {
				config.Etcd, config.Monitoring, config.Computeplane = types.BoolValue(false), types.BoolValue(false), types.BoolValue(false)
			},
			func(spec map[string]any) {
				spec["etcd"], spec["monitoring"], spec["computeplane"] = false, false, false
			},
		},
		"the configuration drops one quota and changes another": {
			unchanged,
			func(config *tenantResourceModel) {
				config.ResourceQuotas = tenantQuotas(map[string]attr.Value{"cpu": types.StringValue("6")})
			},
			func(spec map[string]any) { spec["resourceQuotas"] = map[string]any{"cpu": "6"} },
		},
		"the configuration empties the strings and the collections": {
			unchanged,
			func(config *tenantResourceModel) {
				config.Host, config.GatewayClass, config.SchedulingClass = types.StringValue(""), types.StringValue(""), types.StringValue("")
				config.ResourceQuotas = tenantQuotas(nil)
				config.AllowedSchedulingClasses = types.ListValueMust(types.StringType, []attr.Value{})
			},
			func(spec map[string]any) {
				spec["host"], spec["gatewayClass"], spec["schedulingClass"] = "", "", ""
				spec["resourceQuotas"], spec["allowedSchedulingClasses"] = map[string]any{}, []any{}
			},
		},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			ctx := context.Background()
			res := client.TenantResource()

			api := applicationClient(res, "dev", fullTenantSpec())
			h := newKindServer(t, "cozystack_tenant", tenantSchema(), api,
				newAppResource[tenantResourceModel, *tenantResourceModel](res, "tenant", tenantSchema))

			prior := storedTenant()
			config := withoutTenantSpecValues(prior)

			tt.prior(prior)
			tt.config(config)

			priorRaw, configRaw := modelRaw(ctx, t, h.schema, prior), modelRaw(ctx, t, h.schema, config)

			applied, state := h.apply(h.writing(priorRaw), configRaw, h.plan("plan", priorRaw, configRaw, nil))
			h.failOn("apply", applied.Diagnostics)

			again, err := h.plan("plan again", state, configRaw, applied.Private).PlannedState.Unmarshal(h.objectType)
			if err != nil {
				t.Fatal(err)
			}

			if !again.Equal(state) {
				t.Errorf("the plan after the update changes %v to %v", state, again)
			}

			got, err := api.Get(ctx, res, "tenant-root", "dev")
			if err != nil {
				t.Fatal(err)
			}

			want := fullTenantSpec()
			tt.want(want)

			if !reflect.DeepEqual(got.Spec, want) {
				t.Errorf("spec after update = %v, want %v", got.Spec, want)
			}
		})
	}
}

// The planned status_namespace of a tenant is the namespace another resource is
// configured with, so an unknown one would plan the replacement of that resource.
func TestTenantUpdateKeepsDependentResources(t *testing.T) {
	t.Parallel()

	tenant := newKindServer(t, "cozystack_tenant", tenantSchema(), applicationClient(client.TenantResource(), "teama", fullTenantSpec()),
		newAppResource[tenantResourceModel, *tenantResourceModel](client.TenantResource(), "tenant", tenantSchema))
	state := tenant.read("teama")

	planned, err := tenant.plan("tenant", state, tenant.unrelatedChange(state, true), nil).PlannedState.Unmarshal(tenant.objectType)
	if err != nil {
		t.Fatal(err)
	}

	namespace := rawAttribute(t, planned, "status_namespace")
	if want := tftypes.NewValue(tftypes.String, "tenant-teama"); !namespace.Equal(want) {
		t.Errorf("status_namespace = %v, want %v", namespace, want)
	}

	kind := keepStoredKinds()["qdrant"]
	dependent := newKindServer(t, kind.typeName, kind.schema(), applicationClient(kind.res, "db", kind.specs[0]), kind.resource)
	prior := withRawAttribute(t, dependent.read("db"), attrNamespace, tftypes.NewValue(tftypes.String, "tenant-teama"))
	config := withRawAttribute(t, dependent.unrelatedChange(prior, true), attrNamespace, namespace)

	if replace := dependent.plan("dependent", prior, config, nil).RequiresReplace; len(replace) > 0 {
		t.Errorf("the update of the tenant replaces the dependent resource over %v", replace)
	}
}
