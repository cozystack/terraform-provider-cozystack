package provider

import (
	"context"
	"reflect"
	"slices"
	"testing"

	"github.com/cozystack/terraform-provider-cozystack/internal/client"
	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/types"
)

func vpcCozyplaneGateway(enabled, nat, ingress bool, class string) types.Object {
	return schemaBlock(vpcCozyplaneSchema(), map[string]attr.Value{
		"enabled": types.BoolValue(enabled), "nat": types.BoolValue(nat),
		"ingress_load_balancer": types.BoolValue(ingress), "load_balancer_class": types.StringValue(class),
	}, "gateway")
}

func vpcCozyplanePeer(namespace, name string) map[string]attr.Value {
	return map[string]attr.Value{"tenant_namespace": types.StringValue(namespace), "vpc_name": types.StringValue(name)}
}

func fullVPCCozyplaneModel() vpcCozyplaneModel {
	return vpcCozyplaneModel{
		Name:      types.StringValue("net"),
		Namespace: types.StringValue("tenant-root"),
		vpcCozyplaneSpec: vpcCozyplaneSpec{
			Cidrs:   vpcCIDRs("10.10.0.0/24", "2001:db8::/64"),
			Mtu:     types.Int64Value(1400),
			Gateway: vpcCozyplaneGateway(true, false, true, "metallb"),
			Peers:   schemaObjects(vpcCozyplaneSchema(), "peers", vpcCozyplanePeer("tenant-foo", "net"), vpcCozyplanePeer("tenant-foo", "other")),
		},
	}
}

func fullVPCCozyplaneSpec() map[string]any {
	return map[string]any{
		"cidrs":   []any{"10.10.0.0/24", "2001:db8::/64"},
		"mtu":     int64(1400),
		"gateway": map[string]any{"enabled": true, "nat": false, "ingressLoadBalancer": true, "loadBalancerClass": "metallb"},
		"peers": []any{
			map[string]any{"tenantNamespace": "tenant-foo", "vpcName": "net"},
			map[string]any{"tenantNamespace": "tenant-foo", "vpcName": "other"},
		},
	}
}

func TestVPCCozyplaneExpand(t *testing.T) {
	t.Parallel()

	model := fullVPCCozyplaneModel()

	got, diags := model.expand(context.Background())
	if diags.HasError() {
		t.Fatalf("expand diagnostics: %v", diags)
	}

	if want := fullVPCCozyplaneSpec(); !reflect.DeepEqual(got.Spec, want) {
		t.Errorf("spec = %#v, want %#v", got.Spec, want)
	}

	assertManagedKeys(t, got.Spec, client.VPCCozyplaneResource())
}

func TestVPCCozyplaneFlatten_RoundTrip(t *testing.T) {
	t.Parallel()

	var model vpcCozyplaneModel

	app := &client.Application{Name: "net", Namespace: "tenant-root", Spec: fullVPCCozyplaneSpec()}
	if diags := model.flatten(app); diags.HasError() {
		t.Fatalf("flatten diagnostics: %v", diags)
	}

	if want := fullVPCCozyplaneModel(); !reflect.DeepEqual(model.vpcCozyplaneSpec, want.vpcCozyplaneSpec) {
		t.Errorf("model = %v, want %v", model, want)
	}
}

func TestVPCCozyplaneCIDRsAreChecked(t *testing.T) {
	t.Parallel()

	for name, tt := range map[string]struct {
		cidrs types.List
		want  string
	}{
		"both families":          {vpcCIDRs("10.0.0.0/24", "2001:db8::/64"), ""},
		"an unknown list":        {types.ListUnknown(types.StringType), ""},
		"an unknown range":       {types.ListValueMust(types.StringType, []attr.Value{types.StringUnknown()}), ""},
		"left out":               {types.ListNull(types.StringType), "Missing Configuration for Required Attribute"},
		"an empty list":          {vpcCIDRs(), "Invalid Attribute Value"},
		"a null":                 {types.ListValueMust(types.StringType, []attr.Value{types.StringNull()}), "Null List Value"},
		"an IPv4 host address":   {vpcCIDRs("10.0.0.5/24"), "Invalid CIDR"},
		"an IPv6 host address":   {vpcCIDRs("2001:db8::5/64"), "Invalid CIDR"},
		"an IPv6 range in full":  {vpcCIDRs("2001:0db8::/64"), "Invalid CIDR"},
		"no prefix length":       {vpcCIDRs("10.0.0.0"), "Invalid CIDR"},
		"an IPv4-mapped range":   {vpcCIDRs("::ffff:10.0.0.0/120"), "Invalid CIDR"},
		"a wrong second element": {vpcCIDRs("10.0.0.0/24", "x"), "Invalid CIDR"},
	} {
		config := withoutVPCCozyplaneSpecValues(storedVPCCozyplane())
		config.Cidrs = tt.cidrs

		got := configErrors(t, "cozystack_vpc_cozyplane", vpcCozyplaneSchema(), config)
		if tt.want == "" && len(got) > 0 || tt.want != "" && !slices.Equal(got, []string{tt.want}) {
			t.Errorf("%s: errors %v, want %q", name, got, tt.want)
		}
	}
}

func storedVPCCozyplane() *vpcCozyplaneResourceModel {
	prior := &vpcCozyplaneResourceModel{
		vpcCozyplaneModel: fullVPCCozyplaneModel(),
		WaitForReady:      types.BoolValue(false),
		WaitTimeout:       types.StringValue("10m"),
	}
	prior.ID = types.StringValue("tenant-root/net")
	prior.Ready = types.BoolValue(true)
	prior.ChartVersion = types.StringValue("1.0.0")
	prior.UID = types.StringValue("uid-1")

	return prior
}

func withoutVPCCozyplaneSpecValues(prior *vpcCozyplaneResourceModel) *vpcCozyplaneResourceModel {
	config := *prior
	config.ID, config.UID, config.ChartVersion = types.StringNull(), types.StringNull(), types.StringNull()
	config.Ready = types.BoolNull()

	withoutComputedValues(vpcCozyplaneSchema(), &config.vpcCozyplaneSpec)
	withTypedNullsIn(context.Background(), vpcCozyplaneSchema(), &config.vpcCozyplaneModel)

	return &config
}

func TestVPCCozyplaneRemovedValuesPlanNoChange(t *testing.T) {
	t.Parallel()

	prior := storedVPCCozyplane()

	plan, replace := planUpdateReplacing(t, "cozystack_vpc_cozyplane", vpcCozyplaneSchema(), prior, withoutVPCCozyplaneSpecValues(prior))
	if want := modelRaw(context.Background(), t, vpcCozyplaneSchema(), prior); !plan.Raw.Equal(want) {
		t.Errorf("planned %v, want the stored object %v", plan.Raw, want)
	}

	if len(replace) > 0 {
		t.Errorf("replacement planned for %v", replace)
	}
}

func TestVPCCozyplaneUpdateWritesTheLiveSpec(t *testing.T) {
	t.Parallel()

	for name, tt := range map[string]struct {
		config func(*vpcCozyplaneResourceModel)
		want   func(spec map[string]any)
	}{
		"the configuration sets only the ranges": {
			func(config *vpcCozyplaneResourceModel) { config.WaitTimeout = types.StringValue("20m") }, func(map[string]any) {},
		},
		"the configuration only disables the gateway": {
			func(config *vpcCozyplaneResourceModel) {
				config.Gateway = schemaBlock(vpcCozyplaneSchema(), map[string]attr.Value{"enabled": types.BoolValue(false)}, "gateway")
			},
			func(spec map[string]any) {
				gateway, _ := spec["gateway"].(map[string]any)
				gateway["enabled"], gateway["ingressLoadBalancer"] = false, false
			},
		},
		"the configuration drops the first peer": {
			func(config *vpcCozyplaneResourceModel) {
				config.Peers = schemaObjects(vpcCozyplaneSchema(), "peers", vpcCozyplanePeer("tenant-foo", "other"))
			},
			func(spec map[string]any) {
				spec["peers"] = []any{map[string]any{"tenantNamespace": "tenant-foo", "vpcName": "other"}}
			},
		},
		"the configuration empties the peers": {
			func(config *vpcCozyplaneResourceModel) {
				config.Peers = schemaObjects(vpcCozyplaneSchema(), "peers")
			},
			func(spec map[string]any) { spec["peers"] = []any{} },
		},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			ctx := context.Background()
			res := client.VPCCozyplaneResource()
			api := applicationClient(res, "net", fullVPCCozyplaneSpec())
			h := newKindServer(t, "cozystack_vpc_cozyplane", vpcCozyplaneSchema(), api,
				newAppResource[vpcCozyplaneResourceModel, *vpcCozyplaneResourceModel](res, "vpc_cozyplane", vpcCozyplaneSchema))

			prior := storedVPCCozyplane()
			config := withoutVPCCozyplaneSpecValues(prior)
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

			got, err := api.Get(ctx, res, "tenant-root", "net")
			if err != nil {
				t.Fatal(err)
			}

			want := fullVPCCozyplaneSpec()
			tt.want(want)

			if !reflect.DeepEqual(got.Spec, want) {
				t.Errorf("spec after update = %v, want %v", got.Spec, want)
			}
		})
	}
}
