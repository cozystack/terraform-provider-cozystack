package provider

import (
	"context"
	"maps"
	"reflect"
	"slices"
	"testing"

	"github.com/cozystack/cozystack/api/apps/v1alpha1/mariadb"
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

func fullMariadbModel() mariadbModel {
	usersType := types.ObjectType{AttrTypes: mariadbUserObjectType()}

	return mariadbModel{
		Name:            types.StringValue("db"),
		Namespace:       types.StringValue("tenant-root"),
		Replicas:        types.Int64Value(2),
		Resources:       resourcesBlock(),
		ResourcesPreset: types.StringValue("t1.nano"),
		Size:            types.StringValue("10Gi"),
		StorageClass:    types.StringValue(""),
		External:        types.BoolValue(false),
		Version:         types.StringValue("v11.8"),
		Users: types.MapValueMust(usersType, map[string]attr.Value{
			"app": types.ObjectValueMust(mariadbUserObjectType(), map[string]attr.Value{
				"max_user_connections": types.Int64Value(10),
			}),
		}),
		Databases: types.MapNull(types.ObjectType{AttrTypes: rolesEntryObjectType()}),

		SchedulingClass: types.StringValue("gpu-west"),

		TLS: mariadbTLSBlock(types.StringValue("cert-manager"), types.BoolValue(true)),
	}
}

func TestMariadbExpand_Users(t *testing.T) {
	t.Parallel()

	model := fullMariadbModel()

	got, diags := model.expand(context.Background())
	if diags.HasError() {
		t.Fatalf("expand diagnostics: %v", diags)
	}

	users, _ := got.Spec["users"].(map[string]any)
	app, _ := users["app"].(map[string]any)
	if app["maxUserConnections"] != int64(10) {
		t.Errorf("users.app.maxUserConnections = %v, want 10", app["maxUserConnections"])
	}
}

// Map entries are outside the recursive ConfigSpec guard, so check a user
// explicitly to catch fields added to or removed from the API.
func TestMariadbExpandUserKeysMatchUserSpec(t *testing.T) {
	t.Parallel()

	model := fullMariadbModel()

	got, diags := model.expand(context.Background())
	if diags.HasError() {
		t.Fatalf("expand diagnostics: %v", diags)
	}

	assertSpecCoverage(t, nestedSpec(t, got.Spec, "users", "app"), mariadb.User{})
}

func TestMariadbFlatten_RoundTrip(t *testing.T) {
	t.Parallel()

	app := &client.Application{
		Name:      "db",
		Namespace: "tenant-root",
		Spec: map[string]any{
			"replicas":        int64(2),
			"resourcesPreset": "t1.nano",
			"size":            "10Gi",
			"storageClass":    "",
			"external":        false,
			"version":         "v10.11",
			"resources":       map[string]any{},
			"users":           map[string]any{"app": map[string]any{"maxUserConnections": int64(5)}},
			"databases":       map[string]any{"appdb": map[string]any{"roles": map[string]any{"admin": []any{"app"}}}},
		},
		Status: client.ApplicationStatus{Version: "1.0.0", Ready: true},
	}

	var model mariadbModel

	if diags := model.flatten(app); diags.HasError() {
		t.Fatalf("flatten diagnostics: %v", diags)
	}

	if model.Version.ValueString() != "v10.11" {
		t.Errorf("version = %q, want v10.11", model.Version.ValueString())
	}
	if _, ok := model.Databases.Elements()["appdb"]; !ok {
		t.Errorf("databases missing appdb")
	}
}

// TestMariadbExpandKeysMatchConfigSpec excludes the deprecated inline backup
// block.
func TestMariadbExpandKeysMatchConfigSpec(t *testing.T) {
	t.Parallel()

	model := fullMariadbModel()

	got, diags := model.expand(context.Background())
	if diags.HasError() {
		t.Fatalf("expand diagnostics: %v", diags)
	}

	assertManagedKeys(t, got.Spec, client.MariaDBResource())
	assertSpecCoverage(t, got.Spec, mariadb.ConfigSpec{}, "backup")
}

func mariadbTLSBlock(issuer types.String, required types.Bool) types.Object {
	return types.ObjectValueMust(mariadbTLSObjectType(), map[string]attr.Value{attrIssuer: issuer, attrRequired: required})
}

func TestMariadbExpand_TLS(t *testing.T) {
	t.Parallel()

	for name, tt := range map[string]struct {
		block types.Object
		want  any
	}{
		"null block leaves the key out":    {block: types.ObjectNull(mariadbTLSObjectType()), want: nil},
		"unknown block leaves the key out": {block: types.ObjectUnknown(mariadbTLSObjectType()), want: nil},
		"unset fields leave the key out": {
			block: mariadbTLSBlock(types.StringUnknown(), types.BoolNull()),
			want:  nil,
		},
		"explicit false is written": {
			block: mariadbTLSBlock(types.StringUnknown(), types.BoolValue(false)),
			want:  map[string]any{attrRequired: false},
		},
		"both fields": {
			block: mariadbTLSBlock(types.StringValue("cert-manager"), types.BoolValue(true)),
			want:  map[string]any{attrIssuer: "cert-manager", attrRequired: true},
		},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			model := fullMariadbModel()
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

func TestMariadbFlatten_TLS(t *testing.T) {
	t.Parallel()

	for name, tt := range map[string]struct {
		spec map[string]any
		want types.Object
	}{
		"absent block is null": {spec: map[string]any{}, want: types.ObjectNull(mariadbTLSObjectType())},
		"server default is read back": {
			spec: map[string]any{specTLS: map[string]any{attrIssuer: "operator"}},
			want: mariadbTLSBlock(types.StringValue("operator"), types.BoolNull()),
		},
		"explicit false is kept": {
			spec: map[string]any{specTLS: map[string]any{attrIssuer: "operator", attrRequired: false}},
			want: mariadbTLSBlock(types.StringValue("operator"), types.BoolValue(false)),
		},
		"stored values are read back": {
			spec: map[string]any{specTLS: map[string]any{attrIssuer: "cert-manager", attrRequired: true}},
			want: mariadbTLSBlock(types.StringValue("cert-manager"), types.BoolValue(true)),
		},
		"block without an issuer": {
			spec: map[string]any{specTLS: map[string]any{attrRequired: true}},
			want: mariadbTLSBlock(types.StringNull(), types.BoolValue(true)),
		},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			var model mariadbModel

			flattenSpec(t, &model, tt.spec)

			if !model.TLS.Equal(tt.want) {
				t.Errorf("tls = %v, want %v", model.TLS, tt.want)
			}
		})
	}
}

func TestMariadbTLSIssuerValidator(t *testing.T) {
	t.Parallel()

	ctx := context.Background()

	block, ok := mariadbSchema().Attributes[specTLS].(rschema.SingleNestedAttribute)
	if !ok {
		t.Fatalf("tls is not a single nested attribute")
	}

	attribute, ok := block.Attributes[attrIssuer].(rschema.StringAttribute)
	if !ok {
		t.Fatalf("tls.issuer is not a string attribute")
	}

	for value, wantError := range map[string]bool{
		"operator": false, "cert-manager": false, "certmanager": true, "Operator": true, "": true,
	} {
		failed := false

		for _, check := range attribute.Validators {
			response := &validator.StringResponse{}
			check.ValidateString(ctx, validator.StringRequest{
				Path:        path.Root(specTLS).AtName(attrIssuer),
				ConfigValue: types.StringValue(value),
			}, response)

			failed = failed || response.Diagnostics.HasError()
		}

		if failed != wantError {
			t.Errorf("tls.issuer %q rejected = %v, want %v", value, failed, wantError)
		}
	}
}

// mariadbRaw encodes a resource model as a value of the real schema type; a nil
// model encodes an absent object.
func mariadbRaw(ctx context.Context, t *testing.T, model *mariadbResourceModel) tftypes.Value {
	t.Helper()

	resourceSchema := mariadbSchema()

	state := tfsdk.State{Schema: resourceSchema, Raw: tftypes.NewValue(resourceSchema.Type().TerraformType(ctx), nil)}
	if model == nil {
		return state.Raw
	}

	if diags := state.Set(ctx, model); diags.HasError() {
		t.Fatalf("encoding a mariadb value: %v", diags)
	}

	return state.Raw
}

// plannedMariadb runs the provider's real PlanResourceChange against prior and
// returns the planned model. Like Terraform core, it proposes the prior value
// for every computed top-level attribute the configuration leaves null.
func plannedMariadb(
	ctx context.Context,
	t *testing.T,
	prior *mariadbResourceModel,
	config mariadbResourceModel,
) mariadbResourceModel {
	t.Helper()

	resourceSchema := mariadbSchema()
	objectType := resourceSchema.Type().TerraformType(ctx)

	priorRaw, configRaw := mariadbRaw(ctx, t, prior), mariadbRaw(ctx, t, &config)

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
		if prior != nil && value.IsNull() && resourceSchema.Attributes[name].IsComputed() {
			proposedValues[name] = priorValues[name]
		}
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
		TypeName:         "cozystack_mariadb",
		PriorState:       encode(priorRaw),
		ProposedNewState: encode(tftypes.NewValue(objectType, proposedValues)),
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

	var model mariadbResourceModel
	if diags := (tfsdk.Plan{Schema: resourceSchema, Raw: planned}).Get(ctx, &model); diags.HasError() {
		t.Fatalf("reading the planned state: %v", diags)
	}

	return model
}

func existingMariadb() mariadbResourceModel {
	model := mariadbResourceModel{mariadbModel: fullMariadbModel()}
	model.ID = types.StringValue("tenant-root/db")
	model.Ready = types.BoolValue(true)
	model.ChartVersion = types.StringValue("1.0.0")
	model.UID = types.StringValue("uid")
	model.WaitForReady = types.BoolValue(false)
	model.WaitTimeout = types.StringValue("10m")

	return model
}

func TestMariadbTLSPlannedIntoSpec(t *testing.T) {
	t.Parallel()

	ctx := context.Background()

	existing := existingMariadb()

	tests := []struct {
		name    string
		tls     types.Object
		planned types.Object
		want    any
	}{
		{
			name:    "unset block",
			tls:     types.ObjectNull(mariadbTLSObjectType()),
			planned: types.ObjectUnknown(mariadbTLSObjectType()),
			want:    nil,
		},
		{
			name:    "unset issuer",
			tls:     mariadbTLSBlock(types.StringNull(), types.BoolValue(true)),
			planned: mariadbTLSBlock(types.StringUnknown(), types.BoolValue(true)),
			want:    map[string]any{attrRequired: true},
		},
		{
			name:    "unset required",
			tls:     mariadbTLSBlock(types.StringValue("operator"), types.BoolNull()),
			planned: mariadbTLSBlock(types.StringValue("operator"), types.BoolUnknown()),
			want:    map[string]any{attrIssuer: "operator"},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			config := existing
			config.ID, config.Ready = types.StringNull(), types.BoolNull()
			config.ChartVersion, config.UID = types.StringNull(), types.StringNull()
			config.Replicas = types.Int64Value(3)
			config.TLS = tt.tls

			plan := plannedMariadb(ctx, t, &existing, config)
			if !plan.TLS.Equal(tt.planned) {
				t.Fatalf("planned tls = %v, want %v", plan.TLS, tt.planned)
			}

			app, diags := plan.expand(ctx)
			if diags.HasError() {
				t.Fatalf("expand diagnostics: %v", diags)
			}

			if got := app.Spec[specTLS]; !reflect.DeepEqual(got, tt.want) {
				t.Errorf("spec.tls = %v, want %v", got, tt.want)
			}
		})
	}
}

func mariadbUsers(limit types.Int64) types.Map {
	return types.MapValueMust(types.ObjectType{AttrTypes: mariadbUserObjectType()}, map[string]attr.Value{
		"app": types.ObjectValueMust(mariadbUserObjectType(), map[string]attr.Value{"max_user_connections": limit}),
	})
}

func TestMariadbUserConnectionsPlannedIntoSpec(t *testing.T) {
	t.Parallel()

	ctx := context.Background()

	withUsers := func(users types.Map) *mariadbResourceModel {
		model := existingMariadb()
		model.Users = users

		return &model
	}

	for name, tt := range map[string]struct {
		prior *mariadbResourceModel
		limit types.Int64
		want  int64
	}{
		"left out on create":              {limit: types.Int64Null(), want: 10},
		"explicit 0 on create":            {limit: types.Int64Value(0), want: 0},
		"left out over the old default 0": {prior: withUsers(mariadbUsers(types.Int64Value(0))), limit: types.Int64Null(), want: 10},
		"explicit 0 over a stored 0":      {prior: withUsers(mariadbUsers(types.Int64Value(0))), limit: types.Int64Value(0), want: 0},
		"explicit value":                  {prior: withUsers(mariadbUsers(types.Int64Value(0))), limit: types.Int64Value(25), want: 25},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			config := existingMariadb()
			config.ID, config.Ready = types.StringNull(), types.BoolNull()
			config.ChartVersion, config.UID = types.StringNull(), types.StringNull()
			config.Users = mariadbUsers(tt.limit)

			plan := plannedMariadb(ctx, t, tt.prior, config)
			if want := mariadbUsers(types.Int64Value(tt.want)); !plan.Users.Equal(want) {
				t.Errorf("planned users = %v, want %v", plan.Users, want)
			}

			app, diags := plan.expand(ctx)
			if diags.HasError() {
				t.Fatalf("expand diagnostics: %v", diags)
			}

			user := nestedSpec(t, app.Spec, "users", "app")
			if got := user["maxUserConnections"]; got != tt.want {
				t.Errorf("users.app.maxUserConnections = %v, want %d", got, tt.want)
			}
		})
	}
}

func TestMariadbFlatten_UserConnections(t *testing.T) {
	t.Parallel()

	for name, tt := range map[string]struct {
		user map[string]any
		want int64
	}{
		"absent key reads as the default": {user: map[string]any{}, want: 10},
		"null reads as the default":       {user: map[string]any{"maxUserConnections": nil}, want: 10},
		"stored 0 is kept":                {user: map[string]any{"maxUserConnections": int64(0)}, want: 0},
		"stored value is kept":            {user: map[string]any{"maxUserConnections": float64(25)}, want: 25},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			var model mariadbModel

			flattenSpec(t, &model, map[string]any{"users": map[string]any{"app": tt.user}})

			if want := mariadbUsers(types.Int64Value(tt.want)); !model.Users.Equal(want) {
				t.Errorf("users = %v, want %v", model.Users, want)
			}
		})
	}
}

func TestMariadbTLSIsOptionalAndComputed(t *testing.T) {
	t.Parallel()

	block, ok := mariadbSchema().Attributes[specTLS].(rschema.SingleNestedAttribute)
	if !ok {
		t.Fatalf("tls is not a single nested attribute")
	}

	if !block.IsOptional() || !block.IsComputed() {
		t.Errorf("tls optional=%v computed=%v, want optional and computed", block.IsOptional(), block.IsComputed())
	}

	names := slices.Sorted(maps.Keys(block.Attributes))
	if want := slices.Sorted(maps.Keys(mariadbTLSObjectType())); !slices.Equal(names, want) {
		t.Fatalf("tls attributes = %v, want %v", names, want)
	}

	for name, attribute := range block.Attributes {
		if !attribute.IsOptional() || !attribute.IsComputed() {
			t.Errorf("tls.%s optional=%v computed=%v, want optional and computed", name, attribute.IsOptional(), attribute.IsComputed())
		}
	}
}

func TestMariadbTLSRemovedPlansNoChange(t *testing.T) {
	t.Parallel()

	ctx := context.Background()

	existing := existingMariadb()
	existing.TLS = mariadbTLSBlock(types.StringValue("cert-manager"), types.BoolValue(true))

	config := existing
	config.ID, config.Ready = types.StringNull(), types.BoolNull()
	config.ChartVersion, config.UID = types.StringNull(), types.StringNull()
	config.TLS = types.ObjectNull(mariadbTLSObjectType())

	if plan := plannedMariadb(ctx, t, &existing, config); !plan.TLS.Equal(existing.TLS) {
		t.Errorf("planned tls = %v with nothing else changing, want the stored %v", plan.TLS, existing.TLS)
	}
}

func TestMariadbModelFitsDataSourceSchema(t *testing.T) {
	t.Parallel()

	ctx := context.Background()

	model := fullMariadbModel()

	schema := mariadbDataSourceSchema()
	state := tfsdk.State{Schema: schema, Raw: tftypes.NewValue(schema.Type().TerraformType(ctx), nil)}

	if diags := state.Set(ctx, &model); diags.HasError() {
		t.Fatalf("data source schema: %v", diags)
	}

	var read mariadbModel
	if diags := state.Get(ctx, &read); diags.HasError() {
		t.Fatalf("reading the data source state: %v", diags)
	}

	if !read.TLS.Equal(model.TLS) {
		t.Errorf("data source tls = %v, want %v", read.TLS, model.TLS)
	}
}
