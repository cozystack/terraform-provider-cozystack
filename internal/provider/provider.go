// Package provider implements the Cozystack Terraform/OpenTofu provider.
package provider

import (
	"context"
	"fmt"

	"github.com/cozystack/terraform-provider-cozystack/internal/client"
	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/ephemeral"
	"github.com/hashicorp/terraform-plugin-framework/provider"
	"github.com/hashicorp/terraform-plugin-framework/provider/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/types"
)

// Ensure CozystackProvider satisfies the provider interfaces.
var (
	_ provider.Provider                       = (*CozystackProvider)(nil)
	_ provider.ProviderWithEphemeralResources = (*CozystackProvider)(nil)
)

// CozystackProvider is the provider implementation.
type CozystackProvider struct {
	// version is set at build time and surfaced in the provider metadata.
	version string
}

// providerModel maps the provider configuration block to Go types.
type providerModel struct {
	Host                 types.String  `tfsdk:"host"`
	Token                types.String  `tfsdk:"token"`
	ClusterCACertificate types.String  `tfsdk:"cluster_ca_certificate"`
	ClientCertificate    types.String  `tfsdk:"client_certificate"`
	ClientKey            types.String  `tfsdk:"client_key"`
	Exec                 *providerExec `tfsdk:"exec"`
	Insecure             types.Bool    `tfsdk:"insecure"`
	ConfigPath           types.String  `tfsdk:"config_path"`
	ConfigContext        types.String  `tfsdk:"config_context"`
	InCluster            types.Bool    `tfsdk:"in_cluster"`
}

// providerExec maps the exec credential plugin block.
type providerExec struct {
	APIVersion types.String      `tfsdk:"api_version"`
	Command    types.String      `tfsdk:"command"`
	Args       []string          `tfsdk:"args"`
	Env        map[string]string `tfsdk:"env"`
}

// New returns a factory for the provider, wired with the build version.
func New(version string) func() provider.Provider {
	return func() provider.Provider {
		return &CozystackProvider{version: version}
	}
}

// Metadata sets the provider type name and version.
func (p *CozystackProvider) Metadata(
	_ context.Context,
	_ provider.MetadataRequest,
	resp *provider.MetadataResponse,
) {
	resp.TypeName = "cozystack"
	resp.Version = p.version
}

// Schema defines the provider-level configuration, mirroring the conventions of
// the official kubernetes provider so connection settings transfer directly.
func (p *CozystackProvider) Schema(
	_ context.Context,
	_ provider.SchemaRequest,
	resp *provider.SchemaResponse,
) {
	resp.Schema = schema.Schema{
		MarkdownDescription: "Manage Cozystack resources through its aggregated " +
			"Kubernetes API (`apps.cozystack.io`).\n\n" +
			"An in-place update of a resource with typed attributes keeps the top-level spec fields it does not " +
			"model, writing back the values the server returns, except a deprecated field whose replacement the " +
			"update changes. A block the resource models is written from the configuration, so a field it does " +
			"not model there is dropped unless the resource's documentation says the update keeps it.",
		Attributes: providerSchemaAttributes(),
	}
}

func providerSchemaAttributes() map[string]schema.Attribute {
	return map[string]schema.Attribute{
		"host": schema.StringAttribute{
			Optional:            true,
			MarkdownDescription: "Kubernetes API server URL. Falls back to `KUBE_HOST`.",
		},
		"token": schema.StringAttribute{
			Optional:            true,
			Sensitive:           true,
			MarkdownDescription: "Bearer token for authentication. Falls back to `KUBE_TOKEN`.",
		},
		"cluster_ca_certificate": schema.StringAttribute{
			Optional: true,
			MarkdownDescription: "PEM-encoded CA bundle used to verify the API server. " +
				"Falls back to `KUBE_CLUSTER_CA_CERT_DATA`.",
		},
		"client_certificate": schema.StringAttribute{
			Optional:            true,
			MarkdownDescription: "PEM-encoded client certificate for mTLS authentication.",
		},
		"client_key": schema.StringAttribute{
			Optional:            true,
			Sensitive:           true,
			MarkdownDescription: "PEM-encoded client key for mTLS authentication.",
		},
		"exec": execSchemaAttribute(),
		"insecure": schema.BoolAttribute{
			Optional: true,
			MarkdownDescription: "Skip TLS verification of the API server certificate. " +
				"Falls back to `KUBE_INSECURE`.",
		},
		"config_path": schema.StringAttribute{
			Optional: true,
			MarkdownDescription: "Path to a kubeconfig file. " +
				"Falls back to `KUBE_CONFIG_PATH`, then `KUBECONFIG`.",
		},
		"config_context": schema.StringAttribute{
			Optional:            true,
			MarkdownDescription: "kubeconfig context to use. Falls back to `KUBE_CTX`.",
		},
		"in_cluster": schema.BoolAttribute{
			Optional: true,
			MarkdownDescription: "Use the in-cluster service account configuration " +
				"instead of a kubeconfig.",
		},
	}
}

// execSchemaAttribute is the optional exec credential plugin block.
func execSchemaAttribute() schema.SingleNestedAttribute {
	return schema.SingleNestedAttribute{
		Optional: true,
		MarkdownDescription: "Exec credential plugin used to obtain a bearer token dynamically " +
			"(e.g. an OIDC login helper such as `kubectl oidc-login`). Mirrors the kubernetes provider.",
		Attributes: map[string]schema.Attribute{
			"api_version": schema.StringAttribute{
				Required:            true,
				MarkdownDescription: "Exec plugin API version, e.g. `client.authentication.k8s.io/v1`.",
			},
			"command": schema.StringAttribute{
				Required:            true,
				MarkdownDescription: "Command to execute.",
			},
			"args": schema.ListAttribute{
				Optional:            true,
				ElementType:         types.StringType,
				MarkdownDescription: "Arguments passed to the command.",
			},
			"env": schema.MapAttribute{
				Optional:            true,
				ElementType:         types.StringType,
				MarkdownDescription: "Environment variables set for the command.",
			},
		},
	}
}

// Configure resolves the connection settings and builds the API client shared
// by all resources and data sources.
func (p *CozystackProvider) Configure(
	ctx context.Context,
	req provider.ConfigureRequest,
	resp *provider.ConfigureResponse,
) {
	var model providerModel

	resp.Diagnostics.Append(req.Config.Get(ctx, &model)...)

	if resp.Diagnostics.HasError() {
		return
	}

	conn := model.connectionConfig()

	conn.ApplyEnvDefaults()

	restConfig, err := conn.RestConfig()
	if err != nil {
		resp.Diagnostics.AddError("Unable to build Kubernetes client configuration", err.Error())

		return
	}

	api, err := client.NewForConfig(restConfig)
	if err != nil {
		resp.Diagnostics.AddError("Unable to create Cozystack API client", err.Error())

		return
	}

	resp.ResourceData = api
	resp.DataSourceData = api
	resp.EphemeralResourceData = api
}

// connectionConfig converts the Terraform model into a client.Config.
func (m *providerModel) connectionConfig() client.Config {
	config := client.Config{
		Host:                 m.Host.ValueString(),
		Token:                m.Token.ValueString(),
		ClusterCACertificate: m.ClusterCACertificate.ValueString(),
		ClientCertificate:    m.ClientCertificate.ValueString(),
		ClientKey:            m.ClientKey.ValueString(),
		Insecure:             m.Insecure.ValueBool(),
		ConfigPath:           m.ConfigPath.ValueString(),
		ConfigContext:        m.ConfigContext.ValueString(),
		InCluster:            m.InCluster.ValueBool(),
	}

	if m.Exec != nil {
		config.Exec = &client.ExecConfig{
			APIVersion: m.Exec.APIVersion.ValueString(),
			Command:    m.Exec.Command.ValueString(),
			Args:       m.Exec.Args,
			Env:        m.Exec.Env,
		}
	}

	return config
}

// Resources returns the resource types implemented by the provider.
func (p *CozystackProvider) Resources(_ context.Context) []func() resource.Resource {
	return []func() resource.Resource{
		newAppResource[tenantResourceModel, *tenantResourceModel](client.TenantResource(), "tenant", tenantSchema),
		newAppResource[redisResourceModel, *redisResourceModel](client.RedisResource(), "redis", redisSchema),
		newModuleResource[etcdResourceModel, *etcdResourceModel](
			client.EtcdResource(), "etcd", moduleResourceSchema("etcd", genEtcdSchema), tenantModule("etcd")),
		newModuleResource[ingressResourceModel, *ingressResourceModel](
			client.IngressResource(), "ingress", moduleResourceSchema("ingress", genIngressSchema), tenantModule("ingress")),
		newModuleResource[monitoringResourceModel, *monitoringResourceModel](
			client.MonitoringResource(), "monitoring", moduleResourceSchema("monitoring", genMonitoringSchema), tenantModule("monitoring")),
		newModuleResource[seaweedfsResourceModel, *seaweedfsResourceModel](
			client.SeaweedFSResource(), "seaweedfs", moduleResourceSchema("seaweedfs", genSeaweedfsSchema), tenantModule("seaweedfs")),
		newModuleResource[computeplaneResourceModel, *computeplaneResourceModel](
			client.ComputePlaneResource(), "computeplane", moduleResourceSchema("computeplane", genComputeplaneSchema), tenantModule("computeplane")),
		newModuleResource[bootboxResourceModel, *bootboxResourceModel](
			client.BootBoxResource(), "bootbox", moduleResourceSchema("bootbox", genBootboxSchema),
			module{"bootbox", "The `bootbox` package of Cozystack creates it in the tenant-root namespace."}),
		newAppResource[qdrantResourceModel, *qdrantResourceModel](client.QdrantResource(), "qdrant", qdrantSchema),
		newAppResource[externalDNSResourceModel, *externalDNSResourceModel](client.ExternalDNSResource(), "external_dns", externalDNSSchema),
		newAppResource[valkeyResourceModel, *valkeyResourceModel](client.ValkeyResource(), "valkey", valkeySchema),
		newAppResource[bucketResourceModel, *bucketResourceModel](client.BucketResource(), "bucket", bucketSchema),
		newAppResource[openbaoResourceModel, *openbaoResourceModel](client.OpenBaoResource(), "openbao", openbaoSchema),
		newAppResource[vpnResourceModel, *vpnResourceModel](client.VPNResource(), "vpn", vpnSchema),
		newAppResource[rabbitmqResourceModel, *rabbitmqResourceModel](client.RabbitMQResource(), "rabbitmq", rabbitmqSchema),
		newAppResource[mariadbResourceModel, *mariadbResourceModel](client.MariaDBResource(), "mariadb", mariadbSchema),
		newAppResource[mongodbResourceModel, *mongodbResourceModel](client.MongoDBResource(), "mongodb", mongodbSchema),
		newAppResource[clickhouseResourceModel, *clickhouseResourceModel](client.ClickHouseResource(), "clickhouse", clickhouseSchema),
		newAppResource[natsResourceModel, *natsResourceModel](client.NATSResource(), "nats", natsSchema),
		newAppResource[opensearchResourceModel, *opensearchResourceModel](client.OpenSearchResource(), "opensearch", opensearchSchema),
		newAppResource[postgresqlResourceModel, *postgresqlResourceModel](client.PostgresResource(), "postgres", postgresSchema),
		newAppResource[tcpbalancerResourceModel, *tcpbalancerResourceModel](client.TCPBalancerResource(), "tcpbalancer", tcpbalancerSchema),
		newAppResource[harborResourceModel, *harborResourceModel](client.HarborResource(), "harbor", harborSchema),
		newAppResource[vpcResourceModel, *vpcResourceModel](client.VPCResource(), "vpc", vpcSchema),
		newAppResource[vpcCozyplaneResourceModel, *vpcCozyplaneResourceModel](client.VPCCozyplaneResource(), "vpc_cozyplane", vpcCozyplaneSchema),
		newAppResource[vmdiskResourceModel, *vmdiskResourceModel](client.VMDiskResource(), "vmdisk", vmdiskSchema),
		newAppResource[kafkaResourceModel, *kafkaResourceModel](client.KafkaResource(), "kafka", kafkaSchema),
		newAppResource[foundationdbResourceModel, *foundationdbResourceModel](client.FoundationDBResource(), "foundationdb", foundationdbSchema),
		newAppResource[vminstanceResourceModel, *vminstanceResourceModel](client.VMInstanceResource(), "vminstance", vminstanceSchema),
		newAppResource[kubernetesResourceModel, *kubernetesResourceModel](client.KubernetesResource(), "kubernetes", kubernetesSchema),
		newAppResource[kubernetesNodesResourceModel, *kubernetesNodesResourceModel](client.KubernetesNodesResource(), "kubernetes_nodes", kubernetesNodesSchema),
		newClusterResource[packageResourceModel, *packageResourceModel](client.PackageResource(), "package", packageSchema),
		newClusterResource[rawSpecResourceModel, *rawSpecResourceModel](client.PackageSourceResource(), "package_source", packageSourceSchema),
		newClusterResource[rawSpecResourceModel, *rawSpecResourceModel](client.ApplicationDefinitionResource(), "application_definition", applicationDefinitionSchema),
		newClusterResource[rawSpecResourceModel, *rawSpecResourceModel](client.SchedulingClassResource(), "scheduling_class", schedulingClassSchema),
		newClusterResource[rawSpecResourceModel, *rawSpecResourceModel](client.BackupClassResource(), "backup_class", backupClassSchema),
		newAppResource[rawSpecNsResourceModel, *rawSpecNsResourceModel](client.BackupResource(), "backup", backupSchema),
		newAppResource[rawSpecNsResourceModel, *rawSpecNsResourceModel](client.BackupJobResource(), "backup_job", backupJobSchema),
		newAppResource[backupPlanResourceModel, *backupPlanResourceModel](client.PlanResource(), "backup_plan", backupPlanSchema),
		newAppResource[restoreJobResourceModel, *restoreJobResourceModel](client.RestoreJobResource(), "restore_job", restoreJobSchema),
		newAppResource[rawSpecNsResourceModel, *rawSpecNsResourceModel](client.TenantGatewayResource(), "tenant_gateway", tenantGatewaySchema),
		newClusterResource[markerResourceModel, *markerResourceModel](client.TenantNamespaceResource(), "tenant_namespace", tenantNamespaceSchema),
		newAppResource[markerNsResourceModel, *markerNsResourceModel](client.TenantModuleResource(), "tenant_module", tenantModuleSchema),
		NewTenantSecretResource,
	}
}

// DataSources returns the data source types implemented by the provider.
func (p *CozystackProvider) DataSources(_ context.Context) []func() datasource.DataSource {
	return []func() datasource.DataSource{
		newAppDataSource[tenantModel, *tenantModel](client.TenantResource(), "tenant", tenantDataSourceSchema),
		newAppDataSource[redisModel, *redisModel](client.RedisResource(), "redis", redisDataSourceSchema),
		newAppDataSource[qdrantModel, *qdrantModel](client.QdrantResource(), "qdrant", qdrantDataSourceSchema),
		newAppDataSource[externalDNSModel, *externalDNSModel](client.ExternalDNSResource(), "external_dns", externalDNSDataSourceSchema),
		newAppDataSource[etcdModel, *etcdModel](client.EtcdResource(), "etcd", moduleSchema("etcd", genEtcdDataSourceSchema)),
		newAppDataSource[ingressModel, *ingressModel](client.IngressResource(), "ingress", moduleSchema("ingress", genIngressDataSourceSchema)),
		newAppDataSource[computeplaneModel, *computeplaneModel](client.ComputePlaneResource(), "computeplane", moduleSchema("computeplane", genComputeplaneDataSourceSchema)),
		newAppDataSource[bootboxModel, *bootboxModel](client.BootBoxResource(), "bootbox", moduleSchema("bootbox", genBootboxDataSourceSchema)),
		newAppDataSource[infoModel, *infoModel](client.InfoResource(), "info", moduleSchema("info", genInfoDataSourceSchema)),
		newAppDataSource[monitoringModel, *monitoringModel](client.MonitoringResource(), "monitoring", moduleSchema("monitoring", genMonitoringDataSourceSchema)),
		newAppDataSource[seaweedfsModel, *seaweedfsModel](client.SeaweedFSResource(), "seaweedfs", moduleSchema("seaweedfs", genSeaweedfsDataSourceSchema)),
		newAppDataSource[valkeyModel, *valkeyModel](client.ValkeyResource(), "valkey", valkeyDataSourceSchema),
		newAppDataSource[bucketModel, *bucketModel](client.BucketResource(), "bucket", bucketDataSourceSchema),
		newAppDataSource[openbaoModel, *openbaoModel](client.OpenBaoResource(), "openbao", openbaoDataSourceSchema),
		newAppDataSource[vpnModel, *vpnModel](client.VPNResource(), "vpn", vpnDataSourceSchema),
		newAppDataSource[rabbitmqModel, *rabbitmqModel](client.RabbitMQResource(), "rabbitmq", rabbitmqDataSourceSchema),
		newAppDataSource[mariadbModel, *mariadbModel](client.MariaDBResource(), "mariadb", mariadbDataSourceSchema),
		newAppDataSource[mongodbModel, *mongodbModel](client.MongoDBResource(), "mongodb", mongodbDataSourceSchema),
		newAppDataSource[clickhouseModel, *clickhouseModel](client.ClickHouseResource(), "clickhouse", clickhouseDataSourceSchema),
		newAppDataSource[natsModel, *natsModel](client.NATSResource(), "nats", natsDataSourceSchema),
		newAppDataSource[opensearchModel, *opensearchModel](client.OpenSearchResource(), "opensearch", opensearchDataSourceSchema),
		newAppDataSource[postgresqlModel, *postgresqlModel](client.PostgresResource(), "postgres", postgresDataSourceSchema),
		newAppDataSource[tcpbalancerModel, *tcpbalancerModel](client.TCPBalancerResource(), "tcpbalancer", tcpbalancerDataSourceSchema),
		newAppDataSource[harborModel, *harborModel](client.HarborResource(), "harbor", harborDataSourceSchema),
		newAppDataSource[vpcModel, *vpcModel](client.VPCResource(), "vpc", vpcDataSourceSchema),
		newAppDataSource[vpcCozyplaneModel, *vpcCozyplaneModel](client.VPCCozyplaneResource(), "vpc_cozyplane", vpcCozyplaneDataSourceSchema),
		newAppDataSource[vmdiskModel, *vmdiskModel](client.VMDiskResource(), "vmdisk", vmdiskDataSourceSchema),
		newAppDataSource[kafkaModel, *kafkaModel](client.KafkaResource(), "kafka", kafkaDataSourceSchema),
		newAppDataSource[foundationdbModel, *foundationdbModel](client.FoundationDBResource(), "foundationdb", foundationdbDataSourceSchema),
		newAppDataSource[vminstanceModel, *vminstanceModel](client.VMInstanceResource(), "vminstance", vminstanceDataSourceSchema),
		newAppDataSource[kubernetesModel, *kubernetesModel](client.KubernetesResource(), "kubernetes", kubernetesDataSourceSchema),
		newAppDataSource[kubernetesNodesModel, *kubernetesNodesModel](client.KubernetesNodesResource(), "kubernetes_nodes", kubernetesNodesDataSourceSchema),
		newAppDataSource[packageModel, *packageModel](client.PackageResource(), "package", packageDataSourceSchema),
		newAppDataSource[rawSpecModel, *rawSpecModel](client.PackageSourceResource(), "package_source", packageSourceDataSourceSchema),
		newAppDataSource[rawSpecModel, *rawSpecModel](client.ApplicationDefinitionResource(), "application_definition", applicationDefinitionDataSourceSchema),
		newAppDataSource[rawSpecModel, *rawSpecModel](client.SchedulingClassResource(), "scheduling_class", schedulingClassDataSourceSchema),
		newAppDataSource[rawSpecModel, *rawSpecModel](client.BackupClassResource(), "backup_class", backupClassDataSourceSchema),
		newAppDataSource[rawSpecNsModel, *rawSpecNsModel](client.BackupResource(), "backup", backupDataSourceSchema),
		newAppDataSource[rawSpecNsModel, *rawSpecNsModel](client.BackupJobResource(), "backup_job", backupJobDataSourceSchema),
		newAppDataSource[backupPlanModel, *backupPlanModel](client.PlanResource(), "backup_plan", backupPlanDataSourceSchema),
		newAppDataSource[restoreJobModel, *restoreJobModel](client.RestoreJobResource(), "restore_job", restoreJobDataSourceSchema),
		newAppDataSource[rawSpecNsModel, *rawSpecNsModel](client.TenantGatewayResource(), "tenant_gateway", tenantGatewayDataSourceSchema),
		newAppDataSource[markerModel, *markerModel](client.TenantNamespaceResource(), "tenant_namespace", tenantNamespaceDataSourceSchema),
		newAppDataSource[markerNsModel, *markerNsModel](client.TenantModuleResource(), "tenant_module", tenantModuleDataSourceSchema),
		NewTenantSecretDataSource,
	}
}

// EphemeralResources returns the ephemeral resource types: secret fetchers that
// never persist their values in state.
func (p *CozystackProvider) EphemeralResources(_ context.Context) []func() ephemeral.EphemeralResource {
	return []func() ephemeral.EphemeralResource{
		NewKubeconfigEphemeral,
		NewTenantSecretEphemeral,
	}
}

// providerClient extracts the configured API client from provider data,
// recording a diagnostic if the type is unexpected. It is shared by the
// Configure methods of resources and data sources.
func providerClient(providerData any, diags *diag.Diagnostics) *client.Client {
	if providerData == nil {
		return nil
	}

	api, ok := providerData.(*client.Client)
	if !ok {
		diags.AddError(
			"Unexpected provider data type",
			fmt.Sprintf("expected *client.Client, got %T", providerData),
		)

		return nil
	}

	return api
}
