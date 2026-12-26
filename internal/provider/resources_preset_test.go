package provider

import (
	"context"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/path"
	rschema "github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/types"
)

func TestPresetChangeKeepsTheStoredResources(t *testing.T) {
	t.Parallel()

	ctx := context.Background()
	preset := types.StringValue("t1.large")

	clickhouse := withoutClickhouseSpecValues(storedClickhouse())
	clickhouse.ResourcesPreset = preset

	externalDNS := withoutExternalDNSSpecValues(storedExternalDNS())
	externalDNS.ResourcesPreset = preset

	foundationdb := withoutFoundationDBSpecValues(storedFoundationDB())
	foundationdb.ResourcesPreset = preset

	mongodb := withoutMongodbSpecValues(storedMongodb())
	mongodb.ResourcesPreset = preset

	nats := withoutNatsSpecValues(storedNats())
	nats.ResourcesPreset = preset

	openbao := withoutOpenbaoSpecValues(storedOpenbao())
	openbao.ResourcesPreset = preset

	opensearch := withoutOpensearchSpecValues(storedOpensearch())
	opensearch.ResourcesPreset = preset

	qdrant := withoutQdrantSpecValues(storedQdrant())
	qdrant.ResourcesPreset = preset

	rabbitmq := withoutRabbitmqSpecValues(storedRabbitmq())
	rabbitmq.ResourcesPreset = preset

	mariadb := withoutMariadbSpecValues(storedMariadb())
	mariadb.ResourcesPreset = preset

	postgres := withoutPostgresqlSpecValues(storedPostgresql())
	postgres.ResourcesPreset = preset

	redis := withoutRedisSpecValues(storedRedis())
	redis.ResourcesPreset = preset

	tcpbalancer := withoutSpecValues(storedTCPBalancer())
	tcpbalancer.ResourcesPreset = preset

	valkey := withoutValkeySpecValues(storedValkey())
	valkey.ResourcesPreset = preset

	vpn := withoutVPNSpecValues(storedVPN())
	vpn.ResourcesPreset = preset

	for typeName, tt := range map[string]struct {
		schema        rschema.Schema
		prior, config any
		stored        types.Object
	}{
		"cozystack_clickhouse":   {clickhouseSchema(), storedClickhouse(), clickhouse, storedClickhouse().Resources},
		"cozystack_external_dns": {externalDNSSchema(), storedExternalDNS(), externalDNS, storedExternalDNS().Resources},
		"cozystack_foundationdb": {foundationdbSchema(), storedFoundationDB(), foundationdb, storedFoundationDB().Resources},
		"cozystack_mariadb":      {mariadbSchema(), storedMariadb(), mariadb, storedMariadb().Resources},
		"cozystack_mongodb":      {mongodbSchema(), storedMongodb(), mongodb, storedMongodb().Resources},
		"cozystack_nats":         {natsSchema(), storedNats(), nats, storedNats().Resources},
		"cozystack_openbao":      {openbaoSchema(), storedOpenbao(), openbao, storedOpenbao().Resources},
		"cozystack_opensearch":   {opensearchSchema(), storedOpensearch(), opensearch, storedOpensearch().Resources},
		"cozystack_postgres":     {postgresSchema(), storedPostgresql(), postgres, storedPostgresql().Resources},
		"cozystack_qdrant":       {qdrantSchema(), storedQdrant(), qdrant, storedQdrant().Resources},
		"cozystack_rabbitmq":     {rabbitmqSchema(), storedRabbitmq(), rabbitmq, storedRabbitmq().Resources},
		"cozystack_redis":        {redisSchema(), storedRedis(), redis, storedRedis().Resources},
		"cozystack_tcpbalancer":  {tcpbalancerSchema(), storedTCPBalancer(), tcpbalancer, storedTCPBalancer().Resources},
		"cozystack_valkey":       {valkeySchema(), storedValkey(), valkey, storedValkey().Resources},
		"cozystack_vpn":          {vpnSchema(), storedVPN(), vpn, storedVPN().Resources},
	} {
		plan, _ := planUpdateReplacing(t, typeName, tt.schema, tt.prior, tt.config)

		var (
			plannedPreset types.String
			resources     types.Object
		)

		diags := plan.GetAttribute(ctx, path.Root("resources_preset"), &plannedPreset)
		diags.Append(plan.GetAttribute(ctx, path.Root("resources"), &resources)...)

		if diags.HasError() {
			t.Fatalf("%s: %v", typeName, diags)
		}

		if !plannedPreset.Equal(preset) || !resources.Equal(tt.stored) || tt.stored.Attributes()["cpu"].IsNull() {
			t.Errorf("%s: planned preset %v and resources %v, want %v and the stored %v", typeName, plannedPreset, resources, preset, tt.stored)
		}
	}
}
