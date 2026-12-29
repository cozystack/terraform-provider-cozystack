package provider

import (
	"context"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/cozystack/cozystack/api/apps/v1alpha1/postgresql"
	"github.com/cozystack/terraform-provider-cozystack/internal/client"
	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-go/tfprotov6"
	"github.com/hashicorp/terraform-plugin-go/tftypes"
	"k8s.io/apimachinery/pkg/runtime"
)

func fullPostgresSpec() map[string]any {
	return map[string]any{
		"allowCollationChange": true,
		"audit":                map[string]any{"enabled": true, "log": "write, ddl"},
		"autoscaling": map[string]any{
			"dryRun": true, "enabled": true, "maxReplicas": int64(5), "maxReplicationLagSeconds": int64(30),
			"metric": "ReadCPUUtilization", "minReplicas": int64(3), "target": int64(500), "transition": true,
			"serverAddress": "http://vmselect.tenant-root.svc:8481/select/0/prometheus",
		},
		"backup": map[string]any{
			"destinationPath":     "s3://backups/pg/",
			"enabled":             true,
			"endpointCA":          map[string]any{"key": "bundle.crt", "name": "s3-ca"},
			"endpointURL":         "https://s3.example.com",
			"retentionPolicy":     "7d",
			"s3AccessKey":         "example-access-key",
			"s3CredentialsSecret": map[string]any{"accessKeyIDKey": "id", "name": "s3-creds", "secretAccessKeyKey": "secret"},
			"s3SecretKey":         "example-secret-key",
			"schedule":            "0 2 * * *",
			"useSystemBucket":     false,
		},
		"bootstrap": map[string]any{
			"backupID": "20260101T000000", "enabled": true, "newServerName": "pg-restored", "oldName": "pg-old",
			"recoveryTime": "2026-01-01T00:00:00Z", "serverName": "pg-old-archive",
			"sourceImageName": "ghcr.io/cloudnative-pg/postgresql:17.7",
		},
		"databases": map[string]any{
			"app": map[string]any{
				"extensions": []any{"hstore", "uuid-ossp"},
				"roles":      map[string]any{"admin": []any{"app"}, "readonly": []any{"report"}},
			},
		},
		"external": true,
		"flavor":   "postgis",
		"postgresql": map[string]any{
			"parameters":             map[string]any{"max_connections": "200", "work_mem": "8MB"},
			"sharedPreloadLibraries": []any{"pg_prewarm"},
		},
		"quorum":          map[string]any{"maxSyncReplicas": int64(2), "minSyncReplicas": int64(1)},
		"replicas":        int64(3),
		"resources":       map[string]any{"cpu": "500m", "memory": "512Mi"},
		"resourcesPreset": "t1.medium",
		"schedulingClass": "gpu-west",
		"size":            "20Gi",
		"storageClass":    "replicated",
		"tls":             map[string]any{"enabled": true, "required": false},
		"users": map[string]any{
			"app":    map[string]any{"bypassRls": true, "createRole": false, "replication": true},
			"report": map[string]any{"bypassRls": false, "createRole": false, "replication": false},
		},
		"version": "v17",
	}
}

func fullPostgresqlModel() postgresqlModel {
	var model postgresqlModel

	diags := model.flatten(&client.Application{Name: "pg", Namespace: "tenant-root", Spec: fullPostgresSpec()})
	if diags.HasError() {
		panic(diags)
	}

	model.Endpoints = types.ObjectNull(pgConnectionObjectType())

	return model
}

func TestPostgresqlFlatten(t *testing.T) {
	t.Parallel()

	model := fullPostgresqlModel()

	parameters, _ := model.Postgresql.Attributes()["parameters"].(types.Map)
	enabled, _ := model.TLS.Attributes()["enabled"].(types.Bool)

	if model.Replicas.ValueInt64() != 3 || model.SchedulingClass.ValueString() != "gpu-west" ||
		!parameters.Elements()["max_connections"].Equal(types.StringValue("200")) || !enabled.ValueBool() || len(model.Users.Elements()) != 2 {
		t.Errorf("model = %v", model)
	}
}

func TestPostgresqlExpandKeysMatchConfigSpec(t *testing.T) {
	t.Parallel()

	model := fullPostgresqlModel()
	spec := expandSpec(t, &model)

	if want := fullPostgresSpec(); !reflect.DeepEqual(spec, want) {
		t.Errorf("spec = %#v, want %#v", spec, want)
	}

	assertManagedKeys(t, spec, client.PostgresResource())
	assertSpecCoverage(t, spec, postgresql.ConfigSpec{})
	assertSpecCoverage(t, nestedSpec(t, spec, "users", "app"), postgresql.User{})
	assertSpecCoverage(t, nestedSpec(t, spec, "databases", "app"), postgresql.Database{})
}

func storedPostgresql() *postgresqlResourceModel {
	prior := &postgresqlResourceModel{
		postgresqlModel: fullPostgresqlModel(),
		WaitForReady:    types.BoolValue(false),
		WaitTimeout:     types.StringValue("10m"),
	}
	prior.Ready = types.BoolValue(true)
	prior.ChartVersion = types.StringValue("1.0.0")
	prior.UID = types.StringValue("uid-1")

	return prior
}

// withoutPostgresqlSpecValues is the stored object's configuration after every
// attribute whose stored value the provider keeps is removed from it.
func withoutPostgresqlSpecValues(prior *postgresqlResourceModel) *postgresqlResourceModel {
	config := *prior
	config.ID, config.UID, config.ChartVersion = types.StringNull(), types.StringNull(), types.StringNull()
	config.Ready = types.BoolNull()
	withoutComputedValues(postgresSchema(), &config.postgresSpec)
	config.External, config.Users = prior.External, prior.Users
	withTypedNullsIn(context.Background(), postgresSchema(), &config.postgresqlModel)

	return &config
}

func TestPostgresqlRemovedValuesPlanNoChange(t *testing.T) {
	t.Parallel()

	ctx := context.Background()
	prior := storedPostgresql()

	var planned postgresqlResourceModel
	if diags := planUpdate(t, "cozystack_postgres", postgresSchema(), prior, withoutPostgresqlSpecValues(prior)).Get(ctx, &planned); diags.HasError() {
		t.Fatalf("plan.Get: %v", diags)
	}

	if !reflect.DeepEqual(&planned, prior) {
		t.Errorf("planned = %v, want %v", planned, prior)
	}
}

func TestPostgresqlImmutableAttributesReplace(t *testing.T) {
	t.Parallel()

	for name, tt := range map[string]struct {
		change   func(prior, config *postgresqlResourceModel)
		replaces bool
	}{
		"another class":   {func(_, config *postgresqlResourceModel) { config.StorageClass = types.StringValue("local") }, true},
		"the same class":  {func(prior, config *postgresqlResourceModel) { config.StorageClass = prior.StorageClass }, false},
		"another flavor":  {func(_, config *postgresqlResourceModel) { config.Flavor = types.StringValue("postgresql") }, true},
		"the same flavor": {func(prior, config *postgresqlResourceModel) { config.Flavor = prior.Flavor }, false},
		"both left out":   {func(_, _ *postgresqlResourceModel) {}, false},
		"flavor never read": {func(prior, config *postgresqlResourceModel) {
			prior.Flavor = types.StringNull()
			config.Flavor = types.StringValue("postgis")
		}, false},
		"flavor not yet set": {func(prior, _ *postgresqlResourceModel) { prior.Flavor = types.StringNull() }, false},
	} {
		prior := storedPostgresql()
		config := withoutPostgresqlSpecValues(prior)
		tt.change(prior, config)

		if _, replaced := planUpdateReplacing(t, "cozystack_postgres", postgresSchema(), prior, config); (len(replaced) > 0) != tt.replaces {
			t.Errorf("%s: replaced by %v, want a replacement = %v", name, replaced, tt.replaces)
		}
	}
}

// postgresServer serves an object with spec and returns its state and the
// configuration that repeats it.
func postgresServer(t *testing.T, spec map[string]any) (*client.Client, *kindServer, tftypes.Value, tftypes.Value) {
	t.Helper()

	kind := keepStoredKinds()["postgres"]
	api := applicationClient(kind.res, "db", spec)
	h := newKindServer(t, kind.typeName, kind.schema(), api, kind.resource)
	state := h.read("db")

	return api, h, state, h.configurationOf(state)
}

func TestPostgresqlDatabasesFollowTheConfiguredMap(t *testing.T) {
	t.Parallel()

	databases := func(entries map[string]map[string]attr.Value) attr.Value {
		return schemaEntries(postgresSchema(), "databases", entries)
	}
	databasesType := postgresSchema().Attributes["databases"].GetType()

	null, err := databasesType.ValueFromTerraform(context.Background(), tftypes.NewValue(databasesType.TerraformType(context.Background()), nil))
	if err != nil {
		t.Fatal(err)
	}

	for name, tt := range map[string]struct {
		databases attr.Value
		want      any
	}{
		"left out": {null, fullPostgresSpec()["databases"]},
		"empty":    {databases(nil), map[string]any{}},
		"replaced": {databases(map[string]map[string]attr.Value{"other": {}}), map[string]any{"other": map[string]any{}}},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			api, h, state, config := postgresServer(t, fullPostgresSpec())
			config = replaced(t, config, map[string]tftypes.Value{
				"databases": terraformValue(t, tt.databases), "wait_timeout": tftypes.NewValue(tftypes.String, "21m"),
			})

			applied, after := h.apply(h.writing(state), config, h.plan("plan", state, config, nil))
			h.failOn("apply", applied.Diagnostics)

			want := runtime.DeepCopyJSON(fullPostgresSpec())
			want["databases"] = tt.want

			if got := liveSpec(t, api, client.PostgresResource(), "db"); !reflect.DeepEqual(got, want) {
				t.Errorf("spec = %v, want %v", got, want)
			}

			if again := h.plannedValue(after, config); !again.Equal(after) {
				t.Errorf("the plan after the update changes %v to %v", after, again)
			}
		})
	}
}

// Cozystack stores no value for a flag that was never set, and a provider
// before 1.8.0 wrote false for replication.
func TestPostgresqlUserFlagsThatGrantNothingStay(t *testing.T) {
	t.Parallel()

	spec := fullPostgresSpec()
	spec["users"] = map[string]any{"app": map[string]any{"replication": false}}

	_, h, state, config := postgresServer(t, spec)

	if planned := h.plannedValue(state, leftOut(t, config, "users.replication")); !planned.Equal(state) {
		t.Errorf("the plan changes %v to %v", state, planned)
	}
}

func updatedPostgres(t *testing.T, api *client.Client, change func(spec map[string]any)) {
	t.Helper()

	app, err := api.Get(context.Background(), client.PostgresResource(), "tenant-root", "db")
	if err != nil {
		t.Fatal(err)
	}

	change(app.Spec)

	if _, err := api.Update(context.Background(), client.PostgresResource(), &app); err != nil {
		t.Fatal(err)
	}
}

func hasError(diagnostics []*tfprotov6.Diagnostic, text string) bool {
	for _, d := range diagnostics {
		if d.Severity == tfprotov6.DiagnosticSeverityError && strings.Contains(d.Detail, text) {
			return true
		}
	}

	return false
}

func TestPostgresqlUpdateStopsWhenARestoreChangedTheObject(t *testing.T) {
	t.Parallel()

	for name, before := range map[string]bool{"a restore started": false, "a restore ended": true} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			spec := fullPostgresSpec()
			setKey(spec, "bootstrap.enabled", before)

			api, h, state, config := postgresServer(t, spec)
			config = replaced(t, config, map[string]tftypes.Value{"replicas": tftypes.NewValue(tftypes.Number, 5)})
			planned := h.plan("plan", state, config, nil)

			updatedPostgres(t, api, func(spec map[string]any) { setKey(spec, "bootstrap.enabled", !before) })

			applied, _ := h.apply(state, config, planned)
			if !hasError(applied.Diagnostics, "bootstrap") {
				t.Errorf("diagnostics = %v, want an error that names bootstrap", applied.Diagnostics)
			}

			if got := liveSpec(t, api, client.PostgresResource(), "db")["replicas"]; got != int64(3) {
				t.Errorf("replicas = %v, want the object unchanged", got)
			}
		})
	}
}

func TestPostgresqlUnplannedLiveReadsOnlyBootstrap(t *testing.T) {
	t.Parallel()

	api, _, state, _ := postgresServer(t, fullPostgresSpec())
	stored := tfsdk.State{Schema: postgresSchema(), Raw: state}

	for name, tt := range map[string]struct {
		key  string
		want []string
	}{
		"nothing":                         {"", nil},
		"another block of the wrong type": {"quorum.maxSyncReplicas", nil},
		"bootstrap of the wrong type":     {"bootstrap.enabled", []string{"bootstrap"}},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			var diags diag.Diagnostics

			live := liveSpec(t, api, client.PostgresResource(), "db")
			if tt.key != "" {
				setKey(live, tt.key, "x")
			}

			if got := new(postgresqlResourceModel).unplannedLive(t.Context(), stored, &diags)(live); !slices.Equal(got, tt.want) || diags.HasError() {
				t.Errorf("unplannedLive = %v with %v, want %v", got, diags, tt.want)
			}
		})
	}
}

// A state that a provider without the attributes wrote holds neither bootstrap
// nor the S3 settings, and a plan with -refresh=false does not read them.
func TestPostgresqlUpdateKeepsARestoreThatStateLacks(t *testing.T) {
	t.Parallel()

	api, h, state, config := postgresServer(t, fullPostgresSpec())

	unread, err := tftypes.Transform(state, func(at *tftypes.AttributePath, value tftypes.Value) (tftypes.Value, error) {
		names := strings.Split(at.String(), "\"")
		if len(names) > 1 && names[1] == "bootstrap" || len(names) > 3 && names[1] == "backup" && names[3] != "enabled" && names[3] != "use_system_bucket" {
			return tftypes.NewValue(value.Type(), nil), nil
		}

		return value, nil
	})
	if err != nil {
		t.Fatal(err)
	}

	config = replaced(t, leftOut(t, leftOut(t, config, "bootstrap"), "backup"), map[string]tftypes.Value{"replicas": tftypes.NewValue(tftypes.Number, 5)})

	applied, _ := h.apply(unread, config, h.plan("plan", unread, config, nil))
	h.failOn("apply", applied.Diagnostics)

	want := fullPostgresSpec()
	want["replicas"] = int64(5)

	if got := liveSpec(t, api, client.PostgresResource(), "db"); !reflect.DeepEqual(got, want) {
		t.Errorf("spec = %v, want %v", got, want)
	}
}

func TestPostgresqlRefusesTheSystemBucketDuringARestore(t *testing.T) {
	t.Parallel()

	_, h, state, config := postgresServer(t, fullPostgresSpec())

	config = replaced(t, config, map[string]tftypes.Value{
		"backup": replaced(t, rawAttribute(t, config, "backup"), map[string]tftypes.Value{attrUseSystemBucket: tftypes.NewValue(tftypes.Bool, true)}),
	})

	applied, _ := h.apply(state, config, h.plan("plan", state, config, nil))
	if !hasError(applied.Diagnostics, "use_system_bucket = false") {
		t.Errorf("diagnostics = %v, want the refusal", applied.Diagnostics)
	}
}
