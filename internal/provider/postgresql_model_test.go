package provider

import (
	"context"
	"maps"
	"reflect"
	"slices"
	"testing"

	"github.com/cozystack/cozystack/api/apps/v1alpha1/postgresql"
	"github.com/cozystack/terraform-provider-cozystack/internal/client"
	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/providerserver"
	rschema "github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-go/tfprotov6"
	"github.com/hashicorp/terraform-plugin-go/tftypes"
)

func fullPostgresqlModel() postgresqlModel {
	usersType := types.ObjectType{AttrTypes: pgUserObjectType()}

	return postgresqlModel{
		Name:            types.StringValue("pg"),
		Namespace:       types.StringValue("tenant-root"),
		Replicas:        types.Int64Value(2),
		Resources:       resourcesBlock(),
		ResourcesPreset: types.StringValue("t1.micro"),
		Size:            types.StringValue("10Gi"),
		StorageClass:    types.StringValue(""),
		External:        types.BoolValue(false),
		TLS:             pgTLSBlock(types.BoolValue(true), types.BoolValue(false)),
		Backup:          backupBlock(true, true),
		Version:         types.StringValue("v18"),
		Users: types.MapValueMust(usersType, map[string]attr.Value{
			"app": pgUser(types.BoolValue(true), types.BoolValue(true), types.BoolValue(false)),
		}),
		Databases: types.MapNull(types.ObjectType{AttrTypes: pgDatabaseObjectType()}),

		SchedulingClass: types.StringValue("gpu-west"),

		Flavor:               types.StringValue("postgis"),
		AllowCollationChange: types.BoolValue(true),
		Audit:                pgAuditBlock(types.BoolValue(true), types.StringValue("write, ddl")),
	}
}

func TestPostgresqlExpand_Users(t *testing.T) {
	t.Parallel()

	model := fullPostgresqlModel()

	got, diags := model.expand(context.Background())
	if diags.HasError() {
		t.Fatalf("expand diagnostics: %v", diags)
	}

	users, _ := got.Spec["users"].(map[string]any)
	app, _ := users["app"].(map[string]any)
	if app["replication"] != true {
		t.Errorf("users.app = %v, want {replication:true}", app)
	}
}

// Map entries are outside the recursive ConfigSpec guard, so check a user
// explicitly to catch fields added to or removed from the API.
func TestPostgresqlExpandUserKeysMatchUserSpec(t *testing.T) {
	t.Parallel()

	model := fullPostgresqlModel()

	got, diags := model.expand(context.Background())
	if diags.HasError() {
		t.Fatalf("expand diagnostics: %v", diags)
	}

	assertSpecCoverage(t, nestedSpec(t, got.Spec, "users", "app"), postgresql.User{})
}

func TestPostgresqlFlatten_RoundTrip(t *testing.T) {
	t.Parallel()

	app := &client.Application{
		Name:      "pg",
		Namespace: "tenant-root",
		Spec: map[string]any{
			"replicas":        int64(2),
			"resourcesPreset": "t1.micro",
			"size":            "10Gi",
			"storageClass":    "",
			"external":        false,
			"version":         "v16",
			"resources":       map[string]any{},
			"users":           map[string]any{"app": map[string]any{"replication": false}},
			"databases": map[string]any{
				"appdb": map[string]any{"extensions": []any{"postgis"}, "roles": map[string]any{"admin": []any{"app"}}},
			},
		},
		Status: client.ApplicationStatus{Version: "1.0.0", Ready: true},
	}

	var model postgresqlModel

	if diags := model.flatten(app); diags.HasError() {
		t.Fatalf("flatten diagnostics: %v", diags)
	}

	if model.Version.ValueString() != "v16" {
		t.Errorf("version = %q, want v16", model.Version.ValueString())
	}

	databases := model.Databases.Elements()
	if _, ok := databases["appdb"]; !ok {
		t.Errorf("databases missing appdb")
	}
}

// TestPostgresqlExpandKeysMatchConfigSpec guards backup.useSystemBucket and
// backup.enabled; the other backup fields stay unmanaged. The postgresql,
// quorum, bootstrap, and autoscaling blocks remain unmodelled.
func TestPostgresqlExpandKeysMatchConfigSpec(t *testing.T) {
	t.Parallel()

	model := fullPostgresqlModel()

	got, diags := model.expand(context.Background())
	if diags.HasError() {
		t.Fatalf("expand diagnostics: %v", diags)
	}

	assertManagedKeys(t, got.Spec, client.PostgresResource())
	assertSpecCoverage(t, got.Spec, postgresql.ConfigSpec{}, "postgresql", "quorum", "bootstrap", "autoscaling",
		"backup.destinationPath", "backup.endpointCA", "backup.endpointURL",
		"backup.retentionPolicy", "backup.s3AccessKey", "backup.s3CredentialsSecret",
		"backup.s3SecretKey", "backup.schedule",
	)
}

// postgresRaw encodes a resource model as a value of the real schema type; a
// nil model encodes an absent object.
func postgresRaw(ctx context.Context, t *testing.T, model *postgresqlResourceModel) tftypes.Value {
	t.Helper()

	resourceSchema := postgresSchema()

	state := tfsdk.State{Schema: resourceSchema, Raw: tftypes.NewValue(resourceSchema.Type().TerraformType(ctx), nil)}
	if model == nil {
		return state.Raw
	}

	if diags := state.Set(ctx, model); diags.HasError() {
		t.Fatalf("encoding a postgres value: %v", diags)
	}

	return state.Raw
}

// plannedPostgres runs the provider's real PlanResourceChange and returns the
// planned model. A nil prior plans a create. Like Terraform core, it proposes
// the prior value for every computed top-level attribute the configuration
// leaves null.
func plannedPostgres(
	ctx context.Context,
	t *testing.T,
	prior *postgresqlResourceModel,
	config postgresqlResourceModel,
) postgresqlResourceModel {
	t.Helper()

	resourceSchema := postgresSchema()
	objectType := resourceSchema.Type().TerraformType(ctx)

	priorRaw, configRaw := postgresRaw(ctx, t, prior), postgresRaw(ctx, t, &config)
	proposedRaw := configRaw

	if prior != nil {
		priorValues, configValues := map[string]tftypes.Value{}, map[string]tftypes.Value{}
		if err := priorRaw.As(&priorValues); err != nil {
			t.Fatalf("decoding the prior state: %v", err)
		}

		if err := configRaw.As(&configValues); err != nil {
			t.Fatalf("decoding the configuration: %v", err)
		}

		// As shares the decoded map with the value, so the proposal gets its own.
		proposedValues := make(map[string]tftypes.Value, len(configValues))

		for name, value := range configValues {
			proposedValues[name] = value
			if value.IsNull() && resourceSchema.Attributes[name].IsComputed() {
				proposedValues[name] = priorValues[name]
			}
		}

		proposedRaw = tftypes.NewValue(objectType, proposedValues)
	}

	encode := func(value tftypes.Value) *tfprotov6.DynamicValue {
		dynamic, err := tfprotov6.NewDynamicValue(objectType, value)
		if err != nil {
			t.Fatalf("encoding a dynamic value: %v", err)
		}

		return &dynamic
	}

	server := providerserver.NewProtocol6(New("test")())()

	response, err := server.PlanResourceChange(ctx, &tfprotov6.PlanResourceChangeRequest{
		TypeName:         "cozystack_postgres",
		PriorState:       encode(priorRaw),
		ProposedNewState: encode(proposedRaw),
		Config:           encode(configRaw),
	})
	if err != nil {
		t.Fatalf("PlanResourceChange: %v", err)
	}

	for _, diagnostic := range response.Diagnostics {
		if diagnostic.Severity == tfprotov6.DiagnosticSeverityError {
			t.Fatalf("PlanResourceChange: %s: %s", diagnostic.Summary, diagnostic.Detail)
		}
	}

	planned, err := response.PlannedState.Unmarshal(objectType)
	if err != nil {
		t.Fatalf("decoding the planned state: %v", err)
	}

	var model postgresqlResourceModel
	if diags := (tfsdk.Plan{Schema: resourceSchema, Raw: planned}).Get(ctx, &model); diags.HasError() {
		t.Fatalf("reading the planned state: %v", diags)
	}

	return model
}

func existingPostgres() postgresqlResourceModel {
	model := postgresqlResourceModel{postgresqlModel: fullPostgresqlModel()}
	model.ID = types.StringValue("tenant-root/pg")
	model.Ready = types.BoolValue(true)
	model.ChartVersion = types.StringValue("1.0.0")
	model.UID = types.StringValue("uid")
	model.Endpoints = types.ObjectNull(pgConnectionObjectType())
	model.WaitForReady = types.BoolValue(false)
	model.WaitTimeout = types.StringValue("10m")

	return model
}

// postgresConfig is the configuration of existingPostgres with replicas raised,
// so a plan against that state always carries a change.
func postgresConfig() postgresqlResourceModel {
	config := existingPostgres()
	config.ID = types.StringNull()
	config.Ready = types.BoolNull()
	config.ChartVersion = types.StringNull()
	config.UID = types.StringNull()
	config.Replicas = types.Int64Value(3)

	return config
}

func TestPostgresqlFlavorPlannedIntoSpec(t *testing.T) {
	t.Parallel()

	ctx := context.Background()

	existing := existingPostgres()
	existing.Flavor = types.StringValue("postgis")

	unread := existingPostgres()
	unread.Flavor = types.StringNull()

	tests := []struct {
		name    string
		prior   *postgresqlResourceModel
		flavor  types.String
		planned types.String
	}{
		{name: "unset on create is left to the server", flavor: types.StringNull(), planned: types.StringUnknown()},
		{
			name: "unset on update without a flavor in state is left to the server", prior: &unread,
			flavor: types.StringNull(), planned: types.StringUnknown(),
		},
		{
			name: "unset on update keeps the flavor in state", prior: &existing,
			flavor: types.StringNull(), planned: types.StringValue("postgis"),
		},
		{
			name: "explicit value wins over state", prior: &existing,
			flavor: types.StringValue("postgresql"), planned: types.StringValue("postgresql"),
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			config := postgresConfig()
			config.Flavor = tt.flavor

			plan := plannedPostgres(ctx, t, tt.prior, config)
			if !plan.Flavor.Equal(tt.planned) {
				t.Fatalf("planned flavor = %v, want %v", plan.Flavor, tt.planned)
			}

			app, diags := plan.expand(ctx)
			if diags.HasError() {
				t.Fatalf("expand diagnostics: %v", diags)
			}

			value, present := app.Spec[attrFlavor]

			switch {
			case tt.planned.IsUnknown() && present:
				t.Errorf("spec.flavor = %v, want the key left out", value)
			case !tt.planned.IsUnknown() && value != tt.planned.ValueString():
				t.Errorf("spec.flavor = %v, want %s", value, tt.planned.ValueString())
			}
		})
	}
}

func TestPostgresqlFlavorChangeReplaces(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name        string
		stored      types.String
		flavor      types.String
		wantReplace bool
		wantWire    any
	}{
		{
			name: "changed flavor replaces", stored: types.StringValue("postgresql"), flavor: types.StringValue("postgis"),
			wantReplace: true, wantWire: "postgis",
		},
		{
			name: "removed flavor keeps the stored one", stored: types.StringValue("postgresql"), flavor: types.StringNull(),
			wantWire: "postgresql",
		},
		{name: "unset flavor with none stored is not a replacement", stored: types.StringNull(), flavor: types.StringNull()},
		{
			name: "unknown flavor is not a replacement", stored: types.StringValue("postgresql"),
			flavor: types.StringUnknown(),
		},
		{
			name: "configured flavor with none stored is not a replacement", stored: types.StringNull(),
			flavor: types.StringValue("postgis"), wantWire: "postgis",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			ctx := context.Background()

			prior := existingPostgres()
			prior.Flavor = tt.stored

			config := postgresConfig()
			config.Flavor = tt.flavor

			plan, replace := planUpdateReplacing(t, "cozystack_postgres", postgresSchema(), &prior, &config)

			replaced := slices.ContainsFunc(replace, func(p *tftypes.AttributePath) bool {
				return p.Equal(tftypes.NewAttributePath().WithAttributeName(attrFlavor))
			})
			if replaced != tt.wantReplace {
				t.Errorf("flavor forces replacement = %v, want %v (paths %v)", replaced, tt.wantReplace, replace)
			}

			var planned postgresqlResourceModel
			if diags := plan.Get(ctx, &planned); diags.HasError() {
				t.Fatalf("plan.Get: %v", diags)
			}

			app, diags := planned.expand(ctx)
			if diags.HasError() {
				t.Fatalf("expand: %v", diags)
			}

			if got := app.Spec[attrFlavor]; got != tt.wantWire {
				t.Errorf("spec.flavor = %v, want %v", got, tt.wantWire)
			}
		})
	}
}

func TestPostgresqlFlavorValidator(t *testing.T) {
	t.Parallel()

	ctx := context.Background()

	attribute, ok := postgresSchema().Attributes[attrFlavor].(rschema.StringAttribute)
	if !ok {
		t.Fatalf("flavor is not a string attribute")
	}

	for value, wantError := range map[string]bool{
		"postgresql": false, "postgis": false, "PostGIS": true, "timescaledb": true, "": true,
	} {
		failed := false

		for _, check := range attribute.Validators {
			response := &validator.StringResponse{}
			check.ValidateString(ctx, validator.StringRequest{
				Path:        path.Root(attrFlavor),
				ConfigValue: types.StringValue(value),
			}, response)

			failed = failed || response.Diagnostics.HasError()
		}

		if failed != wantError {
			t.Errorf("flavor %q rejected = %v, want %v", value, failed, wantError)
		}
	}
}

func TestPostgresqlFlatten_Flavor(t *testing.T) {
	t.Parallel()

	for name, tt := range map[string]struct {
		spec map[string]any
		want types.String
	}{
		"absent key is null": {spec: map[string]any{}, want: types.StringNull()},
		"stored value kept":  {spec: map[string]any{"flavor": "postgis"}, want: types.StringValue("postgis")},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			var model postgresqlModel

			flattenSpec(t, &model, tt.spec)

			if !model.Flavor.Equal(tt.want) {
				t.Errorf("flavor = %v, want %v", model.Flavor, tt.want)
			}
		})
	}
}

func TestPostgresqlModelFitsBothSchemas(t *testing.T) {
	t.Parallel()

	ctx := context.Background()

	model := existingPostgres()

	resourceState := tfsdk.State{Schema: postgresSchema(), Raw: postgresRaw(ctx, t, &model)}

	var decoded postgresqlResourceModel
	if diags := resourceState.Get(ctx, &decoded); diags.HasError() {
		t.Fatalf("resource schema: %v", diags)
	}

	dataSourceSchema := postgresDataSourceSchema()
	dataSourceState := tfsdk.State{
		Schema: dataSourceSchema,
		Raw:    tftypes.NewValue(dataSourceSchema.Type().TerraformType(ctx), nil),
	}

	if diags := dataSourceState.Set(ctx, &model.postgresqlModel); diags.HasError() {
		t.Fatalf("data source schema: %v", diags)
	}
}

func TestPostgresqlAllowCollationChangePlannedIntoSpec(t *testing.T) {
	t.Parallel()

	ctx := context.Background()

	existing := existingPostgres()
	existing.AllowCollationChange = types.BoolValue(true)

	tests := []struct {
		name    string
		prior   *postgresqlResourceModel
		value   types.Bool
		planned types.Bool
	}{
		{name: "unset on create is left to the server", value: types.BoolNull(), planned: types.BoolUnknown()},
		{name: "unset on update is left to the server", prior: &existing, value: types.BoolNull(), planned: types.BoolUnknown()},
		{name: "explicit value is sent", prior: &existing, value: types.BoolValue(false), planned: types.BoolValue(false)},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			config := postgresConfig()
			config.AllowCollationChange = tt.value

			plan := plannedPostgres(ctx, t, tt.prior, config)
			if !plan.AllowCollationChange.Equal(tt.planned) {
				t.Fatalf("planned allow_collation_change = %v, want %v", plan.AllowCollationChange, tt.planned)
			}

			app, diags := plan.expand(ctx)
			if diags.HasError() {
				t.Fatalf("expand diagnostics: %v", diags)
			}

			value, present := app.Spec[specAllowCollationChange]

			switch {
			case tt.planned.IsUnknown() && present:
				t.Errorf("spec.allowCollationChange = %v, want the key left out", value)
			case !tt.planned.IsUnknown() && value != tt.planned.ValueBool():
				t.Errorf("spec.allowCollationChange = %v, want %v", value, tt.planned.ValueBool())
			}
		})
	}
}

func TestPostgresqlFlatten_AllowCollationChange(t *testing.T) {
	t.Parallel()

	for name, tt := range map[string]struct {
		spec map[string]any
		want types.Bool
	}{
		"absent key is null": {spec: map[string]any{}, want: types.BoolNull()},
		"stored false kept":  {spec: map[string]any{specAllowCollationChange: false}, want: types.BoolValue(false)},
		"stored true kept":   {spec: map[string]any{specAllowCollationChange: true}, want: types.BoolValue(true)},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			var model postgresqlModel

			flattenSpec(t, &model, tt.spec)

			if !model.AllowCollationChange.Equal(tt.want) {
				t.Errorf("allow_collation_change = %v, want %v", model.AllowCollationChange, tt.want)
			}
		})
	}
}

func pgAuditBlock(enabled types.Bool, log types.String) types.Object {
	return types.ObjectValueMust(pgAuditObjectType(), map[string]attr.Value{attrEnabled: enabled, attrLog: log})
}

func TestPostgresqlExpand_Audit(t *testing.T) {
	t.Parallel()

	for name, tt := range map[string]struct {
		block types.Object
		want  any
	}{
		"null block leaves the key out":    {block: types.ObjectNull(pgAuditObjectType()), want: nil},
		"unknown block leaves the key out": {block: types.ObjectUnknown(pgAuditObjectType()), want: nil},
		"unset fields leave the key out": {
			block: pgAuditBlock(types.BoolUnknown(), types.StringNull()),
			want:  nil,
		},
		"set fields are written": {
			block: pgAuditBlock(types.BoolValue(true), types.StringValue("all, -misc")),
			want:  map[string]any{attrEnabled: true, attrLog: "all, -misc"},
		},
		"explicit false is written alone": {
			block: pgAuditBlock(types.BoolValue(false), types.StringUnknown()),
			want:  map[string]any{attrEnabled: false},
		},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			model := fullPostgresqlModel()
			model.Audit = tt.block

			got := expandSpec(t, &model)[attrAudit]
			if tt.want == nil {
				if got != nil {
					t.Errorf("spec.audit = %v, want the key left out", got)
				}

				return
			}

			if !reflect.DeepEqual(got, tt.want) {
				t.Errorf("spec.audit = %v, want %v", got, tt.want)
			}
		})
	}
}

func TestPostgresqlFlatten_Audit(t *testing.T) {
	t.Parallel()

	for name, tt := range map[string]struct {
		spec map[string]any
		want types.Object
	}{
		"absent block is null": {spec: map[string]any{}, want: types.ObjectNull(pgAuditObjectType())},
		"server defaults are read back": {
			spec: map[string]any{attrAudit: map[string]any{attrEnabled: false, attrLog: "write, ddl, role"}},
			want: pgAuditBlock(types.BoolValue(false), types.StringValue("write, ddl, role")),
		},
		"absent fields are null": {
			spec: map[string]any{attrAudit: map[string]any{attrEnabled: true}},
			want: pgAuditBlock(types.BoolValue(true), types.StringNull()),
		},
		"empty log is kept": {
			spec: map[string]any{attrAudit: map[string]any{attrEnabled: true, attrLog: ""}},
			want: pgAuditBlock(types.BoolValue(true), types.StringValue("")),
		},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			var model postgresqlModel

			flattenSpec(t, &model, tt.spec)

			if !model.Audit.Equal(tt.want) {
				t.Errorf("audit = %v, want %v", model.Audit, tt.want)
			}
		})
	}
}

func TestPostgresqlAuditPlannedIntoSpec(t *testing.T) {
	t.Parallel()

	ctx := context.Background()

	existing := existingPostgres()
	existing.Audit = pgAuditBlock(types.BoolValue(true), types.StringValue("ddl"))

	tests := []struct {
		name    string
		audit   types.Object
		planned types.Object
		want    any
	}{
		{
			name:    "unset block",
			audit:   types.ObjectNull(pgAuditObjectType()),
			planned: types.ObjectUnknown(pgAuditObjectType()),
			want:    nil,
		},
		{
			name:    "unset log",
			audit:   pgAuditBlock(types.BoolValue(true), types.StringNull()),
			planned: pgAuditBlock(types.BoolValue(true), types.StringUnknown()),
			want:    map[string]any{attrEnabled: true},
		},
		{
			name:    "unset enabled",
			audit:   pgAuditBlock(types.BoolNull(), types.StringValue("ddl")),
			planned: pgAuditBlock(types.BoolUnknown(), types.StringValue("ddl")),
			want:    map[string]any{attrLog: "ddl"},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			config := postgresConfig()
			config.Audit = tt.audit

			plan := plannedPostgres(ctx, t, &existing, config)
			if !plan.Audit.Equal(tt.planned) {
				t.Fatalf("planned audit = %v, want %v", plan.Audit, tt.planned)
			}

			app, diags := plan.expand(ctx)
			if diags.HasError() {
				t.Fatalf("expand diagnostics: %v", diags)
			}

			if got := app.Spec[attrAudit]; !reflect.DeepEqual(got, tt.want) {
				t.Errorf("spec.audit = %v, want %v", got, tt.want)
			}
		})
	}
}

// The pattern is the API's.
func TestPostgresqlAuditLogValidator(t *testing.T) {
	t.Parallel()

	ctx := context.Background()

	audit, ok := postgresSchema().Attributes[attrAudit].(rschema.SingleNestedAttribute)
	if !ok {
		t.Fatalf("audit is not a single nested attribute")
	}

	attribute, ok := audit.Attributes[attrLog].(rschema.StringAttribute)
	if !ok {
		t.Fatalf("audit.log is not a string attribute")
	}

	for value, wantError := range map[string]bool{
		"write, ddl, role": false, "all, -misc": false, " read ": false, "misc_set,none": false, "": false,
		"-misc": false, "ddl, misc_set": false,
		"WRITE": true, "write, ddl, roles": true, "all;": true, "misc set": true, "write,": true,
		"read": false, "none,read": false, "write": false, "none,write": false, "function": false, "none,function": false,
		"role": false, "none,role": false, "ddl": false, "none,ddl": false, "misc_set": false, "none,misc_set": false,
		"misc": false, "none,misc": false, "all": false, "none,all": false, "none": false, "none,none": false,
		"\tread": false, "  read": false, "read  ,write": false, "read,  write": false, "read,write  ": false, "read\t,write": false,
		"read,\twrite": false, "read,write\t": false, "read,write,ddl": false,
		"--read": true, "read,--write": true, "read write": true, ",read": true,
	} {
		failed := false

		for _, check := range attribute.Validators {
			response := &validator.StringResponse{}
			check.ValidateString(ctx, validator.StringRequest{
				Path:        path.Root(attrAudit).AtName(attrLog),
				ConfigValue: types.StringValue(value),
			}, response)

			failed = failed || response.Diagnostics.HasError()
		}

		if failed != wantError {
			t.Errorf("audit.log %q rejected = %v, want %v", value, failed, wantError)
		}
	}
}

func pgTLSBlock(enabled, required types.Bool) types.Object {
	return types.ObjectValueMust(pgTLSObjectType(), map[string]attr.Value{attrEnabled: enabled, attrRequired: required})
}

func TestPostgresqlExpand_TLS(t *testing.T) {
	t.Parallel()

	for name, tt := range map[string]struct {
		block types.Object
		want  any
	}{
		"null block leaves the key out": {block: types.ObjectNull(pgTLSObjectType()), want: nil},
		"unset flags leave the key out": {block: pgTLSBlock(types.BoolNull(), types.BoolUnknown()), want: nil},
		"required alone": {
			block: pgTLSBlock(types.BoolNull(), types.BoolValue(false)),
			want:  map[string]any{attrRequired: false},
		},
		"both flags": {
			block: pgTLSBlock(types.BoolValue(true), types.BoolValue(true)),
			want:  map[string]any{attrEnabled: true, attrRequired: true},
		},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			model := fullPostgresqlModel()
			model.TLS = tt.block

			got := expandSpec(t, &model)[specTLS]
			if tt.want == nil {
				if got != nil {
					t.Errorf("spec.tls = %v, want the key left out", got)
				}

				return
			}

			if !reflect.DeepEqual(got, tt.want) {
				t.Errorf("spec.tls = %v, want %v", got, tt.want)
			}
		})
	}
}

func TestPostgresqlFlatten_TLS(t *testing.T) {
	t.Parallel()

	for name, tt := range map[string]struct {
		spec map[string]any
		want types.Object
	}{
		"absent block is null": {spec: map[string]any{}, want: types.ObjectNull(pgTLSObjectType())},
		"empty block is null":  {spec: map[string]any{specTLS: map[string]any{}}, want: types.ObjectNull(pgTLSObjectType())},
		"required alone": {
			spec: map[string]any{specTLS: map[string]any{attrRequired: false}},
			want: pgTLSBlock(types.BoolNull(), types.BoolValue(false)),
		},
		"both flags": {
			spec: map[string]any{specTLS: map[string]any{attrEnabled: true, attrRequired: true}},
			want: pgTLSBlock(types.BoolValue(true), types.BoolValue(true)),
		},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			var model postgresqlModel

			flattenSpec(t, &model, tt.spec)

			if !model.TLS.Equal(tt.want) {
				t.Errorf("tls = %v, want %v", model.TLS, tt.want)
			}
		})
	}
}

func TestPostgresqlResourceFlatten_CreateMatchesThePlan(t *testing.T) {
	t.Parallel()

	ctx := context.Background()

	for name, tls := range map[string]types.Object{
		"no tls block":   types.ObjectNull(pgTLSObjectType()),
		"enabled alone":  pgTLSBlock(types.BoolValue(true), types.BoolNull()),
		"required alone": pgTLSBlock(types.BoolNull(), types.BoolValue(false)),
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			planned := postgresConfig().postgresqlModel
			planned.TLS = tls
			planned.ID, planned.Ready = types.StringUnknown(), types.BoolUnknown()
			planned.ChartVersion, planned.UID = types.StringUnknown(), types.StringUnknown()
			planned.Endpoints = types.ObjectUnknown(pgConnectionObjectType())

			sent, diags := planned.expand(ctx)
			if diags.HasError() {
				t.Fatalf("expand diagnostics: %v", diags)
			}

			// Installation defaults that set both flags.
			stored := map[string]any{attrEnabled: true, attrRequired: true}
			if requested, ok := sent.Spec[specTLS].(map[string]any); ok {
				maps.Copy(stored, requested)
			}
			sent.Spec[specTLS] = stored

			model := postgresqlResourceModel{postgresqlModel: planned}
			if diags := model.flatten(sent); diags.HasError() {
				t.Fatalf("flatten diagnostics: %v", diags)
			}

			want, got := reflect.ValueOf(planned), reflect.ValueOf(model.postgresqlModel)

			for i := range want.NumField() {
				plannedValue, _ := want.Field(i).Interface().(attr.Value)
				appliedValue, _ := got.Field(i).Interface().(attr.Value)

				if !plannedValue.IsUnknown() && !plannedValue.Equal(appliedValue) {
					t.Errorf("%s = %v after create, want the planned %v",
						want.Type().Field(i).Tag.Get("tfsdk"), appliedValue, plannedValue)
				}
			}
		})
	}
}

func TestPostgresqlResourceFlatten_RefreshReportsStoredTLS(t *testing.T) {
	t.Parallel()

	model := existingPostgres()
	model.TLS = types.ObjectNull(pgTLSObjectType())

	spec := map[string]any{specTLS: map[string]any{attrRequired: true}}
	if diags := model.flatten(&client.Application{Name: "pg", Namespace: "tenant-root", Spec: spec}); diags.HasError() {
		t.Fatalf("flatten diagnostics: %v", diags)
	}

	if want := pgTLSBlock(types.BoolNull(), types.BoolValue(true)); !model.TLS.Equal(want) {
		t.Errorf("tls = %v on refresh, want the stored %v", model.TLS, want)
	}
}

func TestPostgresqlTLSNeedsAFlag(t *testing.T) {
	t.Parallel()

	ctx := context.Background()
	server := providerserver.NewProtocol6(New("test")())()
	objectType := postgresSchema().Type().TerraformType(ctx)

	for name, tt := range map[string]struct {
		block     types.Object
		wantError bool
	}{
		"no block":       {block: types.ObjectNull(pgTLSObjectType()), wantError: false},
		"empty block":    {block: pgTLSBlock(types.BoolNull(), types.BoolNull()), wantError: true},
		"enabled alone":  {block: pgTLSBlock(types.BoolValue(false), types.BoolNull()), wantError: false},
		"required alone": {block: pgTLSBlock(types.BoolNull(), types.BoolValue(true)), wantError: false},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			config := postgresConfig()
			config.TLS = tt.block

			value, err := tfprotov6.NewDynamicValue(objectType, postgresRaw(ctx, t, &config))
			if err != nil {
				t.Fatalf("encoding the configuration: %v", err)
			}

			response, err := server.ValidateResourceConfig(ctx, &tfprotov6.ValidateResourceConfigRequest{
				TypeName: "cozystack_postgres",
				Config:   &value,
			})
			if err != nil {
				t.Fatalf("ValidateResourceConfig: %v", err)
			}

			failed := false
			for _, diagnostic := range response.Diagnostics {
				failed = failed || diagnostic.Severity == tfprotov6.DiagnosticSeverityError
			}

			if failed != tt.wantError {
				t.Errorf("rejected = %v, want %v (%v)", failed, tt.wantError, response.Diagnostics)
			}
		})
	}
}

func pgUser(replication, bypassRLS, createRole types.Bool) attr.Value {
	return types.ObjectValueMust(pgUserObjectType(), map[string]attr.Value{
		"replication": replication, attrBypassRLS: bypassRLS, attrCreateRole: createRole,
	})
}

func TestPostgresqlUsers_RoleAttributes(t *testing.T) {
	t.Parallel()

	for name, tt := range map[string]struct {
		user attr.Value
		spec map[string]any
	}{
		"unset": {
			user: pgUser(types.BoolValue(false), types.BoolNull(), types.BoolNull()),
			spec: map[string]any{"replication": false},
		},
		"set": {
			user: pgUser(types.BoolValue(false), types.BoolValue(true), types.BoolValue(false)),
			spec: map[string]any{"replication": false, specBypassRLS: true, specCreateRole: false},
		},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			model := fullPostgresqlModel()
			model.Users = types.MapValueMust(types.ObjectType{AttrTypes: pgUserObjectType()}, map[string]attr.Value{"app": tt.user})

			if got := nestedSpec(t, expandSpec(t, &model), "users", "app"); !reflect.DeepEqual(got, tt.spec) {
				t.Errorf("spec.users.app = %v, want %v", got, tt.spec)
			}

			var flattened postgresqlModel

			flattenSpec(t, &flattened, map[string]any{"users": map[string]any{"app": tt.spec}})

			if got := flattened.Users.Elements()["app"]; !tt.user.Equal(got) {
				t.Errorf("users.app = %v, want %v", got, tt.user)
			}
		})
	}
}

func TestPostgresqlTLSFlagsArePlainOptional(t *testing.T) {
	t.Parallel()

	block, ok := postgresSchema().Attributes[specTLS].(rschema.SingleNestedAttribute)
	if !ok {
		t.Fatalf("tls is not a single nested attribute")
	}

	for _, name := range []string{attrEnabled, attrRequired} {
		flag, ok := block.Attributes[name].(rschema.BoolAttribute)
		if !ok || !flag.Optional || flag.Computed || flag.Default != nil || len(flag.PlanModifiers) != 0 {
			t.Errorf("tls.%s = %#v, want plain optional", name, block.Attributes[name])
		}
	}
}

func TestPostgresqlUserRoleFlagsArePlainOptional(t *testing.T) {
	t.Parallel()

	users, ok := postgresSchema().Attributes["users"].(rschema.MapNestedAttribute)
	if !ok {
		t.Fatalf("users is not a map nested attribute")
	}

	for _, name := range []string{attrBypassRLS, attrCreateRole} {
		flag, ok := users.NestedObject.Attributes[name].(rschema.BoolAttribute)
		if !ok || !flag.Optional || flag.Computed || flag.Default != nil || len(flag.PlanModifiers) != 0 {
			t.Errorf("users.%s = %#v, want plain optional", name, users.NestedObject.Attributes[name])
		}
	}
}
