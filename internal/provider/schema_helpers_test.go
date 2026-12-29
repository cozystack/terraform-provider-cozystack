package provider

import (
	"context"
	"slices"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/listdefault"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/mapdefault"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/objectdefault"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/setdefault"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-go/tftypes"
)

// storageClassReplaceExempt lists the storage class attributes this guard does
// not cover, by resource type and dotted attribute path. An entry belongs here
// only for a class upstream deliberately keeps mutable.
var storageClassReplaceExempt = map[string]bool{}

// TestStorageClassRequiresReplace checks that every storage_class attribute,
// nested ones included, plans a replacement when a configured value changes. A
// storage class is fixed when the volume is created: the aggregated apiserver
// accepts a change without acting on it, and nothing migrates the existing
// volume, so an in-place update would silently record a class the data does not
// live on.
func TestStorageClassRequiresReplace(t *testing.T) {
	t.Parallel()

	for typeName, found := range storageClasses(t) {
		for path, attribute := range found {
			text, ok := attribute.(schema.StringAttribute)
			if !ok {
				t.Errorf("%s: %s is not a string attribute", typeName, path)

				continue
			}

			replaces := requiresReplace(t, text.PlanModifiers, types.StringValue("new-class"))

			// An exemption that no longer describes the schema is worse than
			// no exemption, because it keeps skipping an attribute that has
			// since joined the contract.
			if storageClassReplaceExempt[typeName+"."+path] {
				if replaces {
					t.Errorf("%s: %s requires replacement now; drop it from the exempt list", typeName, path)
				}

				continue
			}

			if !replaces {
				t.Errorf("%s: %s does not require replacement when it changes", typeName, path)
			}
		}
	}
}

// TestStorageClassKeepsUnconfiguredInstance is the other half of the contract.
// Attribute defaults are applied to the planned value whenever the
// configuration is null, and that happens before plan modifiers run, so an
// instance imported without the attribute — or one whose attribute was just
// deleted from the configuration — plans its default against the stored class.
// Replacing on that would destroy a database in response to an edit that
// removed nothing from the object.
func TestStorageClassKeepsUnconfiguredInstance(t *testing.T) {
	t.Parallel()

	for typeName, found := range storageClasses(t) {
		for path, attribute := range found {
			text, ok := attribute.(schema.StringAttribute)
			if !ok {
				continue
			}

			if requiresReplace(t, text.PlanModifiers, types.StringNull()) {
				t.Errorf("%s: %s requires replacement when it is absent from the configuration", typeName, path)
			}
		}
	}
}

// resourceSchemas returns every resource's schema, keyed by resource type name.
func resourceSchemas(t *testing.T) map[string]schema.Schema {
	t.Helper()

	ctx := context.Background()
	out := map[string]schema.Schema{}

	for _, factory := range New("test")().Resources(ctx) {
		res := factory()

		var metadata resource.MetadataResponse

		res.Metadata(ctx, resource.MetadataRequest{ProviderTypeName: "cozystack"}, &metadata)

		var schemaResp resource.SchemaResponse

		res.Schema(ctx, resource.SchemaRequest{}, &schemaResp)

		if schemaResp.Diagnostics.HasError() {
			t.Fatalf("%s schema diagnostics: %v", metadata.TypeName, schemaResp.Diagnostics)
		}

		out[metadata.TypeName] = schemaResp.Schema
	}

	return out
}

// storageClasses leaves out the resources of tenant modules: a replacement of
// one leaves its object as it is.
func storageClasses(t *testing.T) map[string]map[string]schema.Attribute {
	t.Helper()

	found := namedAttributes(t, attrStorageClass)

	for typeName, resourceSchema := range resourceSchemas(t) {
		if resourceSchema.Attributes[attrName].IsComputed() {
			delete(found, typeName)
		}
	}

	return found
}

// namedAttributes collects every resource's attributes called name, keyed by
// resource type name and then by dotted attribute path.
func namedAttributes(t *testing.T, name string) map[string]map[string]schema.Attribute {
	t.Helper()

	out := map[string]map[string]schema.Attribute{}

	for typeName, resourceSchema := range resourceSchemas(t) {
		found := map[string]schema.Attribute{}
		collectNamedAttributes(resourceSchema.Attributes, name, "", found)

		if len(found) > 0 {
			out[typeName] = found
		}
	}

	return out
}

// optionalComputedNested lists every optional computed nested attribute of the
// resource schemas as type.dotted.path, sorted.
var optionalComputedNested = []string{
	"cozystack_bootbox.machines",
	"cozystack_bootbox.machines.ip",
	"cozystack_bucket.users",
	"cozystack_clickhouse.backup",
	"cozystack_clickhouse.backup.endpoint_ca",
	"cozystack_clickhouse.backup.s3_credentials_secret",
	"cozystack_clickhouse.clickhouse_keeper",
	"cozystack_clickhouse.resources",
	"cozystack_clickhouse.tls",
	"cozystack_clickhouse.users",
	"cozystack_computeplane.node_groups",
	"cozystack_computeplane.node_groups.gpus",
	"cozystack_computeplane.node_groups.kubelet",
	"cozystack_computeplane.node_groups.resources",
	"cozystack_etcd.resources",
	"cozystack_external_dns.aws",
	"cozystack_external_dns.azure",
	"cozystack_external_dns.cloudflare",
	"cozystack_external_dns.digitalocean",
	"cozystack_external_dns.exoscale",
	"cozystack_external_dns.godaddy",
	"cozystack_external_dns.google",
	"cozystack_external_dns.linode",
	"cozystack_external_dns.ovh",
	"cozystack_external_dns.resources",
	"cozystack_foundationdb.backup",
	"cozystack_foundationdb.backup.s3",
	"cozystack_foundationdb.backup.s3.credentials",
	"cozystack_foundationdb.cluster",
	"cozystack_foundationdb.cluster.fault_domain",
	"cozystack_foundationdb.cluster.process_counts",
	"cozystack_foundationdb.monitoring",
	"cozystack_foundationdb.resources",
	"cozystack_foundationdb.security_context",
	"cozystack_foundationdb.storage",
	"cozystack_harbor.core",
	"cozystack_harbor.core.resources",
	"cozystack_harbor.database",
	"cozystack_harbor.jobservice",
	"cozystack_harbor.jobservice.resources",
	"cozystack_harbor.nginx",
	"cozystack_harbor.portal",
	"cozystack_harbor.redis",
	"cozystack_harbor.registry",
	"cozystack_harbor.registry.resources",
	"cozystack_harbor.trivy",
	"cozystack_harbor.trivy.resources",
	"cozystack_ingress.resources",
	"cozystack_kafka.kafka",
	"cozystack_kafka.kafka.resources",
	"cozystack_kafka.tls",
	"cozystack_kafka.topics",
	"cozystack_kafka.users",
	"cozystack_kubernetes.addons",
	"cozystack_kubernetes.addons.cert_manager",
	"cozystack_kubernetes.addons.cilium",
	"cozystack_kubernetes.addons.coredns",
	"cozystack_kubernetes.addons.gateway_api",
	"cozystack_kubernetes.addons.gpu_operator",
	"cozystack_kubernetes.addons.hami",
	"cozystack_kubernetes.addons.ingress_nginx",
	"cozystack_kubernetes.addons.monitoring_agents",
	"cozystack_kubernetes.addons.ouroboros",
	"cozystack_kubernetes.addons.velero",
	"cozystack_kubernetes.addons.vertical_pod_autoscaler",
	"cozystack_kubernetes.control_plane",
	"cozystack_kubernetes.control_plane.api_server",
	"cozystack_kubernetes.control_plane.api_server.resources",
	"cozystack_kubernetes.control_plane.controller_manager",
	"cozystack_kubernetes.control_plane.controller_manager.resources",
	"cozystack_kubernetes.control_plane.konnectivity",
	"cozystack_kubernetes.control_plane.konnectivity.server",
	"cozystack_kubernetes.control_plane.konnectivity.server.resources",
	"cozystack_kubernetes.control_plane.kubelet",
	"cozystack_kubernetes.control_plane.scheduler",
	"cozystack_kubernetes.control_plane.scheduler.resources",
	"cozystack_kubernetes.etcd",
	"cozystack_kubernetes.network",
	"cozystack_kubernetes.oidc",
	"cozystack_kubernetes.oidc.custom_config",
	"cozystack_kubernetes.oidc.custom_config.secret_ref",
	"cozystack_kubernetes.oidc.users",
	"cozystack_kubernetes.proxmox",
	"cozystack_kubernetes.proxmox.ccm",
	"cozystack_kubernetes.proxmox.csi",
	"cozystack_kubernetes.proxmox.csi.storage_classes",
	"cozystack_kubernetes.proxmox.ipv4_config",
	"cozystack_kubernetes_nodes.gpus",
	"cozystack_kubernetes_nodes.kubelet",
	"cozystack_kubernetes_nodes.network",
	"cozystack_kubernetes_nodes.os_image",
	"cozystack_kubernetes_nodes.os_image.builtin",
	"cozystack_kubernetes_nodes.os_image.factory",
	"cozystack_kubernetes_nodes.proxmox",
	"cozystack_kubernetes_nodes.proxmox.network",
	"cozystack_kubernetes_nodes.resources",
	"cozystack_mariadb.backup",
	"cozystack_mariadb.databases",
	"cozystack_mariadb.databases.roles",
	"cozystack_mariadb.resources",
	"cozystack_mariadb.tls",
	"cozystack_mariadb.users",
	"cozystack_mongodb.backup",
	"cozystack_mongodb.bootstrap",
	"cozystack_mongodb.databases",
	"cozystack_mongodb.databases.roles",
	"cozystack_mongodb.resources",
	"cozystack_mongodb.sharding_config",
	"cozystack_mongodb.sharding_config.shards",
	"cozystack_mongodb.users",
	"cozystack_monitoring.alerta",
	"cozystack_monitoring.alerta.alerts",
	"cozystack_monitoring.alerta.alerts.email",
	"cozystack_monitoring.alerta.alerts.slack",
	"cozystack_monitoring.alerta.alerts.telegram",
	"cozystack_monitoring.alerta.resources",
	"cozystack_monitoring.alerta.resources.limits",
	"cozystack_monitoring.alerta.resources.requests",
	"cozystack_monitoring.grafana",
	"cozystack_monitoring.grafana.db",
	"cozystack_monitoring.grafana.resources",
	"cozystack_monitoring.grafana.resources.limits",
	"cozystack_monitoring.grafana.resources.requests",
	"cozystack_monitoring.logs_storages",
	"cozystack_monitoring.metrics_storages",
	"cozystack_monitoring.metrics_storages.vminsert",
	"cozystack_monitoring.metrics_storages.vminsert.max_allowed",
	"cozystack_monitoring.metrics_storages.vminsert.min_allowed",
	"cozystack_monitoring.metrics_storages.vmselect",
	"cozystack_monitoring.metrics_storages.vmselect.max_allowed",
	"cozystack_monitoring.metrics_storages.vmselect.min_allowed",
	"cozystack_monitoring.metrics_storages.vmstorage",
	"cozystack_monitoring.metrics_storages.vmstorage.max_allowed",
	"cozystack_monitoring.metrics_storages.vmstorage.min_allowed",
	"cozystack_monitoring.oidc",
	"cozystack_monitoring.oidc.custom_config",
	"cozystack_monitoring.oidc.custom_config.secret_ref",
	"cozystack_monitoring.oidc.users",
	"cozystack_monitoring.tracing_collector",
	"cozystack_monitoring.tracing_collector.resources",
	"cozystack_monitoring.tracing_collector.resources.limits",
	"cozystack_monitoring.tracing_collector.resources.requests",
	"cozystack_monitoring.tracing_storages",
	"cozystack_monitoring.vmagent",
	"cozystack_nats.config",
	"cozystack_nats.jetstream",
	"cozystack_nats.resources",
	"cozystack_nats.tls",
	"cozystack_nats.users",
	"cozystack_openbao.resources",
	"cozystack_openbao.seal",
	"cozystack_opensearch.dashboards",
	"cozystack_opensearch.dashboards.resources",
	"cozystack_opensearch.node_roles",
	"cozystack_opensearch.resources",
	"cozystack_opensearch.tls",
	"cozystack_opensearch.users",
	"cozystack_postgres.audit",
	"cozystack_postgres.autoscaling",
	"cozystack_postgres.backup",
	"cozystack_postgres.backup.endpoint_ca",
	"cozystack_postgres.backup.s3_credentials_secret",
	"cozystack_postgres.bootstrap",
	"cozystack_postgres.databases",
	"cozystack_postgres.databases.roles",
	"cozystack_postgres.postgresql",
	"cozystack_postgres.quorum",
	"cozystack_postgres.resources",
	"cozystack_postgres.tls",
	"cozystack_postgres.users",
	"cozystack_qdrant.resources",
	"cozystack_qdrant.tls",
	"cozystack_rabbitmq.resources",
	"cozystack_rabbitmq.tls",
	"cozystack_rabbitmq.users",
	"cozystack_rabbitmq.vhosts",
	"cozystack_rabbitmq.vhosts.roles",
	"cozystack_redis.affinity",
	"cozystack_redis.resources",
	"cozystack_redis.sentinel",
	"cozystack_redis.sentinel.resources",
	"cozystack_redis.tls",
	"cozystack_seaweedfs.bucket_lifecycle",
	"cozystack_seaweedfs.cosi",
	"cozystack_seaweedfs.db",
	"cozystack_seaweedfs.db.resources",
	"cozystack_seaweedfs.filer",
	"cozystack_seaweedfs.filer.resources",
	"cozystack_seaweedfs.master",
	"cozystack_seaweedfs.master.resources",
	"cozystack_seaweedfs.s3",
	"cozystack_seaweedfs.s3.resources",
	"cozystack_seaweedfs.volume",
	"cozystack_seaweedfs.volume.pools",
	"cozystack_seaweedfs.volume.pools.resources",
	"cozystack_seaweedfs.volume.resources",
	"cozystack_seaweedfs.volume.zones",
	"cozystack_seaweedfs.volume.zones.pools",
	"cozystack_seaweedfs.volume.zones.pools.resources",
	"cozystack_tcpbalancer.http_and_https",
	"cozystack_tcpbalancer.http_and_https.target_ports",
	"cozystack_tcpbalancer.resources",
	"cozystack_valkey.resources",
	"cozystack_vmdisk.source",
	"cozystack_vmdisk.source.disk",
	"cozystack_vmdisk.source.http",
	"cozystack_vmdisk.source.image",
	"cozystack_vmdisk.source.upload",
	"cozystack_vminstance.disks",
	"cozystack_vminstance.firmware",
	"cozystack_vminstance.gpus",
	"cozystack_vminstance.networks",
	"cozystack_vminstance.resources",
	"cozystack_vpc.peers",
	"cozystack_vpc.routes",
	"cozystack_vpc.subnets",
	"cozystack_vpc_cozyplane.gateway",
	"cozystack_vpc_cozyplane.peers",
	"cozystack_vpn.resources",
	"cozystack_vpn.users",
}

// For an optional computed nested attribute that the configuration leaves null,
// Terraform core proposes the configuration's null instead of the prior value
// whenever the prior holds a value for a non-computed attribute inside it
// (optionalValueNotComputable in OpenTofu's internal/plans/objchange/objchange.go).
// The framework then plans an update; where the stored value comes back after
// the apply, read back from the server or written back from state, every plan
// does. An attribute with a default is exempt: the framework plans the default
// over the proposal whenever the configuration is null.
func TestOptionalComputedNestedAttributesHoldOnlyComputed(t *testing.T) {
	t.Parallel()

	var walked []string

	for typeName, resourceSchema := range resourceSchemas(t) {
		found, violations := optionalComputedNestedViolations(resourceSchema.Attributes, typeName+".")
		walked = append(walked, found...)

		for _, violation := range violations {
			t.Errorf("optional computed without a default, holding a non-computed attribute: %s", violation)
		}
	}

	slices.Sort(walked)

	if !slices.Equal(walked, optionalComputedNested) {
		t.Errorf("optional computed nested attributes = %v, want %v", walked, optionalComputedNested)
	}
}

func TestOptionalComputedNestedViolations(t *testing.T) {
	t.Parallel()

	plain := schema.StringAttribute{Optional: true}
	computed := schema.StringAttribute{Optional: true, Computed: true}
	object := func(attributes map[string]schema.Attribute) schema.NestedAttributeObject {
		return schema.NestedAttributeObject{Attributes: attributes}
	}

	attributes := map[string]schema.Attribute{
		"single": schema.SingleNestedAttribute{Optional: true, Computed: true, Attributes: map[string]schema.Attribute{
			"inner": schema.SingleNestedAttribute{Optional: true, Computed: true, Attributes: map[string]schema.Attribute{"leaf": plain}},
		}},
		"list": schema.ListNestedAttribute{Optional: true, Computed: true, NestedObject: object(map[string]schema.Attribute{"leaf": plain})},
		"map":  schema.MapNestedAttribute{Optional: true, Computed: true, NestedObject: object(map[string]schema.Attribute{"leaf": computed})},
		"set":  schema.SetNestedAttribute{Optional: true, Computed: true, NestedObject: object(map[string]schema.Attribute{"leaf": plain})},
		"defaulted": schema.SingleNestedAttribute{
			Optional: true, Computed: true,
			Default:    objectdefault.StaticValue(types.ObjectNull(map[string]attr.Type{"leaf": types.StringType})),
			Attributes: map[string]schema.Attribute{"leaf": plain},
		},
		"defaulted_list": schema.ListNestedAttribute{
			Optional: true, Computed: true,
			Default:      listdefault.StaticValue(types.ListNull(types.ObjectType{AttrTypes: map[string]attr.Type{"leaf": types.StringType}})),
			NestedObject: object(map[string]schema.Attribute{"leaf": plain}),
		},
		"defaulted_map": schema.MapNestedAttribute{
			Optional: true, Computed: true,
			Default:      mapdefault.StaticValue(types.MapNull(types.ObjectType{AttrTypes: map[string]attr.Type{"leaf": types.StringType}})),
			NestedObject: object(map[string]schema.Attribute{"leaf": plain}),
		},
		"defaulted_set": schema.SetNestedAttribute{
			Optional: true, Computed: true,
			Default:      setdefault.StaticValue(types.SetNull(types.ObjectType{AttrTypes: map[string]attr.Type{"leaf": types.StringType}})),
			NestedObject: object(map[string]schema.Attribute{"leaf": plain}),
		},
		"optional": schema.SingleNestedAttribute{Optional: true, Attributes: map[string]schema.Attribute{
			"nested": schema.ListNestedAttribute{Optional: true, Computed: true, NestedObject: object(map[string]schema.Attribute{"leaf": plain})},
		}},
	}

	walked, violations := optionalComputedNestedViolations(attributes, "")
	slices.Sort(walked)
	slices.Sort(violations)

	wantWalked := []string{
		"defaulted", "defaulted_list", "defaulted_map", "defaulted_set", "list", "map", "optional.nested", "set", "single",
		"single.inner",
	}
	if !slices.Equal(walked, wantWalked) {
		t.Errorf("walked = %v, want %v", walked, wantWalked)
	}

	wantViolations := []string{
		"list: list.leaf",
		"optional.nested: optional.nested.leaf",
		"set: set.leaf",
		"single.inner: single.inner.leaf",
		"single: single.inner.leaf",
	}
	if !slices.Equal(violations, wantViolations) {
		t.Errorf("violations = %v, want %v", violations, wantViolations)
	}
}

// optionalComputedNestedViolations returns the dotted paths of the optional
// computed nested attributes at any depth of attributes and, as "attribute:
// path", every non-computed attribute below one of them that has no default.
func optionalComputedNestedViolations(attributes map[string]schema.Attribute, prefix string) ([]string, []string) {
	var walked, violations []string

	for name, attribute := range attributes {
		children := nestedObjectAttributes(attribute)
		if children == nil {
			continue
		}

		path := prefix + name

		if attribute.IsOptional() && attribute.IsComputed() {
			walked = append(walked, path)

			if !hasDefault(attribute) {
				for _, child := range nonComputedAttributes(children, path+".") {
					violations = append(violations, path+": "+child)
				}
			}
		}

		innerWalked, innerViolations := optionalComputedNestedViolations(children, path+".")
		walked = append(walked, innerWalked...)
		violations = append(violations, innerViolations...)
	}

	return walked, violations
}

// nonComputedAttributes returns the dotted paths of the non-computed attributes
// at any depth below attributes.
func nonComputedAttributes(attributes map[string]schema.Attribute, prefix string) []string {
	var found []string

	for name, attribute := range attributes {
		if !attribute.IsComputed() {
			found = append(found, prefix+name)
		}

		if children := nestedObjectAttributes(attribute); children != nil {
			found = append(found, nonComputedAttributes(children, prefix+name+".")...)
		}
	}

	return found
}

// hasDefault reports whether a nested attribute carries a default.
func hasDefault(attribute schema.Attribute) bool {
	switch nested := attribute.(type) {
	case schema.SingleNestedAttribute:
		return nested.Default != nil
	case schema.ListNestedAttribute:
		return nested.Default != nil
	case schema.MapNestedAttribute:
		return nested.Default != nil
	case schema.SetNestedAttribute:
		return nested.Default != nil
	}

	return false
}

// collectNamedAttributes gathers every attribute called name in a schema,
// descending into nested blocks, keyed by its dotted path.
func collectNamedAttributes(attributes map[string]schema.Attribute, name, prefix string, found map[string]schema.Attribute) {
	for attributeName, attribute := range attributes {
		path := prefix + attributeName

		if attributeName == name {
			found[path] = attribute
		}

		switch nested := attribute.(type) {
		case schema.SingleNestedAttribute:
			collectNamedAttributes(nested.Attributes, name, path+".", found)
		case schema.ListNestedAttribute:
			collectNamedAttributes(nested.NestedObject.Attributes, name, path+".", found)
		case schema.MapNestedAttribute:
			collectNamedAttributes(nested.NestedObject.Attributes, name, path+".", found)
		}
	}
}

// requiresReplace runs the modifiers against a changed value on an existing
// object and reports whether any of them asks for a replacement. A null config
// value models the attribute being absent from the configuration, where the
// planned value is the schema default rather than anything the practitioner
// asked for.
func requiresReplace(t *testing.T, modifiers []planmodifier.String, config types.String) bool {
	t.Helper()

	ctx := context.Background()
	existing := tftypes.NewValue(
		tftypes.Object{AttributeTypes: map[string]tftypes.Type{}},
		map[string]tftypes.Value{},
	)

	planned := config
	if config.IsNull() {
		planned = types.StringValue("")
	}

	req := planmodifier.StringRequest{
		State:       tfsdk.State{Raw: existing},
		Plan:        tfsdk.Plan{Raw: existing},
		StateValue:  types.StringValue("old-class"),
		PlanValue:   planned,
		ConfigValue: config,
	}

	for _, modifier := range modifiers {
		resp := &planmodifier.StringResponse{PlanValue: req.PlanValue}

		modifier.PlanModifyString(ctx, req, resp)

		if resp.RequiresReplace {
			return true
		}
	}

	return false
}

// A zero or negative wait_timeout makes the readiness wait time out at once, so
// it fails the plan whenever wait_for_ready asks for the wait. Without the wait
// the value is unused and stays accepted.
func TestWaitTimeoutValidation(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name      string
		wait      types.Bool
		timeout   types.String
		wantError bool
	}{
		{name: "positive duration", wait: types.BoolValue(true), timeout: types.StringValue("10m")},
		{name: "zero duration", wait: types.BoolValue(true), timeout: types.StringValue("0s"), wantError: true},
		{name: "negative duration", wait: types.BoolValue(true), timeout: types.StringValue("-5m"), wantError: true},
		{name: "malformed duration", wait: types.BoolValue(true), timeout: types.StringValue("soon"), wantError: true},
		{name: "duration not yet known", wait: types.BoolValue(true), timeout: types.StringUnknown()},
		{name: "duration left to its default", wait: types.BoolValue(true), timeout: types.StringNull()},
		{name: "not waiting", wait: types.BoolValue(false), timeout: types.StringValue("-5m")},
		{name: "wait left to its default", wait: types.BoolNull(), timeout: types.StringValue("-5m")},
		{name: "wait not yet known", wait: types.BoolUnknown(), timeout: types.StringValue("-5m")},
	}

	ctx := context.Background()
	attributes := waitBehaviorAttributes()
	timeoutAttribute := attributes["wait_timeout"].(schema.StringAttribute)
	waitSchema := schema.Schema{Attributes: attributes}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			wait, err := tt.wait.ToTerraformValue(ctx)
			if err != nil {
				t.Fatal(err)
			}

			timeout, err := tt.timeout.ToTerraformValue(ctx)
			if err != nil {
				t.Fatal(err)
			}

			req := validator.StringRequest{
				Path:        path.Root("wait_timeout"),
				ConfigValue: tt.timeout,
				Config: tfsdk.Config{
					Schema: waitSchema,
					Raw: tftypes.NewValue(waitSchema.Type().TerraformType(ctx), map[string]tftypes.Value{
						"wait_for_ready": wait,
						"wait_timeout":   timeout,
					}),
				},
			}
			resp := &validator.StringResponse{}

			for _, v := range timeoutAttribute.Validators {
				v.ValidateString(ctx, req, resp)
			}

			if resp.Diagnostics.HasError() != tt.wantError {
				t.Errorf("diagnostics = %v, wantError %v", resp.Diagnostics, tt.wantError)
			}

			for _, d := range resp.Diagnostics.Errors() {
				withPath, ok := d.(diag.DiagnosticWithPath)
				if !ok || d.Summary() != "Invalid wait_timeout" || !withPath.Path().Equal(path.Root("wait_timeout")) {
					t.Errorf("error %q is not reported as an invalid wait_timeout on the attribute", d.Summary())
				}
			}
		})
	}
}

// passwordAttributes lists every password attribute the guard below expects
// to find. A walk that finds a different set fails, so a renamed attribute or a
// broken walk cannot switch the guard off, and a new password attribute has to
// be added here deliberately.
var passwordAttributes = []string{
	"cozystack_clickhouse.users.password",
	"cozystack_mongodb.users.password",
	"cozystack_nats.users.password",
	"cozystack_opensearch.users.password",
	"cozystack_rabbitmq.users.password",
	"cozystack_vpn.users.password",
}

// TestPasswordsKeptWhenUnconfigured checks every password attribute. A stored
// password has to be carried into a plan whose configuration leaves it out,
// while a user with nothing stored keeps an unknown password for the chart to
// generate rather than a known null.
func TestPasswordsKeptWhenUnconfigured(t *testing.T) {
	t.Parallel()

	ctx := context.Background()
	attributes := namedAttributes(t, "password")

	var walked []string

	for typeName, found := range attributes {
		for path := range found {
			walked = append(walked, typeName+"."+path)
		}
	}

	slices.Sort(walked)

	if !slices.Equal(walked, passwordAttributes) {
		t.Fatalf("password attributes = %v, want %v", walked, passwordAttributes)
	}

	for typeName, found := range attributes {
		for path, attribute := range found {
			text, ok := attribute.(schema.StringAttribute)
			if !ok {
				t.Errorf("%s: %s is not a string attribute", typeName, path)

				continue
			}

			for _, stored := range []types.String{types.StringValue("stored"), types.StringNull()} {
				resp := &planmodifier.StringResponse{PlanValue: types.StringUnknown()}

				for _, modifier := range text.PlanModifiers {
					modifier.PlanModifyString(ctx, planmodifier.StringRequest{
						State:       tfsdk.State{Raw: tftypes.NewValue(tftypes.Object{}, map[string]tftypes.Value{})},
						StateValue:  stored,
						PlanValue:   resp.PlanValue,
						ConfigValue: types.StringNull(),
					}, resp)
				}

				want := stored
				if stored.IsNull() {
					want = types.StringUnknown()
				}

				if !resp.PlanValue.Equal(want) {
					t.Errorf("%s: %s with %v stored plans %v, want %v", typeName, path, stored, resp.PlanValue, want)
				}
			}
		}
	}
}
