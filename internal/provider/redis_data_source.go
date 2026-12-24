package provider

import (
	"context"

	"github.com/cozystack/terraform-provider-cozystack/internal/client"
	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/datasource/schema"
)

var (
	_ datasource.DataSource              = (*redisDataSource)(nil)
	_ datasource.DataSourceWithConfigure = (*redisDataSource)(nil)
)

// redisDataSource implements the cozystack_redis data source.
type redisDataSource struct {
	client *client.Client
}

// NewRedisDataSource is the data source factory registered with the provider.
func NewRedisDataSource() datasource.DataSource {
	return &redisDataSource{}
}

func (d *redisDataSource) Metadata(
	_ context.Context,
	req datasource.MetadataRequest,
	resp *datasource.MetadataResponse,
) {
	resp.TypeName = req.ProviderTypeName + "_redis"
}

func (d *redisDataSource) Configure(
	_ context.Context,
	req datasource.ConfigureRequest,
	resp *datasource.ConfigureResponse,
) {
	d.client = providerClient(req.ProviderData, &resp.Diagnostics)
}

func (d *redisDataSource) Schema(
	_ context.Context,
	_ datasource.SchemaRequest,
	resp *datasource.SchemaResponse,
) {
	resp.Schema = genRedisDataSourceSchema(map[string]schema.Attribute{
		attrID:        schema.StringAttribute{Computed: true, MarkdownDescription: "Synthetic identifier `namespace/name`."},
		attrName:      schema.StringAttribute{Required: true, MarkdownDescription: "Redis instance name."},
		attrNamespace: schema.StringAttribute{Required: true, MarkdownDescription: "Tenant namespace."},

		attrReady:        schema.BoolAttribute{Computed: true, MarkdownDescription: "Whether the instance's `Ready` condition is true."},
		attrUID:          schema.StringAttribute{Computed: true, MarkdownDescription: "Server-assigned object UID (`metadata.uid`)."},
		attrChartVersion: schema.StringAttribute{Computed: true, MarkdownDescription: "Deployed chart version."},
	})
}

func (d *redisDataSource) Read(
	ctx context.Context,
	req datasource.ReadRequest,
	resp *datasource.ReadResponse,
) {
	readDataSource[redisModel](ctx, d.client, client.RedisResource(), req.Config, &resp.State, &resp.Diagnostics)
}
