package provider

import (
	"context"
	"maps"
	"reflect"
	"testing"

	"github.com/cozystack/terraform-provider-cozystack/internal/client"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	rschema "github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-go/tfprotov6"
	"github.com/hashicorp/terraform-plugin-go/tftypes"
)

// usersKind is a Kind whose users map follows the configuration.
type usersKind struct {
	res         client.Resource
	schema      func() rschema.Schema
	newResource func() resource.Resource
	spec        func() map[string]any
}

var usersKinds = map[string]usersKind{
	"cozystack_bucket": {
		client.BucketResource(), bucketSchema,
		newAppResource[bucketResourceModel, *bucketResourceModel](client.BucketResource(), "bucket", bucketSchema),
		fullBucketSpec,
	},
	"cozystack_clickhouse": {
		client.ClickHouseResource(), clickhouseSchema,
		newAppResource[clickhouseResourceModel, *clickhouseResourceModel](client.ClickHouseResource(), "clickhouse", clickhouseSchema),
		fullClickhouseSpec,
	},
	"cozystack_kafka": {
		client.KafkaResource(), kafkaSchema,
		newAppResource[kafkaResourceModel, *kafkaResourceModel](client.KafkaResource(), "kafka", kafkaSchema),
		fullKafkaSpec,
	},
	"cozystack_mariadb": {
		client.MariaDBResource(), mariadbSchema,
		newAppResource[mariadbResourceModel, *mariadbResourceModel](client.MariaDBResource(), "mariadb", mariadbSchema),
		// The plan refuses to remove a user whom a role names.
		func() map[string]any { return withoutKey(fullMariadbSpec(), "databases") },
	},
	"cozystack_mongodb": {
		client.MongoDBResource(), mongodbSchema,
		newAppResource[mongodbResourceModel, *mongodbResourceModel](client.MongoDBResource(), "mongodb", mongodbSchema),
		fullMongodbSpec,
	},
	"cozystack_nats": {
		client.NATSResource(), natsSchema,
		newAppResource[natsResourceModel, *natsResourceModel](client.NATSResource(), "nats", natsSchema),
		fullNatsSpec,
	},
	"cozystack_opensearch": {
		client.OpenSearchResource(), opensearchSchema,
		newAppResource[opensearchResourceModel, *opensearchResourceModel](client.OpenSearchResource(), "opensearch", opensearchSchema),
		fullOpensearchSpec,
	},
	"cozystack_postgres": {
		client.PostgresResource(), postgresSchema,
		newAppResource[postgresqlResourceModel, *postgresqlResourceModel](client.PostgresResource(), "postgres", postgresSchema),
		fullPostgresSpec,
	},
	"cozystack_rabbitmq": {
		client.RabbitMQResource(), rabbitmqSchema,
		newAppResource[rabbitmqResourceModel, *rabbitmqResourceModel](client.RabbitMQResource(), "rabbitmq", rabbitmqSchema),
		func() map[string]any { return withoutKey(fullRabbitmqSpec(), "vhosts") },
	},
	"cozystack_vpn": {
		client.VPNResource(), vpnSchema,
		newAppResource[vpnResourceModel, *vpnResourceModel](client.VPNResource(), "vpn", vpnSchema),
		fullVPNSpec,
	},
}

// usersServer serves one Kind against a fake API that holds the object "app".
type usersServer struct {
	*kindServer

	kind usersKind
	api  *client.Client
}

func newUsersServer(t *testing.T, typeName string, kind usersKind, spec map[string]any) *usersServer {
	t.Helper()

	api := applicationClient(kind.res, "app", spec)

	return &usersServer{newKindServer(t, typeName, kind.schema(), api, kind.newResource), kind, api}
}

// config is a configuration of the object name with values and null elsewhere.
func (s *usersServer) config(name string, values map[string]tftypes.Value) tftypes.Value {
	object, _ := s.objectType.(tftypes.Object)
	attributes := map[string]tftypes.Value{}

	for attribute, attributeType := range object.AttributeTypes {
		attributes[attribute] = tftypes.NewValue(attributeType, nil)
	}

	maps.Copy(attributes, values)
	attributes[attrName] = tftypes.NewValue(tftypes.String, name)
	attributes[attrNamespace] = tftypes.NewValue(tftypes.String, "tenant-root")

	return tftypes.NewValue(s.objectType, attributes)
}

func (s *usersServer) attribute(object tftypes.Value, name string) tftypes.Value {
	s.t.Helper()

	var attributes map[string]tftypes.Value
	if err := object.As(&attributes); err != nil {
		s.t.Fatal(err)
	}

	return attributes[name]
}

func (s *usersServer) planned(plan *tfprotov6.PlanResourceChangeResponse) tftypes.Value {
	s.t.Helper()

	planned, err := plan.PlannedState.Unmarshal(s.objectType)
	if err != nil {
		s.t.Fatal(err)
	}

	return planned
}

// importApp imports the object "app" and refreshes it, as terraform import does.
func (s *usersServer) importApp() (tftypes.Value, []byte) {
	s.t.Helper()

	ctx := context.Background()

	imported, err := s.server.ImportResourceState(ctx, &tfprotov6.ImportResourceStateRequest{
		TypeName: s.typeName, ID: "tenant-root/app",
	})
	if err != nil {
		s.t.Fatal(err)
	}

	s.failOn("import", imported.Diagnostics)

	read, err := s.server.ReadResource(ctx, &tfprotov6.ReadResourceRequest{
		TypeName: s.typeName, CurrentState: imported.ImportedResources[0].State, Private: imported.ImportedResources[0].Private,
	})
	if err != nil {
		s.t.Fatal(err)
	}

	s.failOn("read", read.Diagnostics)

	state, err := read.NewState.Unmarshal(s.objectType)
	if err != nil {
		s.t.Fatal(err)
	}

	return state, read.Private
}

func (s *usersServer) specOf(name string) map[string]any {
	s.t.Helper()

	app, err := s.api.Get(context.Background(), s.kind.res, "tenant-root", name)
	if err != nil {
		s.t.Fatal(err)
	}

	return app.Spec
}

func (s *usersServer) emptyUsers() tftypes.Value {
	object, _ := s.objectType.(tftypes.Object)

	return tftypes.NewValue(object.AttributeTypes["users"], map[string]tftypes.Value{})
}

// failUnlessUsersRemoved fails unless plan removes every user from a state that
// holds some.
func (s *usersServer) failUnlessUsersRemoved(state, planned tftypes.Value) {
	s.t.Helper()

	var stored map[string]tftypes.Value
	if err := s.attribute(state, "users").As(&stored); err != nil {
		s.t.Fatal(err)
	}

	if len(stored) == 0 {
		s.t.Fatal("state holds no users to remove")
	}

	if got := s.attribute(planned, "users"); !got.Equal(s.emptyUsers()) {
		s.t.Errorf("planned users = %v, want an empty map", got)
	}
}

func eachUsersKind(t *testing.T, test func(t *testing.T, typeName string, kind usersKind)) {
	t.Helper()

	for typeName, kind := range usersKinds {
		t.Run(typeName, func(t *testing.T) {
			t.Parallel()
			test(t, typeName, kind)
		})
	}
}

func TestRemovingOnlyUsersRemovesEveryUser(t *testing.T) {
	t.Parallel()

	eachUsersKind(t, func(t *testing.T, typeName string, kind usersKind) {
		t.Helper()

		s := newUsersServer(t, typeName, kind, kind.spec())
		imported, _ := s.importApp()
		config := s.config("new", map[string]tftypes.Value{"users": s.attribute(imported, "users")})

		none := tftypes.NewValue(s.objectType, nil)
		created, state := s.apply(none, config, s.plan("plan create", none, config, nil))
		s.failOn("create", created.Diagnostics)

		without := s.config("new", nil)
		plan := s.plan("plan update", state, without, created.Private)
		planned := s.planned(plan)
		s.failUnlessUsersRemoved(state, planned)

		if s.attribute(planned, attrReady).IsKnown() {
			t.Error("planned ready is known, want unknown on an update")
		}

		updated, after := s.apply(state, without, plan)
		s.failOn("update", updated.Diagnostics)

		if users := s.specOf("new")["users"]; !reflect.DeepEqual(users, map[string]any{}) {
			t.Errorf("users after the update = %v, want an empty map", users)
		}

		if again := s.planned(s.plan("plan again", after, without, updated.Private)); !again.Equal(after) {
			t.Errorf("the plan after the update changes %v to %v", after, again)
		}
	})
}

func TestImportedUsersMissingFromTheConfigurationPlanTheirRemoval(t *testing.T) {
	t.Parallel()

	eachUsersKind(t, func(t *testing.T, typeName string, kind usersKind) {
		t.Helper()

		s := newUsersServer(t, typeName, kind, kind.spec())
		state, private := s.importApp()

		if users := s.specOf("app")["users"]; !reflect.DeepEqual(users, kind.spec()["users"]) {
			t.Errorf("users after the import = %v, want %v", users, kind.spec()["users"])
		}

		s.failUnlessUsersRemoved(state, s.planned(s.plan("plan", state, s.config("app", nil), private)))
	})
}

// State without users is what a release that read an empty map as null leaves
// behind. Planned without a refresh, an update cannot show the users it would
// remove, so it keeps them.
func TestUsersMissingFromStateStayThroughOneUpdate(t *testing.T) {
	t.Parallel()

	eachUsersKind(t, func(t *testing.T, typeName string, kind usersKind) {
		t.Helper()

		s := newUsersServer(t, typeName, kind, kind.spec())
		imported, _ := s.importApp()

		var stored map[string]tftypes.Value
		if err := imported.As(&stored); err != nil {
			t.Fatal(err)
		}

		stored["users"] = tftypes.NewValue(s.emptyUsers().Type(), nil)
		state := tftypes.NewValue(s.objectType, stored)
		config := s.config("app", map[string]tftypes.Value{"wait_timeout": tftypes.NewValue(tftypes.String, "20m")})

		applied, after := s.apply(state, config, s.plan("plan", state, config, nil))
		s.failOn("apply", applied.Diagnostics)

		if users := s.specOf("app")["users"]; !reflect.DeepEqual(users, kind.spec()["users"]) {
			t.Errorf("users after the update = %v, want %v", users, kind.spec()["users"])
		}

		s.failUnlessUsersRemoved(after, s.planned(s.plan("plan again", after, config, applied.Private)))
	})
}

// The API fills a users key missing from a create with the users the
// installation defaults name.
func TestCreateWithoutUsersGrantsNobodyAccess(t *testing.T) {
	t.Parallel()

	eachUsersKind(t, func(t *testing.T, typeName string, kind usersKind) {
		t.Helper()

		api := installationDefaultsClient(kind.res, map[string]any{"users": kind.spec()["users"]})
		s := &usersServer{newKindServer(t, typeName, kind.schema(), api, kind.newResource), kind, api}
		config := s.config("new", nil)
		none := tftypes.NewValue(s.objectType, nil)

		created, state := s.apply(none, config, s.plan("plan create", none, config, nil))
		s.failOn("create", created.Diagnostics)

		if users := s.specOf("new")["users"]; !reflect.DeepEqual(users, map[string]any{}) {
			t.Errorf("users after the create = %v, want an empty map", users)
		}

		if again := s.planned(s.plan("plan again", state, config, created.Private)); !again.Equal(state) {
			t.Errorf("the plan after the create changes %v to %v", state, again)
		}
	})
}
