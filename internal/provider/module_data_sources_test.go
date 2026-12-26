package provider

import (
	"context"
	"maps"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/cozystack/terraform-provider-cozystack/internal/client"
	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/datasource"
	dsschema "github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-go/tftypes"
)

type moduleKind struct {
	res  client.Resource
	keys map[string]string
	spec map[string]any
}

func moduleLimits(lower, upper string) map[string]any {
	return map[string]any{
		lower: map[string]any{"cpu": "100m", "memory": "256Mi"},
		upper: map[string]any{"cpu": "1", "memory": "1Gi"},
	}
}

func fullMonitoringSpec() map[string]any {
	storage := func(more map[string]any) []any {
		out := map[string]any{"name": "generic", "retentionPeriod": "14d", "storage": "10Gi", "storageClassName": "local"}
		maps.Copy(out, more)

		return []any{out}
	}
	allowed := moduleLimits("minAllowed", "maxAllowed")
	resources := moduleLimits("requests", "limits")

	return map[string]any{
		"alerta": map[string]any{
			"alerts": map[string]any{
				"email": map[string]any{
					"alertnames": []any{"KubeAPIDown"}, "authUsername": "alerts", "from": "alerts@example.com", "repeatInterval": "12h",
					"severities": []any{"critical"}, "smarthost": "smtp.example.com:465", "template": "text", "to": "oncall@example.com",
				},
				"slack": map[string]any{
					"dashboardUrl": "https://alerta.example.com", "disabledSeverity": []any{"warning"},
					"summaryFmt": "{{ alert.event }}", "url": "https://hooks.example.com/secret-slack",
				},
				"telegram": map[string]any{"chatID": "1", "disabledSeverity": []any{"warning"}, "token": "1:secret-telegram"},
			},
			"resources": resources, "storage": "10Gi", "storageClassName": "local",
		},
		"grafana":         map[string]any{"db": map[string]any{"size": "10Gi"}, "resources": resources},
		"host":            "grafana.example.com",
		"logsStorages":    storage(nil),
		"metricsStorages": storage(map[string]any{"deduplicationInterval": "15s", "vminsert": allowed, "vmselect": allowed, "vmstorage": allowed}),
		"oidc": map[string]any{
			"customConfig": map[string]any{
				"config": map[string]any{"client_secret": "secret-oidc"}, "secretRef": map[string]any{"name": "grafana-oidc"},
			},
			"mode": "CustomConfig", "users": []any{map[string]any{"email": "admin@example.com", "role": "Admin"}},
		},
		"schedulingClass":    "gpu-west",
		"tracingCentralHost": true,
		"tracingCollector": map[string]any{
			"enabled": true, "redactAttributes": []any{"db.statement"}, "replicas": int64(1), "resources": resources, "samplingPercentage": int64(10),
		},
		"tracingStorages": storage(map[string]any{"mode": "cluster", "retentionDiskUsageBytes": "8GB"}),
		"vmagent": map[string]any{
			"externalLabels":     map[string]any{"cluster": "cozystack"},
			"inlineScrapeConfig": "- job_name: secret-scrape\n",
			"remoteWrite":        map[string]any{"urls": []any{"https://user:secret-write@metrics.example.com/write"}},
		},
	}
}

func fullSeaweedFSSpec() map[string]any {
	component := func(more map[string]any) map[string]any {
		out := map[string]any{"replicas": int64(2), "resources": map[string]any{"cpu": "1", "memory": "1Gi"}, "resourcesPreset": "t1.small"}
		maps.Copy(out, more)

		return out
	}
	pools := map[string]any{"fast": component(map[string]any{"diskType": "ssd", "size": "10Gi", "storageClass": "local"})}

	return map[string]any{
		"cosi":              map[string]any{"orphanIdentities": "auto"},
		"db":                component(map[string]any{"size": "10Gi", "storageClass": "local"}),
		"filer":             component(map[string]any{"grpcHost": "filer.example.com", "grpcPort": int64(443), "whitelist": []any{"192.0.2.0/24"}}),
		"host":              "s3.example.com",
		"lifecycle":         map[string]any{"enabled": true, "storageClass": "local"},
		"master":            component(map[string]any{"topologySpreadPolicy": "hard", "volumeSizeLimitMB": int64(400)}),
		"replicationFactor": int64(2),
		"s3":                component(nil),
		"schedulingClass":   "gpu-west",
		"topology":          "MultiZone",
		"volume": component(map[string]any{
			"diskType": "hdd", "pools": pools, "size": "10Gi", "storageClass": "local",
			"zones": map[string]any{"a": map[string]any{
				"dataCenter": "dc1", "nodeSelector": "zone: a", "pools": pools, "replicas": int64(2), "size": "10Gi", "storageClass": "local",
			}},
		}),
	}
}

// moduleKinds holds a spec with a value for every key of the Kind.
func moduleKinds() map[string]moduleKind {
	return map[string]moduleKind{
		"etcd": {client.EtcdResource(), etcdSpecKeys, map[string]any{
			"affinity": map[string]any{"nodeAffinity": map[string]any{}}, "replicas": int64(3), "schedulingClass": "gpu-west",
			"resources": map[string]any{"cpu": "1", "memory": "512Mi"}, "size": "4Gi", "storageClass": "local", "version": "3.6.11",
		}},
		"ingress": {client.IngressResource(), ingressSpecKeys, map[string]any{
			"cloudflareProxy": true, "proxyProtocol": false, "replicas": int64(2), "resources": map[string]any{"cpu": "1", "memory": "512Mi"},
			"resourcesPreset": "t1.micro", "schedulingClass": "gpu-west", "whitelist": []any{"192.0.2.0/24"},
		}},
		"computeplane": {client.ComputePlaneResource(), computeplaneSpecKeys, map[string]any{
			"nodeGroups": map[string]any{"md0": map[string]any{
				"diskSize": "20Gi", "gpus": []any{map[string]any{"name": "nvidia.com/AD102GL_L40S"}}, "instanceType": "u1.medium",
				"kubelet": map[string]any{
					"evictionHardMemory": "7%", "evictionSoftMemory": "10%", "kubeReservedCpu": "100m",
					"kubeReservedMemory": "256Mi", "systemReservedCpu": "100m", "systemReservedMemory": "256Mi",
				},
				"logSerialConsole": true, "maxNodeProvisionTime": "40m", "maxUnhealthy": "40%", "nodeStartupTimeout": "25m",
				"podCpuLimit": "4", "podCpuRequest": "500m", "readyFalseTimeout": "15m", "readyUnknownTimeout": "6m",
				"maxReplicas": int64(10), "maxUnavailable": int64(1), "minReplicas": int64(0),
				"resources": map[string]any{"cpu": "4", "memory": "8Gi"}, "roles": []any{"ingress-nginx"}, "storageClass": "local",
			}},
		}},
		"bootbox": {client.BootBoxResource(), bootboxSpecKeys, map[string]any{
			"host": "example.com",
			"machines": []any{map[string]any{
				"arch": "amd64", "hostname": "node1", "ip": map[string]any{"address": "192.0.2.10", "gateway": "192.0.2.1", "netmask": "255.255.255.0"},
				"leaseTime": int64(3600), "mac": []any{"00:00:5E:00:53:01"}, "nameServers": []any{"192.0.2.2"}, "timeServers": []any{"192.0.2.3"}, "uefi": true,
			}},
			"schedulingClass": "gpu-west", "whitelist": []any{"192.0.2.0/24"}, "whitelistHTTP": true,
		}},
		"monitoring": {client.MonitoringResource(), monitoringSpecKeys, fullMonitoringSpec()},
		"seaweedfs":  {client.SeaweedFSResource(), seaweedfsSpecKeys, fullSeaweedFSSpec()},
		"info":       {client.InfoResource(), infoSpecKeys, map[string]any{}},
	}
}

// dropSpecPaths deletes from missing the spec path of every value; the entry
// names of a map are not part of a path.
func dropSpecPaths(value any, parent string, missing map[string]bool) {
	switch typed := value.(type) {
	case map[string]any:
		for key, child := range typed {
			path := childPath(parent, key)
			if _, known := missing[path]; !known {
				path = parent
			}

			dropSpecPaths(child, path, missing)
			delete(missing, path)
		}
	case []any:
		for _, child := range typed {
			dropSpecPaths(child, parent, missing)
		}
	}
}

// readModule reads an object through the data source the provider registers.
func readModule(t *testing.T, name string, kind moduleKind, spec map[string]any) map[string]attr.Value {
	t.Helper()

	ctx := context.Background()

	for _, factory := range New("test")().DataSources(ctx) {
		source := factory()

		var meta datasource.MetadataResponse

		source.Metadata(ctx, datasource.MetadataRequest{ProviderTypeName: "cozystack"}, &meta)

		if meta.TypeName != "cozystack_"+name {
			continue
		}

		var (
			schema     datasource.SchemaResponse
			configured datasource.ConfigureResponse
		)

		source.Schema(ctx, datasource.SchemaRequest{}, &schema)

		configurable, _ := source.(datasource.DataSourceWithConfigure)
		configurable.Configure(ctx, datasource.ConfigureRequest{ProviderData: applicationClient(kind.res, name, spec)}, &configured)

		typ := schema.Schema.Type().TerraformType(ctx)
		config := tfsdk.State{Schema: schema.Schema, Raw: allNull(typ)}
		diags := config.SetAttribute(ctx, path.Root("name"), name)
		diags.Append(config.SetAttribute(ctx, path.Root("namespace"), "tenant-root")...)

		resp := datasource.ReadResponse{State: tfsdk.State{Schema: schema.Schema, Raw: tftypes.NewValue(typ, nil)}}
		source.Read(ctx, datasource.ReadRequest{Config: tfsdk.Config{Schema: schema.Schema, Raw: config.Raw}}, &resp)
		diags.Append(resp.Diagnostics...)

		values := map[string]attr.Value{}

		for attribute := range schema.Schema.Attributes {
			var value attr.Value

			diags.Append(resp.State.GetAttribute(ctx, path.Root(attribute), &value)...)
			values[attribute] = value
		}

		if diags.HasError() {
			t.Fatalf("%s: %v", name, diags)
		}

		return values
	}

	t.Fatalf("no data source %s", name)

	return nil
}

func TestModuleDataSourcesReadTheWholeSpec(t *testing.T) {
	t.Parallel()

	for _, name := range dataSourceOnlyTypeNames {
		if _, ok := moduleKinds()[name]; !ok {
			t.Errorf("no test spec for %s", name)
		}
	}

	for name, kind := range moduleKinds() {
		values := readModule(t, name, kind, kind.spec)
		if got := values["id"]; !got.Equal(types.StringValue("tenant-root/" + name)) {
			t.Errorf("%s: id = %v", name, got)
		}

		got := map[string]any{}

		var diags diag.Diagnostics

		for attribute, value := range values {
			if key, inSpec := kind.keys[attribute]; inSpec {
				got[key], _ = expandSpecValue(context.Background(), value, attribute, kind.keys, &diags)
			}
		}

		if diags.HasError() {
			t.Fatalf("%s: %v", name, diags)
		}

		if !reflect.DeepEqual(got, kind.spec) {
			t.Errorf("%s: read %v, want %v", name, got, kind.spec)
		}

		missing := map[string]bool{}
		for dotted := range kind.keys {
			missing[specPathOf(dotted, kind.keys)] = true
		}

		if dropSpecPaths(kind.spec, "", missing); len(missing) > 0 {
			t.Errorf("%s: the test spec has no value for %v", name, missing)
		}
	}
}

func specPathOf(dotted string, keys map[string]string) string {
	parts := strings.Split(dotted, ".")
	out := make([]string, 0, len(parts))

	for i := range parts {
		out = append(out, keys[strings.Join(parts[:i+1], ".")])
	}

	return strings.Join(out, ".")
}

func TestModuleDataSourcesReadAnEmptySchedulingClassAsNull(t *testing.T) {
	t.Parallel()

	for name, kind := range moduleKinds() {
		if kind.keys[attrSchedulingClass] == "" {
			continue
		}

		values := readModule(t, name, kind, map[string]any{"schedulingClass": ""})
		if got := values[attrSchedulingClass]; !got.IsNull() {
			t.Errorf("%s: scheduling_class = %v, want null", name, got)
		}
	}
}

// Terraform prints a diagnostic of a sensitive attribute as it is.
func TestMonitoringKeepsCredentialsOutOfErrors(t *testing.T) {
	t.Parallel()

	secret := map[string]any{"value": "secret-value"}

	for name, spec := range map[string]map[string]any{
		"alerta.alerts.slack.url":      {"alerta": map[string]any{"alerts": map[string]any{"slack": map[string]any{"url": secret}}}},
		"alerta.alerts.telegram.token": {"alerta": map[string]any{"alerts": map[string]any{"telegram": map[string]any{"token": secret}}}},
		"oidc.custom_config":           {"oidc": map[string]any{"customConfig": []any{secret}}},
		"vmagent":                      {"vmagent": []any{secret}},
	} {
		var model monitoringModel

		diags := model.flatten(&client.Application{Spec: spec})
		if !diags.HasError() {
			t.Errorf("%s: no error for a value of another type", name)
		}

		for _, diagnostic := range diags {
			if strings.Contains(diagnostic.Summary()+diagnostic.Detail(), "secret-value") {
				t.Errorf("%s: the error holds the value: %s", name, diagnostic.Detail())
			}
		}
	}
}

func TestMonitoringMarksCredentialsSensitive(t *testing.T) {
	t.Parallel()

	var sensitive []string

	for dotted := range monitoringSpecKeys {
		parts := strings.Split(dotted, ".")

		attribute := genMonitoringDataSourceSchema(nil).Attributes[parts[0]]
		for _, part := range parts[1:] {
			nested, ok := attribute.(dsschema.NestedAttribute)
			if !ok {
				t.Fatalf("%s: the parent of %s has no attributes", dotted, part)
			}

			attribute = nested.GetNestedObject().GetAttributes()[part]
		}

		if attribute.IsSensitive() {
			sensitive = append(sensitive, dotted)
		}
	}

	slices.Sort(sensitive)

	want := []string{"alerta.alerts.slack.url", "alerta.alerts.telegram.token", "oidc.custom_config.config", "vmagent.inline_scrape_config", "vmagent.remote_write"}
	if !slices.Equal(sensitive, want) {
		t.Errorf("sensitive attributes = %v, want %v", sensitive, want)
	}
}
