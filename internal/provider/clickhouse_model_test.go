package provider

import (
	"context"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/cozystack/cozystack/api/apps/v1alpha1/clickhouse"
	"github.com/cozystack/terraform-provider-cozystack/internal/client"
	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/path"
	rschema "github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-go/tfprotov6"
	"github.com/hashicorp/terraform-plugin-go/tftypes"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"k8s.io/apimachinery/pkg/runtime"
	k8stesting "k8s.io/client-go/testing"
)

func clickhouseBlock(values map[string]attr.Value, names ...string) types.Object {
	return schemaBlock(clickhouseSchema(), values, names...)
}

func clickhouseUsers(entries map[string]map[string]attr.Value) types.Map {
	return schemaEntries(clickhouseSchema(), "users", entries)
}

func fullClickhouseBackup() map[string]attr.Value {
	str := types.StringValue

	return map[string]attr.Value{
		"cleanup_strategy": str("--keep-last=5"),
		"enabled":          types.BoolValue(true),
		"endpoint":         str("https://s3.example.com"),
		"endpoint_ca":      clickhouseBlock(map[string]attr.Value{"key": str("tls.crt"), "name": str("s3-ca")}, "backup", "endpoint_ca"),
		"restic_password":  str("restic-secret"),
		"s3_access_key":    str("AKIAEXAMPLE"),
		"s3_bucket":        str("s3.example.com/analytics"),
		"s3_credentials_secret": clickhouseBlock(map[string]attr.Value{
			"access_key_id_key": str("id"), "bucket_key": str("bucket"), "endpoint_key": str("url"),
			"name": str("s3-credentials"), "region_key": str("zone"), "secret_access_key_key": str("secret"),
		}, "backup", "s3_credentials_secret"),
		"s3_path_override":  str("analytics"),
		"s3_region":         str("eu-central-1"),
		"s3_secret_key":     str("s3-secret"),
		"schedule":          str("0 2 * * *"),
		"use_system_bucket": types.BoolValue(false),
	}
}

func fullClickhouseUsers() map[string]map[string]attr.Value {
	return map[string]map[string]attr.Value{
		"reader": {"password": types.StringValue("secret"), "readonly": types.BoolValue(true)},
		"writer": {"password": types.StringValue("hunter2"), "readonly": types.BoolValue(false)},
	}
}

func fullClickhouseModel() clickhouseModel {
	str, number := types.StringValue, types.Int64Value

	return clickhouseModel{
		Name:            str("ch"),
		Namespace:       str("tenant-root"),
		SchedulingClass: str("gpu-west"),
		clickhouseSpec: clickhouseSpec{
			Backup: clickhouseBlock(fullClickhouseBackup(), "backup"),
			ClickhouseKeeper: clickhouseBlock(map[string]attr.Value{
				"enabled": types.BoolValue(false), "replicas": number(5), "resources_preset": str("t1.small"), "size": str("2Gi"),
			}, "clickhouse_keeper"),
			LogStorageSize:  str("3Gi"),
			LogTTL:          number(30),
			Replicas:        number(3),
			Resources:       clickhouseBlock(map[string]attr.Value{"cpu": str("500m"), "memory": str("512Mi")}, "resources"),
			ResourcesPreset: str("t1.medium"),
			Shards:          number(2),
			Size:            str("20Gi"),
			StorageClass:    str("local"),
			TLS:             clickhouseBlock(map[string]attr.Value{"enabled": types.BoolValue(true)}, "tls"),
			Users:           clickhouseUsers(fullClickhouseUsers()),
			Version:         str("v25.8"),
		},
	}
}

func fullClickhouseSpec() map[string]any {
	return map[string]any{
		"backup": map[string]any{
			"cleanupStrategy": "--keep-last=5",
			"enabled":         true,
			"endpoint":        "https://s3.example.com",
			"endpointCA":      map[string]any{"key": "tls.crt", "name": "s3-ca"},
			"resticPassword":  "restic-secret",
			"s3AccessKey":     "AKIAEXAMPLE",
			"s3Bucket":        "s3.example.com/analytics",
			"s3CredentialsSecret": map[string]any{
				"accessKeyIDKey": "id", "bucketKey": "bucket", "endpointKey": "url",
				"name": "s3-credentials", "regionKey": "zone", "secretAccessKeyKey": "secret",
			},
			"s3PathOverride":  "analytics",
			"s3Region":        "eu-central-1",
			"s3SecretKey":     "s3-secret",
			"schedule":        "0 2 * * *",
			"useSystemBucket": false,
		},
		"clickhouseKeeper": map[string]any{
			"enabled": false, "replicas": int64(5), "resourcesPreset": "t1.small", "size": "2Gi",
		},
		"logStorageSize":  "3Gi",
		"logTTL":          int64(30),
		"replicas":        int64(3),
		"resources":       map[string]any{"cpu": "500m", "memory": "512Mi"},
		"resourcesPreset": "t1.medium",
		"shards":          int64(2),
		"size":            "20Gi",
		"storageClass":    "local",
		"tls":             map[string]any{"enabled": true},
		"users": map[string]any{
			"reader": map[string]any{"password": "secret", "readonly": true},
			"writer": map[string]any{"password": "hunter2", "readonly": false},
		},
		"version":         "v25.8",
		"schedulingClass": "gpu-west",
	}
}

func TestClickhouseExpand(t *testing.T) {
	t.Parallel()

	model := fullClickhouseModel()

	got, diags := model.expand(context.Background())
	if diags.HasError() {
		t.Fatalf("expand diagnostics: %v", diags)
	}

	if want := fullClickhouseSpec(); !reflect.DeepEqual(got.Spec, want) {
		t.Errorf("spec = %#v, want %#v", got.Spec, want)
	}
}

func TestClickhouseFlatten_RoundTrip(t *testing.T) {
	t.Parallel()

	var model clickhouseModel

	app := &client.Application{Name: "ch", Namespace: "tenant-root", Spec: fullClickhouseSpec()}
	if diags := model.flatten(app); diags.HasError() {
		t.Fatalf("flatten diagnostics: %v", diags)
	}

	want := fullClickhouseModel()
	if !reflect.DeepEqual(model.clickhouseSpec, want.clickhouseSpec) || !model.SchedulingClass.Equal(want.SchedulingClass) {
		t.Errorf("model = %v, want %v", model, want)
	}
}

func TestClickhouseFlattenReportsAValueOfAnotherType(t *testing.T) {
	t.Parallel()

	var model clickhouseModel

	if diags := model.flatten(&client.Application{Spec: map[string]any{"replicas": "two"}}); !diags.HasError() {
		t.Error("no error for replicas that are not a number")
	}
}

func TestClickhouseFlattenReadsAbsentValuesAsNull(t *testing.T) {
	t.Parallel()

	var model clickhouseModel

	app := &client.Application{Spec: map[string]any{"users": map[string]any{"reader": map[string]any{}}}}
	if diags := model.flatten(app); diags.HasError() {
		t.Fatalf("flatten diagnostics: %v", diags)
	}

	if want := clickhouseUsers(map[string]map[string]attr.Value{"reader": nil}); !model.Users.Equal(want) {
		t.Errorf("users = %v, want %v", model.Users, want)
	}

	if !model.Version.IsNull() || !model.Backup.IsNull() {
		t.Errorf("version = %v and backup = %v, want null", model.Version, model.Backup)
	}
}

func TestClickhouseExpandKeysMatchConfigSpec(t *testing.T) {
	t.Parallel()

	model := fullClickhouseModel()

	got, diags := model.expand(context.Background())
	if diags.HasError() {
		t.Fatalf("expand diagnostics: %v", diags)
	}

	assertManagedKeys(t, got.Spec, client.ClickHouseResource())

	// The pinned API predates the field. A pin that has it fails here until
	// this line goes.
	delete(got.Spec, "tls")
	assertSpecCoverage(t, got.Spec, clickhouse.ConfigSpec{})

	users, _ := got.Spec["users"].(map[string]any)
	reader, _ := users["reader"].(map[string]any)
	assertSpecCoverage(t, reader, clickhouse.User{})
}

func TestClickhouseModelFitsBothSchemas(t *testing.T) {
	t.Parallel()

	ctx := context.Background()
	model := fullClickhouseModel()

	dataSource := clickhouseDataSourceSchema()
	dataSourceState := tfsdk.State{Schema: dataSource, Raw: tftypes.NewValue(dataSource.Type().TerraformType(ctx), nil)}

	if diags := dataSourceState.Set(ctx, &model); diags.HasError() {
		t.Fatalf("data source state.Set: %v", diags)
	}

	resource := clickhouseSchema()
	resourceState := tfsdk.State{Schema: resource, Raw: tftypes.NewValue(resource.Type().TerraformType(ctx), nil)}

	if diags := resourceState.Set(ctx, &clickhouseResourceModel{clickhouseModel: model}); diags.HasError() {
		t.Fatalf("resource state.Set: %v", diags)
	}
}

func storedClickhouse() *clickhouseResourceModel {
	prior := &clickhouseResourceModel{
		clickhouseModel: fullClickhouseModel(),
		WaitForReady:    types.BoolValue(false),
		WaitTimeout:     types.StringValue("10m"),
	}
	prior.ID = types.StringValue("tenant-root/ch")
	prior.Ready = types.BoolValue(true)
	prior.ChartVersion = types.StringValue("1.0.0")
	prior.UID = types.StringValue("uid-1")

	return prior
}

func withoutClickhouseSpec(model *clickhouseResourceModel) {
	withoutComputedValues(clickhouseSchema(), &model.clickhouseSpec)
	withTypedNullsIn(context.Background(), clickhouseSchema(), &model.clickhouseModel)
}

// withoutClickhouseSpecValues is the stored object's configuration after every
// computed generated spec attribute but the users is removed from it.
func withoutClickhouseSpecValues(prior *clickhouseResourceModel) *clickhouseResourceModel {
	config := *prior
	config.ID, config.UID, config.ChartVersion = types.StringNull(), types.StringNull(), types.StringNull()
	config.Ready = types.BoolNull()
	withoutClickhouseSpec(&config)
	config.Users = clickhouseUsers(map[string]map[string]attr.Value{"reader": nil, "writer": nil})

	return &config
}

func TestClickhouseRemovedValuesPlanNoChange(t *testing.T) {
	t.Parallel()

	prior := storedClickhouse()

	plan, replace := planUpdateReplacing(t, "cozystack_clickhouse", clickhouseSchema(), prior, withoutClickhouseSpecValues(prior))
	if want := modelRaw(context.Background(), t, clickhouseSchema(), prior); !plan.Raw.Equal(want) {
		t.Errorf("planned %v, want the stored object %v", plan.Raw, want)
	}

	if len(replace) > 0 {
		t.Errorf("replacement planned for %v", replace)
	}
}

func TestClickhouseUpdateWritesTheLiveSpec(t *testing.T) {
	t.Parallel()

	unchanged := func(*clickhouseResourceModel) {}
	otherChange := func(config *clickhouseResourceModel) { config.WaitTimeout = types.StringValue("20m") }
	clearedReadonly := func(spec map[string]any) {
		for _, user := range spec["users"].(map[string]any) {
			delete(user.(map[string]any), "readonly")
		}
	}

	for name, tt := range map[string]struct {
		prior, config func(*clickhouseResourceModel)
		unrecorded    bool
		want          func(spec map[string]any)
	}{
		"the configuration leaves everything out of an imported object": {unchanged, otherChange, true, func(map[string]any) {}},
		"the configuration drops the readonly it set":                   {unchanged, otherChange, false, clearedReadonly},
		"state lacks the spec": {
			func(prior *clickhouseResourceModel) {
				withoutClickhouseSpec(prior)
				prior.Users = types.MapNull(prior.Users.ElementType(context.Background()))
			}, otherChange, true, func(map[string]any) {},
		},
		"state lacks the new blocks, the configuration sets one value of each": {
			func(prior *clickhouseResourceModel) {
				prior.ClickhouseKeeper = types.ObjectNull(prior.ClickhouseKeeper.AttributeTypes(context.Background()))
				prior.Backup = clickhouseBlock(map[string]attr.Value{
					"enabled": types.BoolValue(true), "use_system_bucket": types.BoolValue(false),
				}, "backup")
			},
			func(config *clickhouseResourceModel) {
				config.ClickhouseKeeper = clickhouseBlock(map[string]attr.Value{"enabled": types.BoolValue(true)}, "clickhouse_keeper")
				config.Backup = clickhouseBlock(map[string]attr.Value{"use_system_bucket": types.BoolValue(true), "s3_path_override": types.StringValue("")}, "backup")
			}, true,
			func(spec map[string]any) {
				spec["clickhouseKeeper"].(map[string]any)["enabled"] = true
				spec["backup"].(map[string]any)["useSystemBucket"] = true
				spec["backup"].(map[string]any)["s3PathOverride"] = ""
			},
		},
		"the configuration sets one value of a nested block": {
			unchanged,
			func(config *clickhouseResourceModel) {
				config.Backup = clickhouseBlock(map[string]attr.Value{
					"endpoint_ca": clickhouseBlock(map[string]attr.Value{"name": types.StringValue("other-ca")}, "backup", "endpoint_ca"),
				}, "backup")
			}, true,
			func(spec map[string]any) {
				spec["backup"].(map[string]any)["endpointCA"].(map[string]any)["name"] = "other-ca"
			},
		},
		"the configuration empties the resources": {
			unchanged,
			func(config *clickhouseResourceModel) {
				config.Resources = clickhouseBlock(nil, "resources")
				config.Users = storedClickhouse().Users
			}, false,
			func(spec map[string]any) { spec["resources"] = map[string]any{} },
		},
		"the configuration adds a user without a password": {
			unchanged,
			func(config *clickhouseResourceModel) {
				config.Users = clickhouseUsers(map[string]map[string]attr.Value{"reader": nil, "writer": nil, "auditor": nil})
			}, true,
			func(spec map[string]any) { spec["users"].(map[string]any)["auditor"] = map[string]any{} },
		},
		"the configuration drops one user": {
			unchanged,
			func(config *clickhouseResourceModel) {
				config.Users = clickhouseUsers(map[string]map[string]attr.Value{"reader": nil})
			}, true,
			func(spec map[string]any) { delete(spec["users"].(map[string]any), "writer") },
		},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			ctx := context.Background()
			res := client.ClickHouseResource()

			api := applicationClient(res, "ch", fullClickhouseSpec())
			h := newKindServer(t, "cozystack_clickhouse", clickhouseSchema(), api,
				newAppResource[clickhouseResourceModel, *clickhouseResourceModel](res, "clickhouse", clickhouseSchema))

			prior := storedClickhouse()
			config := withoutClickhouseSpecValues(prior)

			var private []byte
			if !tt.unrecorded {
				private = recordedConfiguration(t, clickhouseSchema(), prior)
			}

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

			got, err := api.Get(ctx, res, "tenant-root", "ch")
			if err != nil {
				t.Fatal(err)
			}

			want := fullClickhouseSpec()
			tt.want(want)

			if !reflect.DeepEqual(got.Spec, want) {
				t.Errorf("spec after update = %v, want %v", got.Spec, want)
			}
		})
	}
}

func TestClickhouseStorageClassReplaces(t *testing.T) {
	t.Parallel()

	for name, tt := range map[string]struct {
		configured types.String
		replaces   bool
	}{
		"another class": {types.StringValue("replicated"), true},
		"empty":         {types.StringValue(""), true},
		"the same":      {types.StringValue("local"), false},
		"left out":      {types.StringNull(), false},
	} {
		prior := storedClickhouse()
		config := withoutClickhouseSpecValues(prior)
		config.StorageClass = tt.configured

		if _, replace := planUpdateReplacing(t, "cozystack_clickhouse", clickhouseSchema(), prior, config); (len(replace) > 0) != tt.replaces {
			t.Errorf("%s: replacement planned for %v, want %v", name, replace, tt.replaces)
		}
	}
}

// Every upstream release is accepted, and a value outside the enum fails at
// plan time rather than at apply.
func TestClickhouseVersionValidator(t *testing.T) {
	t.Parallel()

	ctx := context.Background()

	attribute, ok := clickhouseSchema().Attributes[attrVersion].(rschema.StringAttribute)
	if !ok {
		t.Fatalf("version attribute is not a string attribute")
	}

	for value, wantError := range map[string]bool{
		"v25.8": false, "v25.3": false, "v24.9": false, "25.8": true, "v24.8": true,
	} {
		failed := false

		for _, check := range attribute.Validators {
			response := &validator.StringResponse{}
			check.ValidateString(ctx, validator.StringRequest{
				Path:        path.Root(attrVersion),
				ConfigValue: types.StringValue(value),
			}, response)

			if response.Diagnostics.HasError() {
				failed = true
			}
		}

		if failed != wantError {
			t.Errorf("version %q rejected = %v, want %v", value, failed, wantError)
		}
	}
}

func TestBackupPlaceholdersAreTheAPIDefaults(t *testing.T) {
	t.Parallel()

	for _, application := range []string{"clickhouse", "mariadb"} {
		paths, err := filepath.Glob("../../tools/schemagen/definitions/*/" + application + ".yaml")
		if err != nil || len(paths) == 0 {
			t.Fatalf("definitions = %v: %v", paths, err)
		}

		for _, file := range paths {
			definition, err := os.ReadFile(file)
			if err != nil {
				t.Fatal(err)
			}

			for name, placeholder := range backupPlaceholders(application) {
				if !strings.Contains(string(definition), `"default":"`+placeholder+`"`) {
					t.Errorf("%s has no default %s, the placeholder of %s", file, placeholder, name)
				}
			}
		}
	}
}

func TestClickhouseValidatesThePlannedBackup(t *testing.T) {
	t.Parallel()

	str := types.StringValue
	on, off := types.BoolValue(true), types.BoolValue(false)

	backup := func(values map[string]attr.Value) types.Object { return clickhouseBlock(values, "backup") }
	secret := func(name attr.Value) types.Object {
		return clickhouseBlock(map[string]attr.Value{"name": name}, "backup", "s3_credentials_secret")
	}
	secretType := secret(types.StringNull()).AttributeTypes(context.Background())

	// with is the enabled block with the bucket, the keys and values, where a
	// nil value leaves the attribute out.
	with := func(values map[string]attr.Value) types.Object {
		all := map[string]attr.Value{attrEnabled: on, "s3_bucket": str("b"), "s3_access_key": str("id"), "s3_secret_key": str("key")}
		maps.Copy(all, values)
		maps.DeleteFunc(all, func(_ string, value attr.Value) bool { return value == nil })

		return backup(all)
	}

	// defaulted holds what the API fills in for an object without settings.
	defaulted := map[string]attr.Value{
		attrEnabled: off, attrUseSystemBucket: off, "schedule": str(""), "s3_credentials_secret": secret(str("")), attrS3PathOverride: str(""),
	}
	for name, placeholder := range backupPlaceholders("clickhouse") {
		defaulted[name] = str(placeholder)
	}

	storedEnabled := maps.Clone(defaulted)
	storedEnabled[attrEnabled] = on

	for name, tt := range map[string]struct {
		stored     map[string]attr.Value
		configured types.Object
		want       []string
	}{
		"enabled alone":                      {nil, backup(map[string]attr.Value{attrEnabled: on}), []string{"s3_access_key", "s3_bucket", "s3_secret_key"}},
		"enabled over stored defaults":       {defaulted, backup(map[string]attr.Value{attrEnabled: on}), []string{"s3_access_key", "s3_bucket", "s3_secret_key"}},
		"another flag over a stored enabled": {storedEnabled, backup(map[string]attr.Value{attrUseSystemBucket: off}), []string{"s3_access_key", "s3_bucket", "s3_secret_key"}},
		"no block over a stored enabled":     {storedEnabled, types.ObjectNull(backup(nil).AttributeTypes(context.Background())), nil},
		"block not known yet":                {storedEnabled, types.ObjectUnknown(backup(nil).AttributeTypes(context.Background())), nil},
		"system bucket":                      {nil, backup(map[string]attr.Value{attrEnabled: on, attrUseSystemBucket: on}), nil},
		"system bucket not known yet":        {nil, backup(map[string]attr.Value{attrEnabled: on, attrUseSystemBucket: types.BoolUnknown()}), nil},
		"system bucket only":                 {nil, backup(map[string]attr.Value{attrUseSystemBucket: on}), nil},
		"disabled":                           {storedEnabled, backup(map[string]attr.Value{attrEnabled: off}), nil},
		"enabled not known yet":              {nil, backup(map[string]attr.Value{attrEnabled: types.BoolUnknown()}), nil},
		"every setting":                      {nil, with(nil), nil},
		"a setting not known yet":            {nil, with(map[string]attr.Value{"s3_secret_key": types.StringUnknown()}), nil},
		"no bucket":                          {nil, with(map[string]attr.Value{"s3_bucket": nil}), []string{"s3_bucket"}},
		"an empty key":                       {nil, with(map[string]attr.Value{"s3_access_key": str("")}), []string{"s3_access_key"}},
		"a placeholder key":                  {nil, with(map[string]attr.Value{"s3_secret_key": str("<your-secret-key>")}), []string{"s3_secret_key"}},
		"a named secret":                     {defaulted, backup(map[string]attr.Value{attrEnabled: on, "s3_credentials_secret": secret(str("creds"))}), nil},
		"a secret name not known yet":        {nil, backup(map[string]attr.Value{attrEnabled: on, "s3_credentials_secret": secret(types.StringUnknown())}), nil},
		"a secret block not known yet":       {nil, backup(map[string]attr.Value{attrEnabled: on, "s3_credentials_secret": types.ObjectUnknown(secretType)}), nil},
		"a secret block without a name":      {nil, backup(map[string]attr.Value{attrEnabled: on, "s3_credentials_secret": secret(types.StringNull())}), []string{"s3_access_key", "s3_bucket", "s3_secret_key"}},
		"an empty region":                    {nil, with(map[string]attr.Value{"s3_region": str("")}), []string{"s3_region"}},
		"an empty region with a named secret": {
			nil, with(map[string]attr.Value{"s3_region": str(""), "s3_credentials_secret": secret(str("creds"))}), nil,
		},
		"an empty region with a named secret and a schedule": {
			nil, with(map[string]attr.Value{
				"s3_region": str(""), "s3_credentials_secret": secret(str("creds")), "schedule": str("@daily"), attrResticPassword: str("p"),
			}), nil,
		},
		"an empty cleanup strategy": {nil, with(map[string]attr.Value{"cleanup_strategy": str("")}), nil},
		"an empty cleanup strategy of a schedule": {
			nil, with(map[string]attr.Value{"cleanup_strategy": str(""), "schedule": str("@daily"), attrResticPassword: str("p")}),
			[]string{"cleanup_strategy"},
		},
		"a schedule with every setting empty": {
			nil, with(map[string]attr.Value{
				"schedule": str("@daily"), "s3_bucket": str(""), "s3_access_key": str(""), "s3_secret_key": str(""),
				attrResticPassword: str(""), "s3_region": str(""), "cleanup_strategy": str(""),
			}), []string{"cleanup_strategy", attrResticPassword, "s3_access_key", "s3_bucket", "s3_region", "s3_secret_key"},
		},
		"a schedule with every placeholder": {
			nil, with(map[string]attr.Value{
				"schedule": str("@daily"), "s3_bucket": str("s3.example.org/clickhouse-backups"), "s3_access_key": str("<your-access-key>"),
				"s3_secret_key": str("<your-secret-key>"), attrResticPassword: str("<password>"),
			}), []string{attrResticPassword, "s3_access_key", "s3_bucket", "s3_secret_key"},
		},
		"a schedule with a named secret and an empty cleanup strategy": {
			nil, with(map[string]attr.Value{
				"schedule": str("@daily"), "s3_credentials_secret": secret(str("creds")), "cleanup_strategy": str(""),
			}), []string{"cleanup_strategy", attrResticPassword},
		},
		"a schedule not known yet with a named secret": {
			nil, backup(map[string]attr.Value{attrEnabled: on, "schedule": types.StringUnknown(), "s3_credentials_secret": secret(str("creds"))}), nil,
		},
		"a schedule not known yet without the restic password": {nil, with(map[string]attr.Value{"schedule": types.StringUnknown()}), nil},
		"a schedule not known yet without a bucket": {
			nil, with(map[string]attr.Value{"schedule": types.StringUnknown(), "s3_bucket": nil}), []string{"s3_bucket"},
		},
		"a schedule without the restic password": {nil, with(map[string]attr.Value{"schedule": str("@daily")}), []string{attrResticPassword}},
		"a schedule with the restic password":    {nil, with(map[string]attr.Value{"schedule": str("@daily"), attrResticPassword: str("p")}), nil},
		"a schedule with a named secret": {
			nil, backup(map[string]attr.Value{attrEnabled: on, "schedule": str("@daily"), attrResticPassword: str("p"), "s3_credentials_secret": secret(str("creds"))}),
			[]string{"s3_access_key", "s3_bucket", "s3_secret_key"},
		},
		"a schedule on the system bucket": {nil, backup(map[string]attr.Value{attrEnabled: on, attrUseSystemBucket: on, "schedule": str("@daily")}), nil},
		"a prefix on the system bucket": {
			nil, with(map[string]attr.Value{attrUseSystemBucket: on, attrS3PathOverride: str("other")}), []string{attrS3PathOverride},
		},
		"a prefix not known yet on the system bucket": {
			nil, with(map[string]attr.Value{attrUseSystemBucket: on, attrS3PathOverride: types.StringUnknown()}), nil,
		},
		"an empty prefix on the system bucket": {nil, with(map[string]attr.Value{attrUseSystemBucket: on, attrS3PathOverride: str("")}), nil},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			ctx := context.Background()
			res := client.ClickHouseResource()
			h := newKindServer(t, "cozystack_clickhouse", clickhouseSchema(), applicationClient(res, "ch", map[string]any{}),
				newAppResource[clickhouseResourceModel, *clickhouseResourceModel](res, "clickhouse", clickhouseSchema))

			prior := storedClickhouse()
			config := withoutClickhouseSpecValues(prior)
			config.Backup = tt.configured

			priorRaw := tftypes.NewValue(h.objectType, nil)
			if tt.stored != nil {
				prior.Backup = backup(tt.stored)
				priorRaw = modelRaw(ctx, t, h.schema, prior)
			}

			response := h.planUnchecked(priorRaw, modelRaw(ctx, t, h.schema, config), nil)

			var got []string

			for _, diagnostic := range response.Diagnostics {
				if diagnostic.Severity == tfprotov6.DiagnosticSeverityError {
					got = append(got, fmt.Sprint(diagnostic.Attribute.LastStep()))
				}
			}

			slices.Sort(got)

			want := make([]string, 0, len(tt.want))
			for _, attribute := range tt.want {
				want = append(want, fmt.Sprint(tftypes.AttributeName(attribute)))
			}

			if !slices.Equal(got, want) {
				t.Errorf("errors on %v, want %v: %v", got, want, response.Diagnostics)
			}
		})
	}
}

// clickhouseAPI serves ClickHouse. With declaresTLS it fills tls.enabled in as
// a Cozystack release that has the field does.
func clickhouseAPI(declaresTLS bool) *client.Client {
	res := client.ClickHouseResource()
	api := applicationAPI(res, "other", map[string]any{})

	api.PrependReactor("*", res.Resource, func(action k8stesting.Action) (bool, runtime.Object, error) {
		// An update action has the same method.
		if write, isWrite := action.(k8stesting.CreateAction); isWrite && declaresTLS {
			object, _ := write.GetObject().(*unstructured.Unstructured)
			if _, found, _ := unstructured.NestedBool(object.Object, "spec", "tls", "enabled"); !found {
				_ = unstructured.SetNestedField(object.Object, false, "spec", "tls", "enabled")
			}
		}

		return false, nil, nil
	})

	return client.New(api)
}

func TestClickhouseTLSThroughUpdates(t *testing.T) {
	t.Parallel()

	object := tftypes.Object{AttributeTypes: map[string]tftypes.Type{"enabled": tftypes.Bool}}
	block := func(enabled any) tftypes.Value {
		return tftypes.NewValue(object, map[string]tftypes.Value{"enabled": tftypes.NewValue(tftypes.Bool, enabled)})
	}
	leftOut, on, off := tftypes.NewValue(object, nil), map[string]any{"enabled": true}, map[string]any{"enabled": false}

	for name, declaresTLS := range map[string]bool{"a release with the field": true, "a release without the field": false} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			unset := any(nil)
			if declaresTLS {
				unset = off
			}

			ctx := context.Background()
			res, api := client.ClickHouseResource(), clickhouseAPI(declaresTLS)
			h := newKindServer(t, "cozystack_clickhouse", clickhouseSchema(), api,
				newAppResource[clickhouseResourceModel, *clickhouseResourceModel](res, "clickhouse", clickhouseSchema))

			var private []byte

			state := tftypes.NewValue(h.objectType, nil)

			for i, step := range []struct {
				tls  tftypes.Value
				want any
			}{
				{leftOut, unset}, {leftOut, unset}, {block(true), on}, {leftOut, on}, {block(false), off}, {leftOut, off}, {block(true), on},
			} {
				// log_ttl changes in every step, so that each one writes the object.
				config := h.moduleConfig(map[string]tftypes.Value{
					"name": tftypes.NewValue(tftypes.String, "ch"), "namespace": tftypes.NewValue(tftypes.String, "tenant-root"),
					"log_ttl": tftypes.NewValue(tftypes.Number, i+1), "tls": step.tls,
				})

				var applied *tfprotov6.ApplyResourceChangeResponse

				applied, state = h.apply(state, config, h.plan("plan", state, config, private))
				h.failOn("apply", applied.Diagnostics)
				private = applied.Private

				if again := h.plannedValue(state, config); !again.Equal(state) {
					t.Errorf("step %d: the plan after the apply changes %v to %v", i, state, again)
				}

				got, err := api.Get(ctx, res, "tenant-root", "ch")
				if err != nil {
					t.Fatal(err)
				}

				if !reflect.DeepEqual(got.Spec["tls"], step.want) {
					t.Errorf("step %d: spec.tls = %v, want %v", i, got.Spec["tls"], step.want)
				}
			}
		})
	}
}

func TestClickhouseTLSBlockNeedsEnabled(t *testing.T) {
	t.Parallel()

	res := client.ClickHouseResource()
	h := newKindServer(t, "cozystack_clickhouse", clickhouseSchema(), clickhouseAPI(true),
		newAppResource[clickhouseResourceModel, *clickhouseResourceModel](res, "clickhouse", clickhouseSchema))

	object := tftypes.Object{AttributeTypes: map[string]tftypes.Type{"enabled": tftypes.Bool}}
	for name, tt := range map[string]struct {
		tls     tftypes.Value
		refused bool
	}{
		"no block":    {tftypes.NewValue(object, nil), false},
		"empty block": {tftypes.NewValue(object, map[string]tftypes.Value{"enabled": tftypes.NewValue(tftypes.Bool, nil)}), true},
		"unknown":     {tftypes.NewValue(object, map[string]tftypes.Value{"enabled": tftypes.NewValue(tftypes.Bool, tftypes.UnknownValue)}), false},
		"set":         {tftypes.NewValue(object, map[string]tftypes.Value{"enabled": tftypes.NewValue(tftypes.Bool, false)}), false},
	} {
		validated, err := h.server.ValidateResourceConfig(context.Background(), &tfprotov6.ValidateResourceConfigRequest{
			TypeName: h.typeName, Config: h.dynamic(h.moduleConfig(map[string]tftypes.Value{
				"name": tftypes.NewValue(tftypes.String, "ch"), "namespace": tftypes.NewValue(tftypes.String, "tenant-root"), "tls": tt.tls,
			})),
		})
		if err != nil {
			t.Fatal(err)
		}

		if got := strings.Contains(summaries(validated.Diagnostics), "ERROR"); got != tt.refused {
			t.Errorf("%s: refused = %v, want %v: %s", name, got, tt.refused, summaries(validated.Diagnostics))
		}
	}
}
