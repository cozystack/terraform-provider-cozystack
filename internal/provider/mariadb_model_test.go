package provider

import (
	"context"
	"maps"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/cozystack/cozystack/api/apps/v1alpha1/mariadb"
	"github.com/cozystack/terraform-provider-cozystack/internal/client"
	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-go/tfprotov6"
	"github.com/hashicorp/terraform-plugin-go/tftypes"
	"k8s.io/apimachinery/pkg/runtime"
)

func mariadbBlock(name string, values map[string]attr.Value) types.Object {
	return schemaBlock(mariadbSchema(), values, name)
}

func mariadbUsers(names ...string) types.Map {
	entries := map[string]map[string]attr.Value{}
	for _, name := range names {
		entries[name] = map[string]attr.Value{"max_user_connections": types.Int64Value(10)}
	}

	return schemaEntries(mariadbSchema(), "users", entries)
}

// mariadbDatabase is a databases map with one entry named app.
func mariadbDatabase(admin, readonly types.List) types.Map {
	databases, _ := mariadbSchema().Attributes["databases"].GetType().(types.MapType)
	database, _ := databases.ElemType.(types.ObjectType)
	roles, _ := database.AttrTypes["roles"].(types.ObjectType)

	return schemaEntries(mariadbSchema(), "databases", map[string]map[string]attr.Value{
		"app": {"roles": types.ObjectValueMust(roles.AttrTypes, map[string]attr.Value{"admin": admin, "readonly": readonly})},
	})
}

func mariadbNames(names ...string) types.List {
	values := make([]attr.Value, 0, len(names))
	for _, name := range names {
		values = append(values, types.StringValue(name))
	}

	return types.ListValueMust(types.StringType, values)
}

func fullMariadbBackup() map[string]attr.Value {
	str := types.StringValue

	return map[string]attr.Value{
		attrEnabled:        types.BoolValue(true),
		"schedule":         str("0 4 * * *"),
		"cleanup_strategy": str("--keep-last=5"),
		"s3_bucket":        str("s3.example.com/bucket"),
		"s3_region":        str("eu-west-1"),
		"s3_access_key":    str("id"),
		"s3_secret_key":    str("key"),
		attrResticPassword: str("restic"),
	}
}

func fullMariadbModel() mariadbModel {
	str := types.StringValue

	return mariadbModel{
		Name:            str("db"),
		Namespace:       str("tenant-root"),
		SchedulingClass: str("gpu-west"),
		mariadbSpec: mariadbSpec{
			Backup:          mariadbBlock("backup", fullMariadbBackup()),
			Replicas:        types.Int64Value(3),
			Resources:       mariadbBlock("resources", map[string]attr.Value{"cpu": str("500m"), "memory": str("512Mi")}),
			ResourcesPreset: str("t1.medium"),
			Size:            str("20Gi"),
			StorageClass:    str("replicated"),
			External:        types.BoolValue(true),
			Version:         str("v10.11"),
			Users:           mariadbUsers("app", "report"),
			Databases:       mariadbDatabase(mariadbNames("app"), mariadbNames("report")),
			TLS:             mariadbBlock("tls", map[string]attr.Value{"issuer": str("cert-manager"), "required": types.BoolValue(true)}),
		},
	}
}

func fullMariadbSpec() map[string]any {
	return map[string]any{
		"backup": map[string]any{
			"enabled":         true,
			"schedule":        "0 4 * * *",
			"cleanupStrategy": "--keep-last=5",
			"s3Bucket":        "s3.example.com/bucket",
			"s3Region":        "eu-west-1",
			"s3AccessKey":     "id",
			"s3SecretKey":     "key",
			"resticPassword":  "restic",
		},
		"replicas":        int64(3),
		"resources":       map[string]any{"cpu": "500m", "memory": "512Mi"},
		"resourcesPreset": "t1.medium",
		"size":            "20Gi",
		"storageClass":    "replicated",
		"external":        true,
		"version":         "v10.11",
		"users": map[string]any{
			"app":    map[string]any{"maxUserConnections": int64(10)},
			"report": map[string]any{"maxUserConnections": int64(10)},
		},
		"databases": map[string]any{
			"app": map[string]any{"roles": map[string]any{"admin": []any{"app"}, "readonly": []any{"report"}}},
		},
		"tls":             map[string]any{"issuer": "cert-manager", "required": true},
		"schedulingClass": "gpu-west",
	}
}

func TestMariadbExpand(t *testing.T) {
	t.Parallel()

	model := fullMariadbModel()

	got, diags := model.expand(context.Background())
	if diags.HasError() {
		t.Fatalf("expand diagnostics: %v", diags)
	}

	if want := fullMariadbSpec(); !reflect.DeepEqual(got.Spec, want) {
		t.Errorf("spec = %#v, want %#v", got.Spec, want)
	}
}

func TestMariadbFlatten_RoundTrip(t *testing.T) {
	t.Parallel()

	var model mariadbModel

	app := &client.Application{Name: "db", Namespace: "tenant-root", Spec: fullMariadbSpec()}
	if diags := model.flatten(app); diags.HasError() {
		t.Fatalf("flatten diagnostics: %v", diags)
	}

	want := fullMariadbModel()
	if !reflect.DeepEqual(model.mariadbSpec, want.mariadbSpec) || !model.SchedulingClass.Equal(want.SchedulingClass) {
		t.Errorf("model = %v, want %v", model, want)
	}
}

// Map entries are outside the recursive ConfigSpec guard.
func TestMariadbExpandKeysMatchConfigSpec(t *testing.T) {
	t.Parallel()

	model := fullMariadbModel()

	got, diags := model.expand(context.Background())
	if diags.HasError() {
		t.Fatalf("expand diagnostics: %v", diags)
	}

	assertManagedKeys(t, got.Spec, client.MariaDBResource())
	assertSpecCoverage(t, got.Spec, mariadb.ConfigSpec{})
	assertSpecCoverage(t, nestedSpec(t, got.Spec, "users", "app"), mariadb.User{})
	assertSpecCoverage(t, nestedSpec(t, got.Spec, "databases", "app"), mariadb.Database{})
}

func storedMariadb() *mariadbResourceModel {
	prior := &mariadbResourceModel{
		mariadbModel: fullMariadbModel(),
		WaitForReady: types.BoolValue(false),
		WaitTimeout:  types.StringValue("10m"),
	}
	prior.ID = types.StringValue("tenant-root/db")
	prior.Ready = types.BoolValue(true)
	prior.ChartVersion = types.StringValue("1.0.0")
	prior.UID = types.StringValue("uid-1")

	return prior
}

// withoutMariadbSpecValues is the stored object's configuration after every
// attribute whose stored value the provider keeps is removed from it.
func withoutMariadbSpecValues(prior *mariadbResourceModel) *mariadbResourceModel {
	config := *prior
	config.ID, config.UID, config.ChartVersion = types.StringNull(), types.StringNull(), types.StringNull()
	config.Ready = types.BoolNull()
	withoutComputedValues(mariadbSchema(), &config.mariadbSpec)
	config.Users = prior.Users
	withTypedNullsIn(context.Background(), mariadbSchema(), &config.mariadbModel)

	return &config
}

func TestMariadbRemovedValuesPlanNoChange(t *testing.T) {
	t.Parallel()

	ctx := context.Background()
	prior := storedMariadb()

	var planned mariadbResourceModel
	if diags := planUpdate(t, "cozystack_mariadb", mariadbSchema(), prior, withoutMariadbSpecValues(prior)).Get(ctx, &planned); diags.HasError() {
		t.Fatalf("plan.Get: %v", diags)
	}

	if !reflect.DeepEqual(&planned, prior) {
		t.Errorf("planned = %v, want %v", planned, prior)
	}
}

func TestMariadbStorageClassReplaces(t *testing.T) {
	t.Parallel()

	for name, tt := range map[string]struct {
		configured types.String
		replaces   bool
	}{
		"another class": {types.StringValue("local"), true},
		"the same":      {types.StringValue("replicated"), false},
		"left out":      {types.StringNull(), false},
	} {
		prior := storedMariadb()
		config := withoutMariadbSpecValues(prior)
		config.StorageClass = tt.configured

		if _, replaced := planUpdateReplacing(t, "cozystack_mariadb", mariadbSchema(), prior, config); (len(replaced) > 0) != tt.replaces {
			t.Errorf("%s: replaced by %v, want a replacement = %v", name, replaced, tt.replaces)
		}
	}
}

// mariadbServer serves an object with fullMariadbSpec and returns its state and
// the configuration that repeats it.
func mariadbServer(t *testing.T) (*client.Client, *kindServer, tftypes.Value, tftypes.Value) {
	t.Helper()

	kind := keepStoredKinds()["mariadb"]
	api := applicationClient(kind.res, "db", fullMariadbSpec())
	h := newKindServer(t, kind.typeName, kind.schema(), api, kind.resource)
	state := h.read("db")

	return api, h, state, h.configurationOf(state)
}

func replaced(t *testing.T, object tftypes.Value, values map[string]tftypes.Value) tftypes.Value {
	t.Helper()

	var attributes map[string]tftypes.Value
	if err := object.As(&attributes); err != nil {
		t.Fatal(err)
	}

	attributes = maps.Clone(attributes)
	maps.Copy(attributes, values)

	return tftypes.NewValue(object.Type(), attributes)
}

func terraformValue(t *testing.T, value attr.Value) tftypes.Value {
	t.Helper()

	out, err := value.ToTerraformValue(context.Background())
	if err != nil {
		t.Fatal(err)
	}

	return out
}

func TestMariadbDatabasesFollowTheConfiguredMap(t *testing.T) {
	t.Parallel()

	noRoles := map[string]map[string]attr.Value{"app": {}}
	databasesType := mariadbSchema().Attributes["databases"].GetType()
	null, err := databasesType.ValueFromTerraform(context.Background(), tftypes.NewValue(databasesType.TerraformType(context.Background()), nil))
	if err != nil {
		t.Fatal(err)
	}

	for name, tt := range map[string]struct {
		databases attr.Value
		want      func(spec map[string]any)
	}{
		"left out":   {null, func(map[string]any) {}},
		"empty":      {schemaEntries(mariadbSchema(), "databases", nil), func(spec map[string]any) { spec["databases"] = map[string]any{} }},
		"no roles":   {schemaEntries(mariadbSchema(), "databases", noRoles), func(spec map[string]any) { setKey(spec, "databases.app.roles", nil) }},
		"admin only": {mariadbDatabase(mariadbNames("app"), types.ListNull(types.StringType)), func(spec map[string]any) { setKey(spec, "databases.app.roles.readonly", nil) }},
		"empty list": {mariadbDatabase(mariadbNames("app"), mariadbNames()), func(spec map[string]any) { setKey(spec, "databases.app.roles.readonly", []any{}) }},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			api, h, state, config := mariadbServer(t)
			config = replaced(t, config, map[string]tftypes.Value{
				"databases": terraformValue(t, tt.databases), "wait_timeout": tftypes.NewValue(tftypes.String, "21m"),
			})

			applied, after := h.apply(h.writing(state), config, h.plan("plan", state, config, nil))
			h.failOn("apply", applied.Diagnostics)

			want := runtime.DeepCopyJSON(fullMariadbSpec())
			tt.want(want)

			if got := liveSpec(t, api, client.MariaDBResource(), "db"); !reflect.DeepEqual(got, want) {
				t.Errorf("spec = %v, want %v", got, want)
			}

			if again := h.plannedValue(after, config); !again.Equal(after) {
				t.Errorf("the plan after the update changes %v to %v", after, again)
			}
		})
	}
}

// Without max_user_connections the chart renders an empty limit.
func TestMariadbUserWithoutALimitGetsZero(t *testing.T) {
	t.Parallel()

	api, h, state, config := mariadbServer(t)
	config = leftOut(t, config, "users.max_user_connections")

	applied, _ := h.apply(state, config, h.plan("plan", state, config, nil))
	h.failOn("apply", applied.Diagnostics)

	users := liveSpec(t, api, client.MariaDBResource(), "db")["users"]
	if want := map[string]any{"app": map[string]any{"maxUserConnections": int64(0)}, "report": map[string]any{"maxUserConnections": int64(0)}}; !reflect.DeepEqual(users, want) {
		t.Errorf("users = %v, want %v", users, want)
	}
}

func TestMariadbRolesNeedTheirUsers(t *testing.T) {
	t.Parallel()

	unknown := types.ListUnknown(types.StringType)
	oneUnknown := types.ListValueMust(types.StringType, []attr.Value{types.StringUnknown()})
	full := fullMariadbModel()

	for name, tt := range map[string]struct {
		users, databases types.Map
		stored           []string
		severity         diag.Severity
		names            string
	}{
		"every user is there":         {full.Users, full.Databases, []string{"app", "report"}, diag.SeverityInvalid, ""},
		"a named user goes":           {mariadbUsers("report"), full.Databases, []string{"app", "report"}, diag.SeverityError, "app (app)"},
		"both go":                     {mariadbUsers(), full.Databases, []string{"app", "report"}, diag.SeverityError, "app (app), report (app)"},
		"the user goes with its role": {mariadbUsers("app"), mariadbDatabase(mariadbNames("app"), mariadbNames()), []string{"app", "report"}, diag.SeverityInvalid, ""},
		"never declared":              {mariadbUsers("app"), full.Databases, []string{"app"}, diag.SeverityWarning, "report (app)"},
		"in both roles":               {mariadbUsers(), mariadbDatabase(mariadbNames("app"), mariadbNames("app")), []string{"app"}, diag.SeverityError, "app (app)"},
		"a create":                    {mariadbUsers("app"), full.Databases, nil, diag.SeverityWarning, "report (app)"},
		"root":                        {mariadbUsers(), mariadbDatabase(mariadbNames("root"), mariadbNames()), nil, diag.SeverityInvalid, ""},
		"never declared, both roles":  {mariadbUsers(), mariadbDatabase(mariadbNames("z", "a"), mariadbNames("a", "z")), nil, diag.SeverityWarning, "a (app), z (app)"},
		"an unknown name":             {mariadbUsers(), mariadbDatabase(oneUnknown, mariadbNames()), nil, diag.SeverityInvalid, ""},
		"null users":                  {types.MapNull(full.Users.ElementType(context.Background())), full.Databases, []string{"app"}, diag.SeverityInvalid, ""},
		"unknown users":               {types.MapUnknown(full.Users.ElementType(context.Background())), full.Databases, []string{"app"}, diag.SeverityInvalid, ""},
		"unknown names":               {mariadbUsers(), mariadbDatabase(unknown, unknown), []string{"app"}, diag.SeverityInvalid, ""},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			ctx := context.Background()
			schema := mariadbSchema()
			state := tfsdk.State{Schema: schema, Raw: tftypes.NewValue(schema.Type().TerraformType(ctx), nil)}

			if tt.stored != nil {
				_, _, stored, _ := mariadbServer(t)
				state.Raw = replaced(t, stored, map[string]tftypes.Value{"users": terraformValue(t, mariadbUsers(tt.stored...))})
			}

			planned := fullMariadbModel()
			planned.Users, planned.Databases = tt.users, tt.databases

			diags := planned.validatePlan(ctx, tfsdk.Config{Schema: schema, Raw: tftypes.NewValue(schema.Type().TerraformType(ctx), nil)}, state)

			if tt.severity == diag.SeverityInvalid {
				if len(diags) != 0 {
					t.Fatalf("diagnostics = %v, want none", diags)
				}

				return
			}

			if len(diags) != 1 || diags[0].Severity() != tt.severity || !strings.Contains(diags[0].Detail(), ": "+tt.names+". ") {
				t.Errorf("diagnostics = %v, want one %s that names %s", diags, tt.severity, tt.names)
			}
		})
	}
}

// The stored roles stay while the configuration leaves databases out, so the
// check has to see them.
func TestMariadbRemovedUserKeepsAStoredRole(t *testing.T) {
	t.Parallel()

	_, h, state, config := mariadbServer(t)
	config = leftOut(t, leftOut(t, config, "databases"), "users")

	isError := func(d *tfprotov6.Diagnostic) bool { return d.Severity == tfprotov6.DiagnosticSeverityError }

	for name, prior := range map[string]tftypes.Value{
		"every value stored": state,
		"no storage class":   replaced(t, state, map[string]tftypes.Value{"storage_class": tftypes.NewValue(tftypes.String, nil)}),
	} {
		for _, update := range []tftypes.Value{config, withWaitTimeout(t, config)} {
			if planned := h.planUnchecked(prior, leftOut(t, update, "storage_class"), nil); !slices.ContainsFunc(planned.Diagnostics, isError) {
				t.Errorf("%s: diagnostics = %v, want an error", name, planned.Diagnostics)
			}
		}
	}
}

// Terraform plans a replacement over the stored state first, although the new
// object gets none of the stored databases.
func TestMariadbReplacementDropsTheStoredRoles(t *testing.T) {
	t.Parallel()

	_, h, state, configured := mariadbServer(t)
	undeclared := replaced(t, state, map[string]tftypes.Value{"users": terraformValue(t, mariadbUsers())})

	for _, name := range []string{"name", "namespace", "storage_class"} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			other := replaced(t, configured, map[string]tftypes.Value{name: tftypes.NewValue(tftypes.String, "other")})
			config := leftOut(t, leftOut(t, other, "databases"), "users")

			for stored, prior := range map[string]tftypes.Value{"declared users": state, "undeclared users": undeclared} {
				planned := h.planUnchecked(prior, config, nil)
				if len(planned.Diagnostics) != 0 || len(planned.RequiresReplace) == 0 {
					t.Errorf("%s: diagnostics = %v, replaced by %v, want a replacement without any", stored, planned.Diagnostics, planned.RequiresReplace)
				}
			}

			if planned := h.planUnchecked(state, leftOut(t, other, "users"), nil); len(planned.Diagnostics) != 1 {
				t.Errorf("diagnostics with the roles configured = %v, want one", planned.Diagnostics)
			}
		})
	}
}

func TestMariadbValidatesTheBackup(t *testing.T) {
	t.Parallel()

	str := types.StringValue
	on, off := types.BoolValue(true), types.BoolValue(false)
	needed := []string{attrResticPassword, "s3_access_key", "s3_bucket", "s3_secret_key"}

	backup := func(values map[string]attr.Value) types.Object { return mariadbBlock("backup", values) }
	with := func(name string, value attr.Value) types.Object {
		values := fullMariadbBackup()
		values[name] = value

		return backup(values)
	}

	// defaulted holds what the API fills in for an object without settings.
	defaulted := map[string]any{"enabled": false, "schedule": "0 2 * * *", "cleanupStrategy": "--keep-last=3", "s3Region": "us-east-1"}
	for name, placeholder := range backupPlaceholders("mariadb") {
		defaulted[map[string]string{
			attrResticPassword: "resticPassword", "s3_access_key": "s3AccessKey", "s3_bucket": "s3Bucket", "s3_secret_key": "s3SecretKey",
		}[name]] = placeholder
	}

	running := maps.Clone(defaulted)
	running["enabled"] = true

	full, _ := fullMariadbSpec()["backup"].(map[string]any)

	for name, tt := range map[string]struct {
		stored     map[string]any // nil for a create
		configured types.Object
		renamed    bool
		want       []string
	}{
		"every setting":                     {nil, backup(fullMariadbBackup()), false, nil},
		"enabled alone":                     {nil, backup(map[string]attr.Value{attrEnabled: on}), false, needed},
		"enabled over stored defaults":      {defaulted, backup(map[string]attr.Value{attrEnabled: on}), false, needed},
		"enabled over stored settings":      {full, backup(map[string]attr.Value{attrEnabled: on}), false, nil},
		"enabled on a replacement":          {full, backup(map[string]attr.Value{attrEnabled: on}), true, needed},
		"schedule over a stored enabled":    {running, backup(map[string]attr.Value{"schedule": str("@daily")}), false, needed},
		"schedule on a replacement":         {running, backup(map[string]attr.Value{"schedule": str("@daily")}), true, nil},
		"disabled over a stored enabled":    {running, backup(map[string]attr.Value{attrEnabled: off}), false, nil},
		"no block over a stored enabled":    {running, types.ObjectNull(backup(nil).AttributeTypes(context.Background())), false, nil},
		"unknown block over stored enabled": {running, types.ObjectUnknown(backup(nil).AttributeTypes(context.Background())), false, nil},
		"unknown enabled":                   {nil, backup(map[string]attr.Value{attrEnabled: types.BoolUnknown()}), false, nil},
		"unknown key":                       {nil, with("s3_secret_key", types.StringUnknown()), false, nil},
		"empty key":                         {nil, with("s3_access_key", str("")), false, []string{"s3_access_key"}},
		"placeholder key":                   {nil, with("s3_secret_key", str("<your-secret-key>")), false, []string{"s3_secret_key"}},
		"empty cleanup strategy":            {nil, with("cleanup_strategy", str("")), false, []string{"cleanup_strategy"}},
		"empty schedule":                    {nil, with("schedule", str("")), false, []string{"schedule"}},
		"empty region":                      {nil, with("s3_region", str("")), false, nil},
		"no schedule, strategy or region": {nil, backup(map[string]attr.Value{
			attrEnabled: on, "s3_bucket": str("h/b"), "s3_access_key": str("id"), "s3_secret_key": str("key"), attrResticPassword: str("p"),
		}), false, nil},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			spec := fullMariadbSpec()
			spec["backup"] = tt.stored

			kind := keepStoredKinds()["mariadb"]
			h := newKindServer(t, kind.typeName, kind.schema(), applicationClient(kind.res, "db", spec), kind.resource)
			prior := h.read("db")
			config := replaced(t, h.configurationOf(prior), map[string]tftypes.Value{"backup": terraformValue(t, tt.configured)})

			if tt.renamed {
				config = replaced(t, config, map[string]tftypes.Value{"name": tftypes.NewValue(tftypes.String, "other")})
			}

			if tt.stored == nil {
				prior = tftypes.NewValue(h.objectType, nil)
			}

			var got []string

			for _, diagnostic := range h.planUnchecked(prior, config, nil).Diagnostics {
				if diagnostic.Severity != tfprotov6.DiagnosticSeverityError {
					continue
				}

				step, _ := diagnostic.Attribute.LastStep().(tftypes.AttributeName)
				got = append(got, string(step))
			}

			slices.Sort(got)

			if !slices.Equal(got, tt.want) {
				t.Errorf("errors on %v, want %v", got, tt.want)
			}
		})
	}
}

// Roles without a name grant nothing, so leaving them out is no reason for an
// update.
func TestMariadbStoredEmptyRolesPlanNoChange(t *testing.T) {
	t.Parallel()

	for name, roles := range map[string]map[string]any{
		"empty block": {},
		"empty lists": {"admin": []any{}, "readonly": []any{}},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			spec := fullMariadbSpec()
			setKey(spec, "databases.app.roles", roles)

			kind := keepStoredKinds()["mariadb"]
			h := newKindServer(t, kind.typeName, kind.schema(), applicationClient(kind.res, "db", spec), kind.resource)
			state := h.read("db")
			config := leftOut(t, h.configurationOf(state), "databases.roles")

			if planned := h.plannedValue(state, config); !planned.Equal(state) {
				t.Errorf("the plan changes %v to %v", state, planned)
			}
		})
	}
}
