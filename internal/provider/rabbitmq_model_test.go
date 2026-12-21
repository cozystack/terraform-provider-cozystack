package provider

import (
	"context"
	"encoding/json"
	"maps"
	"reflect"
	"testing"

	"github.com/cozystack/cozystack/api/apps/v1alpha1/rabbitmq"
	"github.com/cozystack/terraform-provider-cozystack/internal/client"
	"github.com/hashicorp/terraform-plugin-framework-jsontypes/jsontypes"
	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/providerserver"
	rschema "github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-go/tfprotov6"
	"github.com/hashicorp/terraform-plugin-go/tftypes"
)

func fullRabbitmqModel() rabbitmqModel {
	usersType := types.ObjectType{AttrTypes: passwordUserObjectType()}
	vhostsType := types.ObjectType{AttrTypes: rolesEntryObjectType()}

	rolesObj := types.ObjectValueMust(rolesObjectType(), map[string]attr.Value{
		"admin":    types.ListValueMust(types.StringType, []attr.Value{types.StringValue("alice")}),
		"readonly": types.ListNull(types.StringType),
	})

	return rabbitmqModel{
		Name:            types.StringValue("queue"),
		Namespace:       types.StringValue("tenant-root"),
		Replicas:        types.Int64Value(3),
		Resources:       resourcesBlock(),
		ResourcesPreset: types.StringValue("s1.nano"),
		Size:            types.StringValue("10Gi"),
		StorageClass:    types.StringValue(""),
		External:        types.BoolValue(false),
		Version:         types.StringValue("v4.2"),
		Users: types.MapValueMust(usersType, map[string]attr.Value{
			"alice": types.ObjectValueMust(passwordUserObjectType(), map[string]attr.Value{"password": types.StringValue("p")}),
		}),
		Vhosts: types.MapValueMust(vhostsType, map[string]attr.Value{
			"main": types.ObjectValueMust(rolesEntryObjectType(), map[string]attr.Value{"roles": rolesObj}),
		}),

		SchedulingClass: types.StringValue("gpu-west"),

		TLS:      rabbitmqTLSBlock(types.BoolValue(true), types.BoolValue(false)),
		Affinity: jsontypes.NewNormalizedValue(rabbitmqAntiAffinity),
	}
}

func TestRabbitmqExpand_UsersAndVhosts(t *testing.T) {
	t.Parallel()

	model := fullRabbitmqModel()

	got, diags := model.expand(context.Background())
	if diags.HasError() {
		t.Fatalf("expand diagnostics: %v", diags)
	}
	if got.Spec[specResourcesPreset] != "s1.nano" {
		t.Errorf("resourcesPreset = %v, want s1.nano", got.Spec[specResourcesPreset])
	}

	users, _ := got.Spec["users"].(map[string]any)
	alice, _ := users["alice"].(map[string]any)
	if alice["password"] != "p" {
		t.Errorf("users.alice.password = %v, want p", alice["password"])
	}

	vhosts, _ := got.Spec["vhosts"].(map[string]any)
	main, _ := vhosts["main"].(map[string]any)
	roles, _ := main["roles"].(map[string]any)

	admin, ok := roles["admin"].([]any)
	if !ok || len(admin) != 1 || admin[0] != "alice" {
		t.Errorf("vhosts.main.roles.admin = %v, want [alice]", roles["admin"])
	}
}

func TestRabbitmqFlatten_RoundTrip(t *testing.T) {
	t.Parallel()

	app := &client.Application{
		Name:      "queue",
		Namespace: "tenant-root",
		Spec: map[string]any{
			"replicas":        int64(3),
			"resourcesPreset": "s1.nano",
			"size":            "10Gi",
			"storageClass":    "",
			"external":        false,
			"version":         "v4.1",
			"resources":       map[string]any{},
			"users":           map[string]any{"bob": map[string]any{"password": "x"}},
			"vhosts":          map[string]any{"v": map[string]any{"roles": map[string]any{"admin": []any{"bob"}}}},
		},
		Status: client.ApplicationStatus{Version: "2.0.0", Ready: true},
	}

	var model rabbitmqModel

	if diags := model.flatten(app); diags.HasError() {
		t.Fatalf("flatten diagnostics: %v", diags)
	}

	if model.Version.ValueString() != "v4.1" {
		t.Errorf("version = %q, want v4.1", model.Version.ValueString())
	}
	if model.ResourcesPreset.ValueString() != "s1.nano" {
		t.Errorf("resourcesPreset = %q, want s1.nano", model.ResourcesPreset.ValueString())
	}
	if _, ok := model.Vhosts.Elements()["v"]; !ok {
		t.Errorf("vhosts missing v")
	}
}

func TestRabbitmqExpand_ExplicitLegacyPreset(t *testing.T) {
	t.Parallel()

	model := fullRabbitmqModel()
	model.ResourcesPreset = types.StringValue("t1.nano")

	got, diags := model.expand(context.Background())
	if diags.HasError() {
		t.Fatalf("expand diagnostics: %v", diags)
	}
	if got.Spec[specResourcesPreset] != "t1.nano" {
		t.Errorf("resourcesPreset = %v, want t1.nano", got.Spec[specResourcesPreset])
	}
}

func TestRabbitmqFlatten_ExplicitLegacyPreset(t *testing.T) {
	t.Parallel()

	app := &client.Application{
		Name:      "queue",
		Namespace: "tenant-root",
		Spec: map[string]any{
			"replicas":        int64(3),
			"resourcesPreset": "t1.nano",
			"size":            "10Gi",
			"storageClass":    "",
			"external":        false,
			"version":         "v4.1",
			"resources":       map[string]any{},
			"users":           map[string]any{},
			"vhosts":          map[string]any{},
		},
		Status: client.ApplicationStatus{Version: "2.0.0", Ready: true},
	}

	var model rabbitmqModel

	if diags := model.flatten(app); diags.HasError() {
		t.Fatalf("flatten diagnostics: %v", diags)
	}

	if model.ResourcesPreset.ValueString() != "t1.nano" {
		t.Errorf("resourcesPreset = %q, want t1.nano", model.ResourcesPreset.ValueString())
	}
}

func TestRabbitmqExpandKeysMatchConfigSpec(t *testing.T) {
	t.Parallel()

	model := fullRabbitmqModel()

	got, diags := model.expand(context.Background())
	if diags.HasError() {
		t.Fatalf("expand diagnostics: %v", diags)
	}

	assertManagedKeys(t, got.Spec, client.RabbitMQResource())
	assertSpecCoverage(t, got.Spec, rabbitmq.ConfigSpec{})
}

func rabbitmqTLSBlock(enabled, disableNonTLSListeners types.Bool) types.Object {
	return types.ObjectValueMust(rabbitmqTLSObjectType(), map[string]attr.Value{
		attrEnabled: enabled, attrDisableNonTLSListeners: disableNonTLSListeners,
	})
}

func TestRabbitmqExpand_TLS(t *testing.T) {
	t.Parallel()

	for name, tt := range map[string]struct {
		block types.Object
		want  any
	}{
		"null block leaves the key out": {block: types.ObjectNull(rabbitmqTLSObjectType()), want: nil},
		"unset flags leave the key out": {block: rabbitmqTLSBlock(types.BoolNull(), types.BoolUnknown()), want: nil},
		"explicit false is written": {
			block: rabbitmqTLSBlock(types.BoolValue(false), types.BoolNull()),
			want:  map[string]any{attrEnabled: false},
		},
		"listeners flag alone": {
			block: rabbitmqTLSBlock(types.BoolNull(), types.BoolValue(false)),
			want:  map[string]any{specDisableNonTLSListeners: false},
		},
		"both flags": {
			block: rabbitmqTLSBlock(types.BoolValue(true), types.BoolValue(true)),
			want:  map[string]any{attrEnabled: true, specDisableNonTLSListeners: true},
		},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			model := fullRabbitmqModel()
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

// The server reads an untouched instance back as `tls: {}`, which has to stay
// null for a configuration without the block.
func TestRabbitmqFlatten_TLS(t *testing.T) {
	t.Parallel()

	for name, tt := range map[string]struct {
		spec map[string]any
		want types.Object
	}{
		"absent block is null": {spec: map[string]any{}, want: types.ObjectNull(rabbitmqTLSObjectType())},
		"empty block is null": {
			spec: map[string]any{specTLS: map[string]any{}},
			want: types.ObjectNull(rabbitmqTLSObjectType()),
		},
		"enabled alone": {
			spec: map[string]any{specTLS: map[string]any{attrEnabled: false}},
			want: rabbitmqTLSBlock(types.BoolValue(false), types.BoolNull()),
		},
		"listeners flag alone": {
			spec: map[string]any{specTLS: map[string]any{specDisableNonTLSListeners: false}},
			want: rabbitmqTLSBlock(types.BoolNull(), types.BoolValue(false)),
		},
		"both flags": {
			spec: map[string]any{specTLS: map[string]any{attrEnabled: true, specDisableNonTLSListeners: true}},
			want: rabbitmqTLSBlock(types.BoolValue(true), types.BoolValue(true)),
		},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			var model rabbitmqModel

			flattenSpec(t, &model, tt.spec)

			if !model.TLS.Equal(tt.want) {
				t.Errorf("tls = %v, want %v", model.TLS, tt.want)
			}
		})
	}
}

// rabbitmqRaw encodes a resource model as a value of the real schema type.
func rabbitmqRaw(ctx context.Context, t *testing.T, model *rabbitmqResourceModel) tftypes.Value {
	t.Helper()

	resourceSchema := rabbitmqSchema()

	state := tfsdk.State{Schema: resourceSchema, Raw: tftypes.NewValue(resourceSchema.Type().TerraformType(ctx), nil)}
	if diags := state.Set(ctx, model); diags.HasError() {
		t.Fatalf("encoding a rabbitmq value: %v", diags)
	}

	return state.Raw
}

func existingRabbitmq() rabbitmqResourceModel {
	model := rabbitmqResourceModel{rabbitmqModel: fullRabbitmqModel()}
	model.ID = types.StringValue("tenant-root/queue")
	model.Ready = types.BoolValue(true)
	model.ChartVersion = types.StringValue("1.0.0")
	model.UID = types.StringValue("uid")
	model.WaitForReady = types.BoolValue(false)
	model.WaitTimeout = types.StringValue("10m")

	return model
}

// rabbitmqConfig is the configuration of existingRabbitmq with replicas raised,
// so a plan against that state always carries a change.
func rabbitmqConfig() rabbitmqResourceModel {
	config := existingRabbitmq()
	config.ID, config.Ready = types.StringNull(), types.BoolNull()
	config.ChartVersion, config.UID = types.StringNull(), types.StringNull()
	config.Replicas = types.Int64Value(5)

	return config
}

// A block with neither flag would expand to nothing and read back as null, so
// the provider refuses it at plan time.
func TestRabbitmqTLSNeedsAFlag(t *testing.T) {
	t.Parallel()

	ctx := context.Background()

	for name, tt := range map[string]struct {
		block     types.Object
		wantError bool
	}{
		"no block":       {block: types.ObjectNull(rabbitmqTLSObjectType()), wantError: false},
		"empty block":    {block: rabbitmqTLSBlock(types.BoolNull(), types.BoolNull()), wantError: true},
		"enabled alone":  {block: rabbitmqTLSBlock(types.BoolValue(true), types.BoolNull()), wantError: false},
		"listeners only": {block: rabbitmqTLSBlock(types.BoolNull(), types.BoolValue(false)), wantError: false},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			config := rabbitmqConfig()
			config.TLS = tt.block

			if got := rabbitmqConfigErrors(ctx, t, config); got != tt.wantError {
				t.Errorf("rejected = %v, want %v", got, tt.wantError)
			}
		})
	}
}

// rabbitmqConfigErrors runs the provider's real ValidateResourceConfig and
// reports whether it refused the configuration.
func rabbitmqConfigErrors(ctx context.Context, t *testing.T, config rabbitmqResourceModel) bool {
	t.Helper()

	objectType := rabbitmqSchema().Type().TerraformType(ctx)

	value, err := tfprotov6.NewDynamicValue(objectType, rabbitmqRaw(ctx, t, &config))
	if err != nil {
		t.Fatalf("encoding the configuration: %v", err)
	}

	response, err := providerserver.NewProtocol6(New("test")())().ValidateResourceConfig(ctx,
		&tfprotov6.ValidateResourceConfigRequest{TypeName: "cozystack_rabbitmq", Config: &value})
	if err != nil {
		t.Fatalf("ValidateResourceConfig: %v", err)
	}

	for _, diagnostic := range response.Diagnostics {
		if diagnostic.Severity == tfprotov6.DiagnosticSeverityError {
			return true
		}
	}

	return false
}

// The check reads the configuration only and leaves unknown values alone.
func TestRabbitmqConfigRefusesWhatTheChartRefuses(t *testing.T) {
	t.Parallel()

	ctx := context.Background()

	on, off, null, unknown := types.BoolValue(true), types.BoolValue(false), types.BoolNull(), types.BoolUnknown()
	noUsers := types.MapNull(types.ObjectType{AttrTypes: passwordUserObjectType()})
	noVhosts := types.MapNull(types.ObjectType{AttrTypes: rolesEntryObjectType()})

	for name, tt := range map[string]struct {
		tls           types.Object
		users, vhosts bool
		usersUnknown  bool
		emptyMaps     bool
		wantError     bool
	}{
		"listeners closed with enabled unset":          {tls: rabbitmqTLSBlock(null, on), wantError: true},
		"listeners closed with enabled false":          {tls: rabbitmqTLSBlock(off, on), wantError: true},
		"listeners closed with users":                  {tls: rabbitmqTLSBlock(on, on), users: true, wantError: true},
		"listeners closed with vhosts":                 {tls: rabbitmqTLSBlock(on, on), vhosts: true, wantError: true},
		"enabled alone with users and vhosts":          {tls: rabbitmqTLSBlock(on, null), users: true, vhosts: true},
		"listeners closed with enabled and no users":   {tls: rabbitmqTLSBlock(on, on)},
		"listeners left open with users":               {tls: rabbitmqTLSBlock(on, off), users: true},
		"unknown listeners flag":                       {tls: rabbitmqTLSBlock(off, unknown), users: true},
		"unknown tls block":                            {tls: types.ObjectUnknown(rabbitmqTLSObjectType()), users: true},
		"unknown enabled":                              {tls: rabbitmqTLSBlock(unknown, on)},
		"unknown users":                                {tls: rabbitmqTLSBlock(on, on), usersUnknown: true},
		"listeners closed with empty users and vhosts": {tls: rabbitmqTLSBlock(on, on), emptyMaps: true},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			config := rabbitmqConfig()
			config.TLS = tt.tls

			if !tt.users {
				config.Users = noUsers
			}

			if tt.usersUnknown {
				config.Users = types.MapUnknown(types.ObjectType{AttrTypes: passwordUserObjectType()})
			}

			if !tt.vhosts {
				config.Vhosts = noVhosts
			}

			if tt.emptyMaps {
				config.Users = types.MapValueMust(types.ObjectType{AttrTypes: passwordUserObjectType()}, map[string]attr.Value{})
				config.Vhosts = types.MapValueMust(types.ObjectType{AttrTypes: rolesEntryObjectType()}, map[string]attr.Value{})
			}

			if got := rabbitmqConfigErrors(ctx, t, config); got != tt.wantError {
				t.Errorf("rejected = %v, want %v", got, tt.wantError)
			}
		})
	}
}

func TestRabbitmqResourceFlatten_CreateMatchesThePlan(t *testing.T) {
	t.Parallel()

	ctx := context.Background()

	for name, tls := range map[string]types.Object{
		"no tls block":   types.ObjectNull(rabbitmqTLSObjectType()),
		"enabled alone":  rabbitmqTLSBlock(types.BoolValue(true), types.BoolNull()),
		"listeners only": rabbitmqTLSBlock(types.BoolNull(), types.BoolValue(false)),
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			planned := rabbitmqConfig().rabbitmqModel
			planned.TLS = tls
			planned.ID, planned.Ready = types.StringUnknown(), types.BoolUnknown()
			planned.ChartVersion, planned.UID = types.StringUnknown(), types.StringUnknown()

			sent, diags := planned.expand(ctx)
			if diags.HasError() {
				t.Fatalf("expand diagnostics: %v", diags)
			}

			// Installation defaults that set both flags.
			stored := map[string]any{attrEnabled: true, specDisableNonTLSListeners: true}
			if requested, ok := sent.Spec[specTLS].(map[string]any); ok {
				maps.Copy(stored, requested)
			}

			sent.Spec[specTLS] = stored

			model := rabbitmqResourceModel{rabbitmqModel: planned}
			if diags := model.flatten(sent); diags.HasError() {
				t.Fatalf("flatten diagnostics: %v", diags)
			}

			want, got := reflect.ValueOf(planned), reflect.ValueOf(model.rabbitmqModel)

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

func TestRabbitmqResourceFlatten_CreateWithoutStoredTLS(t *testing.T) {
	t.Parallel()

	planned := rabbitmqConfig().rabbitmqModel
	planned.TLS = rabbitmqTLSBlock(types.BoolValue(true), types.BoolNull())
	planned.ID = types.StringUnknown()

	sent, diags := planned.expand(context.Background())
	if diags.HasError() {
		t.Fatalf("expand diagnostics: %v", diags)
	}

	delete(sent.Spec, specTLS)

	model := rabbitmqResourceModel{rabbitmqModel: planned}
	if diags := model.flatten(sent); diags.HasError() {
		t.Fatalf("flatten diagnostics: %v", diags)
	}

	if !model.TLS.IsNull() {
		t.Errorf("tls = %v for a create response without tls, want null", model.TLS)
	}
}

// Past create, a stored flag the configuration does not set is real state: the
// plan has to show the removal an update would make.
func TestRabbitmqResourceFlatten_RefreshReportsStoredTLS(t *testing.T) {
	t.Parallel()

	for name, id := range map[string]types.String{
		"refresh": types.StringValue("tenant-root/queue"),
		"import":  types.StringNull(),
	} {
		model := existingRabbitmq()
		model.ID = id
		model.TLS = types.ObjectNull(rabbitmqTLSObjectType())

		spec := map[string]any{specTLS: map[string]any{attrEnabled: true}}
		if diags := model.flatten(&client.Application{Name: "queue", Namespace: "tenant-root", Spec: spec}); diags.HasError() {
			t.Fatalf("%s: flatten diagnostics: %v", name, diags)
		}

		if want := rabbitmqTLSBlock(types.BoolValue(true), types.BoolNull()); !model.TLS.Equal(want) {
			t.Errorf("tls = %v on %s, want the stored %v", model.TLS, name, want)
		}
	}
}

// The model must fit both schemas: the data source shares flatten.
func TestRabbitmqModelFitsBothSchemas(t *testing.T) {
	t.Parallel()

	ctx := context.Background()

	model := existingRabbitmq()

	resourceState := tfsdk.State{Schema: rabbitmqSchema(), Raw: rabbitmqRaw(ctx, t, &model)}

	var decoded rabbitmqResourceModel
	if diags := resourceState.Get(ctx, &decoded); diags.HasError() {
		t.Fatalf("resource schema: %v", diags)
	}

	dataSourceSchema := rabbitmqDataSourceSchema()
	dataSourceState := tfsdk.State{
		Schema: dataSourceSchema,
		Raw:    tftypes.NewValue(dataSourceSchema.Type().TerraformType(ctx), nil),
	}

	if diags := dataSourceState.Set(ctx, &model.rabbitmqModel); diags.HasError() {
		t.Fatalf("data source schema: %v", diags)
	}

	var read rabbitmqModel
	if diags := dataSourceState.Get(ctx, &read); diags.HasError() {
		t.Fatalf("reading the data source state: %v", diags)
	}
}

// plannedRabbitmq runs the provider's real PlanResourceChange against prior and
// returns the planned model. Like Terraform core, it proposes the prior value
// for every computed top-level attribute the configuration leaves null.
func plannedRabbitmq(
	ctx context.Context,
	t *testing.T,
	prior rabbitmqResourceModel,
	config rabbitmqResourceModel,
) rabbitmqResourceModel {
	t.Helper()

	resourceSchema := rabbitmqSchema()
	objectType := resourceSchema.Type().TerraformType(ctx)

	priorRaw, configRaw := rabbitmqRaw(ctx, t, &prior), rabbitmqRaw(ctx, t, &config)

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

	encode := func(value tftypes.Value) *tfprotov6.DynamicValue {
		dynamic, err := tfprotov6.NewDynamicValue(objectType, value)
		if err != nil {
			t.Fatalf("encoding a dynamic value: %v", err)
		}

		return &dynamic
	}

	server := providerserver.NewProtocol6(New("test")())()

	response, err := server.PlanResourceChange(ctx, &tfprotov6.PlanResourceChangeRequest{
		TypeName:         "cozystack_rabbitmq",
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

	var model rabbitmqResourceModel
	if diags := (tfsdk.Plan{Schema: resourceSchema, Raw: planned}).Get(ctx, &model); diags.HasError() {
		t.Fatalf("reading the planned state: %v", diags)
	}

	return model
}

const rabbitmqAntiAffinity = `{"podAntiAffinity":{"requiredDuringSchedulingIgnoredDuringExecution":` +
	`[{"labelSelector":{"matchLabels":{"app.kubernetes.io/name":"queue"}},"topologyKey":"kubernetes.io/hostname"}]}}`

func TestRabbitmqExpand_Affinity(t *testing.T) {
	t.Parallel()

	var antiAffinity map[string]any
	if err := json.Unmarshal([]byte(rabbitmqAntiAffinity), &antiAffinity); err != nil {
		t.Fatalf("decoding the fixture: %v", err)
	}

	for name, tt := range map[string]struct {
		affinity jsontypes.Normalized
		want     any
	}{
		"null leaves the key out":    {affinity: jsontypes.NewNormalizedNull(), want: nil},
		"unknown leaves the key out": {affinity: jsontypes.NewNormalizedUnknown(), want: nil},
		"empty object is written":    {affinity: jsontypes.NewNormalizedValue("{}"), want: map[string]any{}},
		"rules are written":          {affinity: jsontypes.NewNormalizedValue(rabbitmqAntiAffinity), want: antiAffinity},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			model := fullRabbitmqModel()
			model.Affinity = tt.affinity

			got, present := expandSpec(t, &model)[specAffinity]
			if tt.want == nil {
				if present {
					t.Errorf("spec.affinity = %v, want the key left out", got)
				}

				return
			}

			if !reflect.DeepEqual(got, tt.want) {
				t.Errorf("spec.affinity = %v, want %v", got, tt.want)
			}
		})
	}
}

// A document that is not an object is refused while the plan is built, before
// a replacement destroys the instance, and again before the request for a value
// that was unknown at plan time.
func TestRabbitmq_AffinityMustBeAnObject(t *testing.T) {
	t.Parallel()

	for _, document := range []string{`["podAntiAffinity"]`, `null`, `"podAntiAffinity"`} {
		model := fullRabbitmqModel()
		model.Affinity = jsontypes.NewNormalizedValue(document)

		if _, diags := model.expand(context.Background()); !diags.HasError() {
			t.Errorf("affinity %s expanded without an error", document)
		}

		if diags := model.validateConfig(); !diags.HasError() {
			t.Errorf("affinity %s passed validateConfig", document)
		}
	}

	for name, affinity := range map[string]jsontypes.Normalized{
		"object":  jsontypes.NewNormalizedValue(`{"podAntiAffinity":{}}`),
		"unknown": jsontypes.NewNormalizedUnknown(),
		"unset":   jsontypes.NewNormalizedNull(),
	} {
		model := fullRabbitmqModel()
		model.Affinity = affinity

		if diags := model.validateConfig(); diags.HasError() {
			t.Errorf("validateConfig of a %s affinity = %v, want no error", name, diags)
		}
	}
}

func TestRabbitmqFlatten_Affinity(t *testing.T) {
	t.Parallel()

	var antiAffinity map[string]any
	if err := json.Unmarshal([]byte(rabbitmqAntiAffinity), &antiAffinity); err != nil {
		t.Fatalf("decoding the fixture: %v", err)
	}

	for name, tt := range map[string]struct {
		spec map[string]any
		want jsontypes.Normalized
	}{
		"absent key is null":          {spec: map[string]any{}, want: jsontypes.NewNormalizedNull()},
		"server default is read back": {spec: map[string]any{specAffinity: map[string]any{}}, want: jsontypes.NewNormalizedValue("{}")},
		"rules are read back as JSON": {spec: map[string]any{specAffinity: antiAffinity}, want: jsontypes.NewNormalizedValue(rabbitmqAntiAffinity)},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			var model rabbitmqModel

			flattenSpec(t, &model, tt.spec)

			if tt.want.IsNull() {
				if !model.Affinity.IsNull() {
					t.Errorf("affinity = %v, want null", model.Affinity)
				}

				return
			}

			equal, diags := tt.want.StringSemanticEquals(context.Background(), model.Affinity)
			if diags.HasError() || !equal {
				t.Errorf("affinity = %v, want %v (%v)", model.Affinity, tt.want, diags)
			}
		})
	}
}

func TestRabbitmqAffinityPlannedIntoSpec(t *testing.T) {
	t.Parallel()

	ctx := context.Background()

	existing := existingRabbitmq()
	existing.Affinity = jsontypes.NewNormalizedValue(rabbitmqAntiAffinity)

	config := rabbitmqConfig()
	config.Affinity = jsontypes.NewNormalizedNull()

	plan := plannedRabbitmq(ctx, t, existing, config)
	if !plan.Affinity.IsUnknown() {
		t.Fatalf("planned affinity = %v, want unknown", plan.Affinity)
	}

	app, diags := plan.expand(ctx)
	if diags.HasError() {
		t.Fatalf("expand diagnostics: %v", diags)
	}

	if got, present := app.Spec[specAffinity]; present {
		t.Errorf("spec.affinity = %v, want the key left out", got)
	}
}

func TestRabbitmqTLSIsNotComputed(t *testing.T) {
	t.Parallel()

	block, ok := rabbitmqSchema().Attributes[specTLS].(rschema.SingleNestedAttribute)
	if !ok {
		t.Fatalf("tls is not a single nested attribute")
	}

	if !block.IsOptional() || block.IsComputed() {
		t.Errorf("tls optional=%v computed=%v, want optional only", block.IsOptional(), block.IsComputed())
	}

	for name, attribute := range block.Attributes {
		if !attribute.IsOptional() || attribute.IsComputed() {
			t.Errorf("tls.%s optional=%v computed=%v, want optional only", name, attribute.IsOptional(), attribute.IsComputed())
		}
	}
}
