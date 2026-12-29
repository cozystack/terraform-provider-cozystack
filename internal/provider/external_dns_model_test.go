package provider

import (
	"context"
	"reflect"
	"strings"
	"testing"

	"github.com/cozystack/terraform-provider-cozystack/internal/client"
	"github.com/hashicorp/terraform-plugin-framework/attr"
	rschema "github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-go/tfprotov6"
)

func externalDNSBlock(name string, values map[string]attr.Value) types.Object {
	return schemaBlock(externalDNSSchema(), values, name)
}

func externalDNSStrings(name string, values map[string]string) types.Object {
	attributes := make(map[string]attr.Value, len(values))
	for key, value := range values {
		attributes[key] = types.StringValue(value)
	}

	return externalDNSBlock(name, attributes)
}

func fullExternalDNSModel() externalDNSModel {
	str := types.StringValue

	return externalDNSModel{
		Name:            str("dns"),
		Namespace:       str("tenant-root"),
		SchedulingClass: str("gpu-west"),
		externalDnsSpec: externalDnsSpec{
			AnnotationPrefix: str("dns.example.com/"),
			Aws: externalDNSStrings("aws", map[string]string{
				"access_key_id": "secret-aws-id", "region": "eu-central-1", "secret_access_key": "secret-aws", "zone_type": "public",
			}),
			Azure: externalDNSStrings("azure", map[string]string{
				"aad_client_id": "client", "aad_client_secret": "secret-azure", "resource_group": "dns", "subscription_id": "sub", "tenant_id": "ten",
			}),
			Cloudflare: externalDNSBlock("cloudflare", map[string]attr.Value{
				"api_email": str("dns@example.com"), "api_key": str("secret-cf-key"), "api_token": str("secret-cf-token"), "proxied": types.BoolValue(true),
			}),
			Digitalocean:  externalDNSStrings("digitalocean", map[string]string{"token": "secret-do"}),
			DomainFilters: types.ListValueMust(types.StringType, []attr.Value{str("example.com"), str(".example.org")}),
			Exoscale:      externalDNSStrings("exoscale", map[string]string{"api_key": "secret-exo-key", "api_secret": "secret-exo"}),
			ExtraArgs:     types.ListValueMust(types.StringType, []attr.Value{str("--log-level=debug")}),
			GatewayAPI:    types.BoolValue(true),
			Godaddy:       externalDNSStrings("godaddy", map[string]string{"api_key": "secret-gd-key", "api_secret": "secret-gd"}),
			Google:        externalDNSStrings("google", map[string]string{"project": "dns", "service_account_key": "secret-google"}),
			Linode:        externalDNSStrings("linode", map[string]string{"token": "secret-linode"}),
			Ovh: externalDNSStrings("ovh", map[string]string{
				"application_key": "secret-ovh-key", "application_secret": "secret-ovh", "consumer_key": "secret-ovh-consumer", "endpoint": "ovh-eu",
			}),
			Policy:          str("sync"),
			DNSProvider:     str("cloudflare"),
			Resources:       externalDNSStrings("resources", map[string]string{"cpu": "500m", "memory": "512Mi"}),
			ResourcesPreset: str("t1.medium"),
		},
	}
}

func fullExternalDNSSpec() map[string]any {
	return map[string]any{
		"annotationPrefix": "dns.example.com/",
		"aws": map[string]any{
			"accessKeyId": "secret-aws-id", "region": "eu-central-1", "secretAccessKey": "secret-aws", "zoneType": "public",
		},
		"azure": map[string]any{
			"aadClientId": "client", "aadClientSecret": "secret-azure", "resourceGroup": "dns", "subscriptionId": "sub", "tenantId": "ten",
		},
		"cloudflare": map[string]any{
			"apiEmail": "dns@example.com", "apiKey": "secret-cf-key", "apiToken": "secret-cf-token", "proxied": true,
		},
		"digitalocean":  map[string]any{"token": "secret-do"},
		"domainFilters": []any{"example.com", ".example.org"},
		"exoscale":      map[string]any{"apiKey": "secret-exo-key", "apiSecret": "secret-exo"},
		"extraArgs":     []any{"--log-level=debug"},
		"gatewayAPI":    true,
		"godaddy":       map[string]any{"apiKey": "secret-gd-key", "apiSecret": "secret-gd"},
		"google":        map[string]any{"project": "dns", "serviceAccountKey": "secret-google"},
		"linode":        map[string]any{"token": "secret-linode"},
		"ovh": map[string]any{
			"applicationKey": "secret-ovh-key", "applicationSecret": "secret-ovh", "consumerKey": "secret-ovh-consumer", "endpoint": "ovh-eu",
		},
		"policy":          "sync",
		"provider":        "cloudflare",
		"resources":       map[string]any{"cpu": "500m", "memory": "512Mi"},
		"resourcesPreset": "t1.medium",
		"schedulingClass": "gpu-west",
	}
}

func TestExternalDNSExpand(t *testing.T) {
	t.Parallel()

	model := fullExternalDNSModel()

	got, diags := model.expand(context.Background())
	if diags.HasError() {
		t.Fatalf("expand diagnostics: %v", diags)
	}

	if want := fullExternalDNSSpec(); !reflect.DeepEqual(got.Spec, want) {
		t.Errorf("spec = %#v, want %#v", got.Spec, want)
	}
}

func TestExternalDNSFlatten_RoundTrip(t *testing.T) {
	t.Parallel()

	var model externalDNSModel

	app := &client.Application{Name: "dns", Namespace: "tenant-root", Spec: fullExternalDNSSpec()}
	if diags := model.flatten(app); diags.HasError() {
		t.Fatalf("flatten diagnostics: %v", diags)
	}

	want := fullExternalDNSModel()
	if !reflect.DeepEqual(model.externalDnsSpec, want.externalDnsSpec) || !model.SchedulingClass.Equal(want.SchedulingClass) {
		t.Errorf("model = %v, want %v", model, want)
	}
}

func TestExternalDNSFlattenReportsAValueOfAnotherType(t *testing.T) {
	t.Parallel()

	var model externalDNSModel

	if diags := model.flatten(&client.Application{Spec: map[string]any{"policy": true}}); !diags.HasError() {
		t.Error("no error for a policy that is not a string")
	}
}

func TestExternalDNSExpandWritesTheManagedKeys(t *testing.T) {
	t.Parallel()

	model := fullExternalDNSModel()

	got, diags := model.expand(context.Background())
	if diags.HasError() {
		t.Fatalf("expand diagnostics: %v", diags)
	}

	assertManagedKeys(t, got.Spec, client.ExternalDNSResource())
}

func storedExternalDNS() *externalDNSResourceModel {
	prior := &externalDNSResourceModel{
		externalDNSModel: fullExternalDNSModel(),
		WaitForReady:     types.BoolValue(false),
		WaitTimeout:      types.StringValue("10m"),
	}
	prior.ID = types.StringValue("tenant-root/dns")
	prior.Ready = types.BoolValue(true)
	prior.ChartVersion = types.StringValue("1.0.0")
	prior.UID = types.StringValue("uid-1")

	return prior
}

func withoutExternalDNSSpec(model *externalDNSResourceModel) {
	withoutComputedValues(externalDNSSchema(), &model.externalDnsSpec)
	withTypedNullsIn(context.Background(), externalDNSSchema(), &model.externalDNSModel)
}

// withoutExternalDNSSpecValues is the stored object's configuration after every
// computed generated spec attribute is removed from it.
func withoutExternalDNSSpecValues(prior *externalDNSResourceModel) *externalDNSResourceModel {
	config := *prior
	config.ID, config.UID, config.ChartVersion = types.StringNull(), types.StringNull(), types.StringNull()
	config.Ready = types.BoolNull()
	withoutExternalDNSSpec(&config)

	return &config
}

func TestExternalDNSRemovedValuesPlanNoChange(t *testing.T) {
	t.Parallel()

	prior := storedExternalDNS()

	plan, replace := planUpdateReplacing(t, "cozystack_external_dns", externalDNSSchema(), prior, withoutExternalDNSSpecValues(prior))
	if want := modelRaw(context.Background(), t, externalDNSSchema(), prior); !plan.Raw.Equal(want) {
		t.Errorf("planned %v, want the stored object %v", plan.Raw, want)
	}

	if len(replace) > 0 {
		t.Errorf("replacement planned for %v", replace)
	}
}

func TestExternalDNSUpdateWritesTheLiveSpec(t *testing.T) {
	t.Parallel()

	unchanged := func(*externalDNSResourceModel) {}
	otherChange := func(config *externalDNSResourceModel) { config.WaitTimeout = types.StringValue("20m") }
	for name, tt := range map[string]struct {
		prior, config func(*externalDNSResourceModel)
		want          func(spec map[string]any)
	}{
		"the configuration leaves everything out":     {unchanged, otherChange, func(map[string]any) {}},
		"state lacks the spec, the configuration too": {withoutExternalDNSSpec, otherChange, func(map[string]any) {}},
		"the configuration drops cpu from resources": {
			unchanged,
			func(config *externalDNSResourceModel) {
				config.Resources = storedBlockWithout(externalDNSSchema(), storedExternalDNS().Resources, "resources", "cpu")
			},
			func(spec map[string]any) { delete(spec["resources"].(map[string]any), "cpu") },
		},
		"the configuration empties resources": {
			unchanged,
			func(config *externalDNSResourceModel) {
				config.Resources = storedBlockWithout(externalDNSSchema(), storedExternalDNS().Resources, "resources", "cpu", "memory")
			},
			func(spec map[string]any) { spec["resources"] = map[string]any{} },
		},
		"the configuration switches the provider and leaves the old block out": {
			unchanged,
			func(config *externalDNSResourceModel) { config.DNSProvider = types.StringValue("linode") },
			func(spec map[string]any) { spec["provider"] = "linode" },
		},
		"the configuration drops the API key from a block": {
			unchanged,
			func(config *externalDNSResourceModel) {
				config.Cloudflare = storedBlockWithout(externalDNSSchema(), storedExternalDNS().Cloudflare, "cloudflare", "api_key", "api_email")
			},
			func(spec map[string]any) {
				delete(spec["cloudflare"].(map[string]any), "apiKey")
				delete(spec["cloudflare"].(map[string]any), "apiEmail")
			},
		},
		"the configuration empties a stored token": {
			unchanged,
			func(config *externalDNSResourceModel) {
				config.Linode = externalDNSStrings("linode", map[string]string{"token": ""})
			},
			func(spec map[string]any) { spec["linode"] = map[string]any{"token": ""} },
		},
		"the configuration changes the values that have a default": {
			unchanged,
			func(config *externalDNSResourceModel) {
				config.GatewayAPI, config.Policy, config.AnnotationPrefix = types.BoolValue(false), types.StringValue("upsert-only"), types.StringValue("")
				config.DomainFilters = types.ListValueMust(types.StringType, []attr.Value{})
			},
			func(spec map[string]any) {
				spec["gatewayAPI"], spec["policy"], spec["annotationPrefix"], spec["domainFilters"] = false, "upsert-only", "", []any{}
			},
		},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			ctx := context.Background()
			res := client.ExternalDNSResource()
			api := applicationClient(res, "dns", fullExternalDNSSpec())
			h := newKindServer(t, "cozystack_external_dns", externalDNSSchema(), api,
				newAppResource[externalDNSResourceModel, *externalDNSResourceModel](res, "external_dns", externalDNSSchema))

			prior := storedExternalDNS()
			private := recordedConfiguration(t, externalDNSSchema(), prior)
			config := withoutExternalDNSSpecValues(prior)

			tt.prior(prior)
			tt.config(config)

			priorRaw, configRaw := modelRaw(ctx, t, h.schema, prior), modelRaw(ctx, t, h.schema, config)

			applied, state := h.apply(h.writing(priorRaw), configRaw, h.plan("plan", priorRaw, configRaw, private))
			h.failOn("apply", applied.Diagnostics)

			again, err := h.plan("plan again", state, configRaw, applied.Private).PlannedState.Unmarshal(h.objectType)
			if err != nil {
				t.Fatal(err)
			}

			if !again.Equal(state) {
				t.Errorf("the plan after the update changes %v to %v", state, again)
			}

			got, err := api.Get(ctx, res, "tenant-root", "dns")
			if err != nil {
				t.Fatal(err)
			}

			want := fullExternalDNSSpec()
			tt.want(want)

			if !reflect.DeepEqual(got.Spec, want) {
				t.Errorf("spec after update = %v, want %v", got.Spec, want)
			}
		})
	}
}

func externalDNSValidation(t *testing.T, change func(*externalDNSResourceModel)) []*tfprotov6.Diagnostic {
	t.Helper()

	ctx := context.Background()
	h := newKindServer(t, "cozystack_external_dns", externalDNSSchema(), nil,
		newAppResource[externalDNSResourceModel, *externalDNSResourceModel](client.ExternalDNSResource(), "external_dns", externalDNSSchema))

	config := withoutExternalDNSSpecValues(storedExternalDNS())
	change(config)

	resp, err := h.server.ValidateResourceConfig(ctx, &tfprotov6.ValidateResourceConfigRequest{
		TypeName: h.typeName, Config: h.dynamic(modelRaw(ctx, t, h.schema, config)),
	})
	if err != nil {
		t.Fatal(err)
	}

	return resp.Diagnostics
}

func TestExternalDNSValidatesWhatTheChartRefuses(t *testing.T) {
	t.Parallel()

	str := types.StringValue
	domains := func(values ...attr.Value) func(*externalDNSResourceModel) {
		return func(config *externalDNSResourceModel) {
			config.DomainFilters = types.ListValueMust(types.StringType, values)
		}
	}
	prefix := func(value types.String) func(*externalDNSResourceModel) {
		return func(config *externalDNSResourceModel) { config.AnnotationPrefix = value }
	}
	dnsProvider := func(value types.String) func(*externalDNSResourceModel) {
		return func(config *externalDNSResourceModel) { config.DNSProvider = value }
	}

	for name, tt := range map[string]struct {
		change  func(*externalDNSResourceModel)
		refused bool
	}{
		"domains with a leading and a trailing dot": {domains(str("example.com"), str(".example.com"), str("example.com."), str("_a.example.com")), false},
		"a domain known after apply":                {domains(types.StringUnknown()), false},
		"a wildcard domain":                         {domains(str("*.example.com")), true},
		"a domain with a line break":                {domains(str("example.com\n- --policy=sync")), true},
		"an empty domain":                           {domains(str("")), true},
		"a null domain":                             {domains(types.StringNull()), true},
		"an empty prefix":                           {prefix(str("")), false},
		"a prefix with a slash":                     {prefix(str("dns.example.com/")), false},
		"a prefix without a slash":                  {prefix(str("dns.example.com")), true},
		"an upper-case prefix":                      {prefix(str("DNS.example.com/")), true},
		"a prefix with a path":                      {prefix(str("dns.example.com/a/")), true},
		"no DNS provider":                           {dnsProvider(types.StringNull()), true},
		"an unknown DNS provider name":              {dnsProvider(str("route53")), true},
		"a null argument": {
			func(config *externalDNSResourceModel) {
				config.ExtraArgs = types.ListValueMust(types.StringType, []attr.Value{types.StringNull()})
			}, true,
		},
	} {
		if diagnostics := externalDNSValidation(t, tt.change); (len(diagnostics) > 0) != tt.refused {
			t.Errorf("%s: diagnostics %v, want a refusal: %v", name, diagnostics, tt.refused)
		}
	}
}

// Terraform prints a diagnostic of a sensitive attribute as it is.
func TestExternalDNSKeepsCredentialsOutOfErrors(t *testing.T) {
	t.Parallel()

	spec := fullExternalDNSSpec()
	sensitive := 0

	for name, key := range externalDnsSpecKeys {
		block, field, nested := strings.Cut(name, ".")
		if !nested {
			continue
		}

		attribute, _ := childAttribute(externalDNSSchema().Attributes[block], field).(rschema.Attribute)
		stored, _ := spec[externalDnsSpecKeys[block]].(map[string]any)

		value, _ := stored[key].(string)
		if strings.HasPrefix(value, "secret-") != attribute.IsSensitive() {
			t.Errorf("%s: sensitive = %v", name, attribute.IsSensitive())
		}

		if !attribute.IsSensitive() {
			continue
		}

		sensitive++

		var model externalDNSModel

		diags := model.flatten(&client.Application{Spec: map[string]any{externalDnsSpecKeys[block]: map[string]any{key: []any{value}}}})
		if !diags.HasError() {
			t.Errorf("%s: no error for a list", name)
		}

		for _, diagnostic := range diags {
			if strings.Contains(diagnostic.Summary()+diagnostic.Detail(), value) {
				t.Errorf("%s: the error holds the value: %s: %s", name, diagnostic.Summary(), diagnostic.Detail())
			}
		}
	}

	if sensitive == 0 {
		t.Error("no sensitive attribute checked")
	}

	for _, diagnostic := range externalDNSValidation(t, func(config *externalDNSResourceModel) {
		config.externalDnsSpec = fullExternalDNSModel().externalDnsSpec
		config.Policy, config.AnnotationPrefix = types.StringValue("none"), types.StringValue("none")
	}) {
		if strings.Contains(diagnostic.Summary+diagnostic.Detail, "secret-") {
			t.Errorf("the validation error holds a credential: %s: %s", diagnostic.Summary, diagnostic.Detail)
		}
	}
}
