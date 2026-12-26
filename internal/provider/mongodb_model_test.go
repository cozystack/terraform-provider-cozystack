package provider

import (
	"context"
	"reflect"
	"slices"
	"testing"

	"github.com/cozystack/cozystack/api/apps/v1alpha1/mongodb"
	"github.com/cozystack/terraform-provider-cozystack/internal/client"
	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-go/tftypes"
	"k8s.io/apimachinery/pkg/runtime"
)

func fullMongodbSpec() map[string]any {
	return map[string]any{
		"backup": map[string]any{
			"destinationPath":       "s3://backups/docs/",
			"enabled":               true,
			"endpointURL":           "https://s3.example.com",
			"insecureSkipTLSVerify": true,
			"retentionPolicy":       "7d",
			"s3AccessKey":           "example-access-key",
			"s3SecretKey":           "example-secret-key",
			"schedule":              "0 3 * * *",
			"useSystemBucket":       false,
		},
		"bootstrap": map[string]any{"backupName": "2026-01-01T00:00:00Z", "enabled": true, "recoveryTime": "2026-01-01 00:00:00"},
		"databases": map[string]any{
			"app": map[string]any{"roles": map[string]any{"admin": []any{"app"}, "readonly": []any{"report"}}},
		},
		"external":        true,
		"replicas":        int64(5),
		"resources":       map[string]any{"cpu": "500m", "memory": "512Mi"},
		"resourcesPreset": "t1.medium",
		"schedulingClass": "gpu-west",
		"sharding":        true,
		"shardingConfig": map[string]any{
			"configServerSize": "5Gi", "configServers": int64(5), "mongos": int64(3),
			"shards": []any{
				map[string]any{"name": "rs0", "replicas": int64(3), "size": "20Gi"},
				map[string]any{"name": "rs1", "replicas": int64(5), "size": "30Gi"},
			},
		},
		"size":         "20Gi",
		"storageClass": "replicated",
		"users":        map[string]any{"app": map[string]any{"password": "example-password"}, "report": map[string]any{}},
		"version":      "v7",
	}
}

func fullMongodbModel() mongodbModel {
	var model mongodbModel

	diags := model.flatten(&client.Application{Name: "docs", Namespace: "tenant-root", Spec: fullMongodbSpec()})
	if diags.HasError() {
		panic(diags)
	}

	return model
}

func TestMongodbFlatten(t *testing.T) {
	t.Parallel()

	model := fullMongodbModel()

	shards, _ := model.ShardingConfig.Attributes()["shards"].(types.List)
	if model.Replicas.ValueInt64() != 5 || model.Version.ValueString() != "v7" || !model.Sharding.ValueBool() ||
		len(shards.Elements()) != 2 || len(model.Users.Elements()) != 2 {
		t.Errorf("model = %v", model)
	}
}

func TestMongodbExpandKeysMatchConfigSpec(t *testing.T) {
	t.Parallel()

	model := fullMongodbModel()
	spec := expandSpec(t, &model)

	if want := fullMongodbSpec(); !reflect.DeepEqual(spec, want) {
		t.Errorf("spec = %#v, want %#v", spec, want)
	}

	assertManagedKeys(t, spec, client.MongoDBResource())
	assertSpecCoverage(t, spec, mongodb.ConfigSpec{})
	assertSpecCoverage(t, nestedSpec(t, spec, "users", "app"), mongodb.User{})
	assertSpecCoverage(t, nestedSpec(t, spec, "databases", "app"), mongodb.Database{})

	shards, _ := nestedSpec(t, spec, "shardingConfig")["shards"].([]any)
	shard, _ := shards[0].(map[string]any)
	assertSpecCoverage(t, shard, mongodb.Shard{})
}

func storedMongodb() *mongodbResourceModel {
	prior := &mongodbResourceModel{
		mongodbModel: fullMongodbModel(),
		WaitForReady: types.BoolValue(false),
		WaitTimeout:  types.StringValue("10m"),
	}
	prior.Ready = types.BoolValue(true)
	prior.ChartVersion = types.StringValue("1.0.0")
	prior.UID = types.StringValue("uid-1")

	return prior
}

// withoutMongodbSpecValues is the stored object's configuration after every
// attribute whose stored value the provider keeps is removed from it.
func withoutMongodbSpecValues(prior *mongodbResourceModel) *mongodbResourceModel {
	config := *prior
	config.ID, config.UID, config.ChartVersion = types.StringNull(), types.StringNull(), types.StringNull()
	config.Ready = types.BoolNull()
	withoutComputedValues(mongodbSchema(), &config.mongodbSpec)
	config.External, config.Users = prior.External, prior.Users
	withTypedNullsIn(context.Background(), mongodbSchema(), &config.mongodbModel)

	return &config
}

func TestMongodbRemovedValuesPlanNoChange(t *testing.T) {
	t.Parallel()

	ctx := context.Background()
	prior := storedMongodb()

	var planned mongodbResourceModel
	if diags := planUpdate(t, "cozystack_mongodb", mongodbSchema(), prior, withoutMongodbSpecValues(prior)).Get(ctx, &planned); diags.HasError() {
		t.Fatalf("plan.Get: %v", diags)
	}

	if !reflect.DeepEqual(&planned, prior) {
		t.Errorf("planned = %v, want %v", planned, prior)
	}
}

func TestMongodbStorageClassReplaces(t *testing.T) {
	t.Parallel()

	for name, tt := range map[string]struct {
		class    types.String
		replaces bool
	}{
		"another class":  {types.StringValue("local"), true},
		"the same class": {types.StringValue("replicated"), false},
		"left out":       {types.StringNull(), false},
	} {
		prior := storedMongodb()
		config := withoutMongodbSpecValues(prior)
		config.StorageClass = tt.class

		if _, replaced := planUpdateReplacing(t, "cozystack_mongodb", mongodbSchema(), prior, config); (len(replaced) > 0) != tt.replaces {
			t.Errorf("%s: replaced by %v, want a replacement = %v", name, replaced, tt.replaces)
		}
	}
}

// The chart fails on a database without roles while there are users.
func TestMongodbConfiguredDatabaseAlwaysHasRoles(t *testing.T) {
	t.Parallel()

	kind := keepStoredKinds()["mongodb"]
	databases := terraformValue(t, schemaEntries(mongodbSchema(), "databases", map[string]map[string]attr.Value{"app": {}}))
	want := map[string]any{"app": map[string]any{"roles": map[string]any{}}}

	for name, spec := range map[string]map[string]any{
		"create":                    nil,
		"update":                    fullMongodbSpec(),
		"update of one without any": {"databases": map[string]any{"app": map[string]any{}}},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			api := applicationClient(kind.res, "db", spec)
			h := newKindServer(t, kind.typeName, kind.schema(), api, kind.resource)
			state := h.read("db")
			config := h.configurationOf(state)

			if spec == nil {
				api = installationDefaultsClient(kind.res, nil)
				h = newKindServer(t, kind.typeName, kind.schema(), api, kind.resource)
				state = tftypes.NewValue(h.objectType, nil)
			}

			config = replaced(t, config, map[string]tftypes.Value{"databases": databases, "wait_timeout": tftypes.NewValue(tftypes.String, "21m")})

			applied, after := h.apply(state, config, h.plan("plan", state, config, nil))
			h.failOn("apply", applied.Diagnostics)

			if got := liveSpec(t, api, kind.res, "db")["databases"]; !reflect.DeepEqual(got, want) {
				t.Errorf("databases = %v, want %v", got, want)
			}

			if again := h.plannedValue(after, config); !again.Equal(after) {
				t.Errorf("the plan after the apply changes %v to %v", after, again)
			}
		})
	}
}

// A plan modifier alone makes this update, after the framework has marked the
// computed values it finds in a changed configuration.
func TestMongodbARemovedRoleWritesTheRolesOfEveryConfiguredDatabase(t *testing.T) {
	t.Parallel()

	kind := keepStoredKinds()["mongodb"]
	both := map[string]any{"roles": map[string]any{"admin": []any{"u"}, "readonly": []any{"u"}}}
	admin := map[string]any{"roles": map[string]any{"admin": []any{"u"}}}
	stored := map[string]any{
		"databases": map[string]any{"app": both, "bare": map[string]any{}},
		"external":  false,
		"users":     map[string]any{"u": map[string]any{}},
	}

	for name, tt := range map[string]struct{ live, want map[string]any }{
		"no roles":               {map[string]any{}, map[string]any{"roles": map[string]any{}}},
		"roles that state lacks": {both, both},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			h := newKindServer(t, kind.typeName, kind.schema(), applicationClient(kind.res, "db", runtime.DeepCopyJSON(stored)), kind.resource)
			state := h.read("db")
			config := leftOut(t, h.configurationOf(state), "databases.roles.readonly")
			planned := h.plan("plan", state, config, nil)

			live := runtime.DeepCopyJSON(stored)
			setKey(live, "databases.bare", tt.live)

			api := applicationClient(kind.res, "db", live)
			h = newKindServer(t, kind.typeName, kind.schema(), api, kind.resource)

			applied, _ := h.apply(state, config, planned)
			h.failOn("apply", applied.Diagnostics)

			if got, want := liveSpec(t, api, kind.res, "db")["databases"], map[string]any{"app": admin, "bare": tt.want}; !reflect.DeepEqual(got, want) {
				t.Errorf("databases = %v, want %v", got, want)
			}
		})
	}
}

func TestMongodbLeftOutDatabasesStayAsStored(t *testing.T) {
	t.Parallel()

	stored := map[string]any{"databases": map[string]any{"app": map[string]any{}}}

	for name, tt := range map[string]struct {
		live  map[string]any
		stops bool
	}{
		"without roles":          {stored, false},
		"roles that state lacks": {map[string]any{"databases": fullMongodbSpec()["databases"]}, true},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			applied, got := updateOver(t, "mongodb", true, stored, tt.live, "databases")
			if stopped := hasError(applied.Diagnostics, errLiveValueNotRefreshed.Error()); stopped != tt.stops || !stopped && len(applied.Diagnostics) > 0 {
				t.Errorf("diagnostics = %v, want a stop = %v", applied.Diagnostics, tt.stops)
			}

			if !reflect.DeepEqual(got["databases"], tt.live["databases"]) {
				t.Errorf("databases = %v, want %v", got["databases"], tt.live["databases"])
			}
		})
	}
}

func TestMongodbRolesThatStateLacksStayUntilARefresh(t *testing.T) {
	t.Parallel()

	kind := keepStoredKinds()["mongodb"]
	open := func(spec map[string]any) (*client.Client, *kindServer) {
		api := applicationClient(kind.res, "db", spec)

		return api, newKindServer(t, kind.typeName, kind.schema(), api, kind.resource)
	}

	_, before := open(map[string]any{"databases": map[string]any{"app": map[string]any{}}})
	state := before.read("db")
	config := replaced(t, before.configurationOf(state), map[string]tftypes.Value{"wait_timeout": tftypes.NewValue(tftypes.String, "21m")})

	api, h := open(fullMongodbSpec())
	config = leftOut(t, config, "databases.roles")

	applied, after := h.apply(state, config, h.plan("plan", state, config, nil))
	h.failOn("apply", applied.Diagnostics)

	if got, want := liveSpec(t, api, kind.res, "db")["databases"], fullMongodbSpec()["databases"]; !reflect.DeepEqual(got, want) {
		t.Errorf("databases = %v, want %v", got, want)
	}

	planned := rawAttribute(t, h.plannedValue(after, config), "databases")
	if planned.Equal(rawAttribute(t, after, "databases")) {
		t.Error("the plan after the update does not show that the roles go")
	}
}

func TestMongodbValidatesThePlannedBackup(t *testing.T) {
	t.Parallel()

	null, on, off := types.BoolNull(), types.BoolValue(true), types.BoolValue(false)

	for name, tt := range map[string]struct {
		stored, enabled, bucket types.Bool
		refused                 bool
	}{
		"both on":                       {off, on, on, false},
		"agents off":                    {on, off, on, true},
		"agents stored off":             {off, null, on, true},
		"agents stored on":              {on, null, on, false},
		"agents not known":              {off, types.BoolUnknown(), on, false},
		"bucket off":                    {off, off, off, false},
		"bucket not known":              {off, off, types.BoolUnknown(), false},
		"neither configured nor stored": {off, null, null, false},
	} {
		backup := func(enabled, bucket types.Bool) types.Object {
			return schemaBlock(mongodbSchema(), map[string]attr.Value{attrEnabled: enabled, attrUseSystemBucket: bucket}, specBackup)
		}

		prior := storedMongodb()
		prior.Backup = backup(tt.stored, off)
		config := withoutMongodbSpecValues(prior)
		config.Backup = backup(tt.enabled, tt.bucket)

		errs := planErrors(t, "cozystack_mongodb", mongodbSchema(), prior, config)
		if got := slices.Contains(errs, "Conflicting MongoDB backup configuration"); got != tt.refused || !got && len(errs) > 0 {
			t.Errorf("%s: errors = %v, want refused = %v", name, errs, tt.refused)
		}
	}

	prior := storedMongodb()
	prior.Backup = schemaBlock(mongodbSchema(), map[string]attr.Value{attrEnabled: on, attrUseSystemBucket: on}, specBackup)
	config := withoutMongodbSpecValues(prior)
	config.Backup = schemaBlock(mongodbSchema(), map[string]attr.Value{attrEnabled: off}, specBackup)

	if errs := planErrors(t, "cozystack_mongodb", mongodbSchema(), prior, config); len(errs) != 1 {
		t.Errorf("agents turned off under a stored bucket: errors = %v, want one", errs)
	}

	prior.Backup = schemaBlock(mongodbSchema(), map[string]attr.Value{attrEnabled: off, attrUseSystemBucket: on}, specBackup)
	config = withoutMongodbSpecValues(prior)
	config.Replicas = types.Int64Value(5)

	if errs := planErrors(t, "cozystack_mongodb", mongodbSchema(), prior, config); len(errs) != 0 {
		t.Errorf("a stored conflict without a configured block: errors = %v, want none", errs)
	}

	created := withoutMongodbSpecValues(storedMongodb())
	created.Backup = schemaBlock(mongodbSchema(), map[string]attr.Value{attrUseSystemBucket: on}, specBackup)

	if errs := planErrors(t, "cozystack_mongodb", mongodbSchema(), nil, created); len(errs) != 1 {
		t.Errorf("create with the agents left out: errors = %v, want one", errs)
	}
}
