package provider

import (
	"context"
	"maps"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/cozystack/cozystack/api/apps/v1alpha1/openbao"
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

func fullOpenbaoModel() openbaoModel {
	return openbaoModel{
		Name:            types.StringValue("vault"),
		Namespace:       types.StringValue("tenant-root"),
		Replicas:        types.Int64Value(1),
		Size:            types.StringValue("10Gi"),
		StorageClass:    types.StringValue(""),
		External:        types.BoolValue(false),
		UI:              types.BoolValue(true),
		ResourcesPreset: types.StringValue("t1.small"),
		Resources:       resourcesBlock(),
		Seal: openbaoSeal(openbaoSealFields{
			Type: types.StringValue("static"), SecretName: types.StringValue("seal-2"), KeyID: types.StringValue("k2"),
			PreviousSecretName: types.StringValue("seal-1"), PreviousKeyID: types.StringValue("k1"),
			AllowMigration: types.BoolValue(false),
		}),

		SchedulingClass: types.StringValue("gpu-west"),
	}
}

func TestOpenbaoExpand_CoreFields(t *testing.T) {
	t.Parallel()

	model := fullOpenbaoModel()

	got, diags := model.expand(context.Background())
	if diags.HasError() {
		t.Fatalf("expand diagnostics: %v", diags)
	}

	if got.Spec["ui"] != true {
		t.Errorf("spec.ui = %v, want true", got.Spec["ui"])
	}
	if got.Spec["replicas"] != int64(1) {
		t.Errorf("spec.replicas = %v, want 1", got.Spec["replicas"])
	}
}

func TestOpenbaoFlatten_RoundTrip(t *testing.T) {
	t.Parallel()

	app := &client.Application{
		Name:      "vault",
		Namespace: "tenant-root",
		Spec: map[string]any{
			"replicas":        int64(1),
			"size":            "10Gi",
			"storageClass":    "",
			"external":        false,
			"ui":              false,
			"resourcesPreset": "t1.small",
			"resources":       map[string]any{},
		},
		Status: client.ApplicationStatus{Version: "2.0.0", Ready: true},
	}

	var model openbaoModel

	if diags := model.flatten(app); diags.HasError() {
		t.Fatalf("flatten diagnostics: %v", diags)
	}

	if model.UI.ValueBool() {
		t.Errorf("ui = true, want false")
	}
	if model.ID.ValueString() != "tenant-root/vault" {
		t.Errorf("id = %q, want tenant-root/vault", model.ID.ValueString())
	}
}

func TestOpenbaoExpandKeysMatchConfigSpec(t *testing.T) {
	t.Parallel()

	model := fullOpenbaoModel()

	got, diags := model.expand(context.Background())
	if diags.HasError() {
		t.Fatalf("expand diagnostics: %v", diags)
	}

	assertManagedKeys(t, got.Spec, client.OpenBaoResource())
	assertSpecCoverage(t, got.Spec, openbao.ConfigSpec{})
}

type openbaoSealFields struct {
	Type, SecretName, KeyID, PreviousSecretName, PreviousKeyID types.String
	AllowMigration                                             types.Bool
}

// openbaoSeal builds a seal block; a field left zero is null.
func openbaoSeal(fields openbaoSealFields) types.Object {
	return types.ObjectValueMust(openbaoSealObjectType(), map[string]attr.Value{
		"type": fields.Type, "secret_name": fields.SecretName, "key_id": fields.KeyID,
		"previous_secret_name": fields.PreviousSecretName, "previous_key_id": fields.PreviousKeyID,
		"allow_migration": fields.AllowMigration,
	})
}

func TestOpenbaoExpand_Seal(t *testing.T) {
	t.Parallel()

	tests := map[string]struct {
		seal types.Object
		want any
	}{
		"null block":    {seal: types.ObjectNull(openbaoSealObjectType())},
		"unknown block": {seal: types.ObjectUnknown(openbaoSealObjectType())},
		"unknown fields": {seal: types.ObjectValueMust(openbaoSealObjectType(), map[string]attr.Value{
			"type": types.StringUnknown(), "secret_name": types.StringUnknown(), "key_id": types.StringUnknown(),
			"previous_secret_name": types.StringUnknown(), "previous_key_id": types.StringUnknown(),
			"allow_migration": types.BoolUnknown(),
		})},
		"type only": {
			seal: openbaoSeal(openbaoSealFields{Type: types.StringValue("shamir")}),
			want: map[string]any{"type": "shamir"},
		},
		"every field": {
			seal: openbaoSeal(openbaoSealFields{
				Type: types.StringValue("static"), SecretName: types.StringValue("seal-2"), KeyID: types.StringValue("k2"),
				PreviousSecretName: types.StringValue("seal-1"), PreviousKeyID: types.StringValue("k1"),
				AllowMigration: types.BoolValue(false),
			}),
			want: map[string]any{
				"type": "static", "secretName": "seal-2", "keyId": "k2",
				"previousSecretName": "seal-1", "previousKeyId": "k1", "allowMigration": false,
			},
		},
		"empty strings": {
			seal: openbaoSeal(openbaoSealFields{SecretName: types.StringValue(""), KeyID: types.StringValue("")}),
			want: map[string]any{"secretName": "", "keyId": ""},
		},
	}

	for name, tt := range tests {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			model := fullOpenbaoModel()
			model.Seal = tt.seal

			got, diags := model.expand(context.Background())
			if diags.HasError() {
				t.Fatalf("expand diagnostics: %v", diags)
			}

			value, ok := got.Spec["seal"]
			if ok != (tt.want != nil) || (ok && !reflect.DeepEqual(value, tt.want)) {
				t.Errorf("seal = %#v (present %v), want %#v", value, ok, tt.want)
			}
		})
	}
}

// The API defaults every seal field and returns the block on every read.
func TestOpenbaoFlatten_Seal(t *testing.T) {
	t.Parallel()

	tests := map[string]struct {
		spec map[string]any
		want types.Object
	}{
		"absent": {spec: map[string]any{}, want: types.ObjectNull(openbaoSealObjectType())},
		"server defaults": {
			spec: map[string]any{"seal": map[string]any{
				"type": "shamir", "secretName": "", "keyId": "", "previousSecretName": "", "previousKeyId": "",
				"allowMigration": false,
			}},
			want: openbaoSeal(openbaoSealFields{
				Type: types.StringValue("shamir"), SecretName: types.StringValue(""), KeyID: types.StringValue(""),
				PreviousSecretName: types.StringValue(""), PreviousKeyID: types.StringValue(""),
				AllowMigration: types.BoolValue(false),
			}),
		},
		"static with a previous key": {
			spec: map[string]any{"seal": map[string]any{
				"type": "static", "secretName": "seal-2", "keyId": "k2", "previousSecretName": "seal-1",
				"previousKeyId": "k1", "allowMigration": true,
			}},
			want: openbaoSeal(openbaoSealFields{
				Type: types.StringValue("static"), SecretName: types.StringValue("seal-2"), KeyID: types.StringValue("k2"),
				PreviousSecretName: types.StringValue("seal-1"), PreviousKeyID: types.StringValue("k1"),
				AllowMigration: types.BoolValue(true),
			}),
		},
		"partial block": {
			spec: map[string]any{"seal": map[string]any{"type": "shamir"}},
			want: openbaoSeal(openbaoSealFields{Type: types.StringValue("shamir")}),
		},
	}

	for name, tt := range tests {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			var model openbaoModel

			if diags := model.flatten(&client.Application{Spec: tt.spec}); diags.HasError() {
				t.Fatalf("flatten diagnostics: %v", diags)
			}

			if !model.Seal.Equal(tt.want) {
				t.Errorf("seal = %v, want %v", model.Seal, tt.want)
			}
		})
	}
}

func TestOpenbaoSchema_Seal(t *testing.T) {
	t.Parallel()

	ctx := context.Background()

	block, ok := openbaoSchema().Attributes["seal"].(rschema.SingleNestedAttribute)
	if !ok {
		t.Fatalf("seal is %T, want a single nested attribute", openbaoSchema().Attributes["seal"])
	}

	if !block.Optional || !block.Computed || block.Default != nil {
		t.Errorf("seal must be optional and computed with no default")
	}

	names := slices.Sorted(maps.Keys(block.Attributes))
	if want := slices.Sorted(maps.Keys(openbaoSealObjectType())); !slices.Equal(names, want) {
		t.Errorf("seal attributes = %v, want %v", names, want)
	}

	long := strings.Repeat("a", 52)

	accepts := map[string]map[string]bool{
		"type":                 {"shamir": true, "static": true, "transit": false, "": false},
		"secret_name":          {"": true, "seal-key": true, long: true, long + "a": false, "Seal": false, "-seal": false, "a.b": false, "a": true, "0s": true, "ab": true, "s0": true, "a-0b": true, "a1b": true, " s": false, ".s": false, "s ": false, "sA": false, "s-": false, "s.": false, "s_": false, "_s": false, "aBc": false, "a b": false, "a_b": false, "z9": true, "9z": true, "az9a": true, "1z91": true, "A": false, "zAy": false, "Z": false, "bZ": false, "1Zy": false},
		"previous_secret_name": {"": true, "seal-key": true, long: true, long + "a": false, "Seal": false, "-seal": false, "a.b": false, "a": true, "0s": true, "ab": true, "s0": true, "a-0b": true, "a1b": true, " s": false, ".s": false, "s ": false, "sA": false, "s-": false, "s.": false, "s_": false, "_s": false, "aBc": false, "a b": false, "a_b": false, "z9": true, "9z": true, "az9a": true, "1z91": true, "A": false, "zAy": false, "Z": false, "bZ": false, "1Zy": false},
		"key_id":               {"": true, "key-1.a_b": true, "-k": false, "k.": false, "K1": false, "k": true, "0k": true, "ab": true, "k0": true, "a-0.1_b": true, "a1b": true, " k": false, ".k": false, "k ": false, "kA": false, "k-": false, "k_": false, "_k": false, "aBc": false, "a b": false, "z9": true, "9z": true, "az9a": true, "1z91": true, "zz": true, "99": true, "0a": true, "A": false, "zAy": false, "Z": false, "bZ": false, "1Zy": false},
		"previous_key_id":      {"": true, "key-1.a_b": true, "-k": false, "k.": false, "K1": false, "k": true, "0k": true, "ab": true, "k0": true, "a-0.1_b": true, "a1b": true, " k": false, ".k": false, "k ": false, "kA": false, "k-": false, "k_": false, "_k": false, "aBc": false, "a b": false, "z9": true, "9z": true, "az9a": true, "1z91": true, "zz": true, "99": true, "0a": true, "A": false, "zAy": false, "Z": false, "bZ": false, "1Zy": false},
	}

	for name, attribute := range block.Attributes {
		switch typed := attribute.(type) {
		case rschema.StringAttribute:
			if !typed.Optional || !typed.Computed || typed.Default != nil || len(typed.PlanModifiers) != 0 {
				t.Errorf("seal.%s must be optional and computed with no default or modifier", name)
			}

			for value, valid := range accepts[name] {
				var resp validator.StringResponse

				for _, check := range typed.Validators {
					check.ValidateString(ctx, validator.StringRequest{
						Path: path.Root("seal").AtName(name), ConfigValue: types.StringValue(value),
					}, &resp)
				}

				if resp.Diagnostics.HasError() == valid {
					t.Errorf("seal.%s = %q: accepted %v, want %v", name, value, !resp.Diagnostics.HasError(), valid)
				}
			}
		case rschema.BoolAttribute:
			if !typed.Optional || !typed.Computed || typed.Default != nil || len(typed.PlanModifiers) != 0 {
				t.Errorf("seal.%s must be optional and computed with no default or modifier", name)
			}
		default:
			t.Errorf("seal.%s is %T", name, attribute)
		}
	}

	if got := len(accepts); got != len(block.Attributes)-1 {
		t.Errorf("validator cases cover %d string attributes, want %d", got, len(block.Attributes)-1)
	}
}

func TestOpenbaoModelFitsBothSchemas(t *testing.T) {
	t.Parallel()

	ctx := context.Background()
	model := fullOpenbaoModel()

	dataSource := openbaoDataSourceSchema()
	dataSourceState := tfsdk.State{Schema: dataSource, Raw: tftypes.NewValue(dataSource.Type().TerraformType(ctx), nil)}

	if diags := dataSourceState.Set(ctx, &model); diags.HasError() {
		t.Fatalf("data source state.Set: %v", diags)
	}

	resource := openbaoSchema()
	resourceState := tfsdk.State{Schema: resource, Raw: tftypes.NewValue(resource.Type().TerraformType(ctx), nil)}

	if diags := resourceState.Set(ctx, &openbaoResourceModel{openbaoModel: model}); diags.HasError() {
		t.Fatalf("resource state.Set: %v", diags)
	}
}

// openbaoPlan plans cozystack_openbao through the provider's protocol server,
// the path a real plan takes, after building the proposed new state the way
// Terraform core does: the configuration, with every computed attribute it
// leaves null taken from prior state. A nil prior plans a create.
func openbaoPlan(t *testing.T, prior *openbaoResourceModel, config openbaoResourceModel) openbaoResourceModel {
	t.Helper()

	ctx := context.Background()
	schema := openbaoSchema()
	objectType := schema.Type().TerraformType(ctx)

	raw := func(model *openbaoResourceModel) tftypes.Value {
		state := tfsdk.State{Schema: schema, Raw: tftypes.NewValue(objectType, nil)}
		if model != nil {
			if diags := state.Set(ctx, model); diags.HasError() {
				t.Fatalf("state.Set: %v", diags)
			}
		}

		return state.Raw
	}

	priorRaw, configRaw := raw(prior), raw(&config)

	computed := func(at *tftypes.AttributePath) bool {
		attribute, schemaErr := schema.AttributeAtTerraformPath(ctx, at)

		return schemaErr == nil && attribute.IsComputed()
	}

	proposedRaw, err := tftypes.Transform(configRaw, func(at *tftypes.AttributePath, value tftypes.Value) (tftypes.Value, error) {
		if !value.IsNull() || priorRaw.IsNull() || !computed(at) {
			return value, nil
		}

		if stored, _, walkErr := tftypes.WalkAttributePath(priorRaw, at); walkErr == nil {
			if storedValue, ok := stored.(tftypes.Value); ok {
				return storedValue, nil
			}
		}

		return value, nil
	})
	if err != nil {
		t.Fatalf("proposed new state: %v", err)
	}

	dynamic := func(value tftypes.Value) *tfprotov6.DynamicValue {
		encoded, encodeErr := tfprotov6.NewDynamicValue(objectType, value)
		if encodeErr != nil {
			t.Fatalf("encode: %v", encodeErr)
		}

		return &encoded
	}

	server, err := providerserver.NewProtocol6WithError(New("test")())()
	if err != nil {
		t.Fatalf("provider server: %v", err)
	}

	resp, err := server.PlanResourceChange(ctx, &tfprotov6.PlanResourceChangeRequest{
		TypeName:         "cozystack_openbao",
		PriorState:       dynamic(priorRaw),
		ProposedNewState: dynamic(proposedRaw),
		Config:           dynamic(configRaw),
	})
	if err != nil {
		t.Fatalf("plan: %v", err)
	}

	for _, diagnostic := range resp.Diagnostics {
		if diagnostic.Severity == tfprotov6.DiagnosticSeverityError {
			t.Fatalf("plan: %s: %s", diagnostic.Summary, diagnostic.Detail)
		}
	}

	planned, err := resp.PlannedState.Unmarshal(objectType)
	if err != nil {
		t.Fatalf("decode plan: %v", err)
	}

	var model openbaoResourceModel
	if diags := (tfsdk.Plan{Schema: schema, Raw: planned}).Get(ctx, &model); diags.HasError() {
		t.Fatalf("plan.Get: %v", diags)
	}

	return model
}

func storedOpenbao() openbaoResourceModel {
	stored := openbaoResourceModel{
		openbaoModel: fullOpenbaoModel(),
		WaitForReady: types.BoolValue(false),
		WaitTimeout:  types.StringValue("10m"),
	}
	stored.ID = types.StringValue("tenant-root/vault")
	stored.Ready = types.BoolValue(true)
	stored.ChartVersion = types.StringValue("1.0.0")
	stored.UID = types.StringValue("uid")

	return stored
}

// openbaoConfigOf is the configuration that produced stored: the read-only
// attributes are null in a configuration.
func openbaoConfigOf(stored openbaoResourceModel) openbaoResourceModel {
	config := stored
	config.ID, config.Ready, config.ChartVersion, config.UID = types.StringNull(), types.BoolNull(), types.StringNull(), types.StringNull()

	return config
}

func TestOpenbaoSeal_PlannedUpdateKeepsTheKeyInUse(t *testing.T) {
	t.Parallel()

	stored := storedOpenbao()
	stored.Seal = openbaoSeal(openbaoSealFields{
		Type: types.StringValue("static"), SecretName: types.StringValue("seal-2"), KeyID: types.StringValue("k2"),
		PreviousSecretName: types.StringValue("seal-1"), PreviousKeyID: types.StringValue("k1"),
		AllowMigration: types.BoolValue(true),
	})

	kept := map[string]any{
		"type": "static", "secretName": "seal-2", "keyId": "k2", "previousSecretName": "seal-1", "previousKeyId": "k1",
	}

	config := openbaoConfigOf(stored)
	config.Seal = types.ObjectNull(openbaoSealObjectType())

	if planned := openbaoPlan(t, &stored, config); !planned.Seal.Equal(stored.Seal) {
		t.Errorf("seal planned %v with nothing else changing, want the stored %v", planned.Seal, stored.Seal)
	}

	tests := map[string]struct {
		seal types.Object
		want map[string]any
	}{
		"block left out": {seal: types.ObjectNull(openbaoSealObjectType()), want: kept},
		"key fields left out": {
			seal: openbaoSeal(openbaoSealFields{AllowMigration: types.BoolValue(true)}),
			want: map[string]any{
				"type": "static", "secretName": "seal-2", "keyId": "k2", "previousSecretName": "seal-1",
				"previousKeyId": "k1", "allowMigration": true,
			},
		},
		"configured values win": {
			seal: openbaoSeal(openbaoSealFields{
				Type: types.StringValue("static"), SecretName: types.StringValue("seal-3"), KeyID: types.StringValue("k3"),
			}),
			want: map[string]any{
				"type": "static", "secretName": "seal-3", "keyId": "k3", "previousSecretName": "seal-1",
				"previousKeyId": "k1",
			},
		},
		"previous key removed": {
			seal: openbaoSeal(openbaoSealFields{
				PreviousSecretName: types.StringValue(""), PreviousKeyID: types.StringValue(""),
			}),
			want: map[string]any{
				"type": "static", "secretName": "seal-2", "keyId": "k2", "previousSecretName": "", "previousKeyId": "",
			},
		},
	}

	for name, tt := range tests {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			config := openbaoConfigOf(stored)
			config.Size = types.StringValue("20Gi")
			config.Seal = tt.seal

			planned := openbaoPlan(t, &stored, config)

			migration := planned.Seal.Attributes()["allow_migration"]
			configured, _ := tt.seal.Attributes()["allow_migration"].(types.Bool)

			if configured.IsNull() != migration.IsUnknown() {
				t.Errorf("allow_migration planned %v for a configured %v, want unknown exactly when unset", migration, configured)
			}

			app, diags := planned.expand(context.Background())
			if diags.HasError() {
				t.Fatalf("expand diagnostics: %v", diags)
			}

			if got := app.Spec["seal"]; !reflect.DeepEqual(got, tt.want) {
				t.Errorf("seal on the wire = %#v, want %#v", got, tt.want)
			}
		})
	}
}

func TestOpenbaoSeal_PlannedUpdateKeepsConfiguredUnknowns(t *testing.T) {
	t.Parallel()

	stored := storedOpenbao()

	unknownKey := openbaoSeal(openbaoSealFields{
		Type: types.StringValue("static"), SecretName: types.StringValue("seal-2"), KeyID: types.StringUnknown(),
	})

	tests := map[string]struct {
		seal  types.Object
		check func(attr.Value) bool
	}{
		"unknown key_id": {
			seal: unknownKey,
			check: openbaoSeal(openbaoSealFields{
				Type: types.StringValue("static"), SecretName: types.StringValue("seal-2"), KeyID: types.StringUnknown(),
				PreviousSecretName: types.StringValue("seal-1"), PreviousKeyID: types.StringValue("k1"),
				AllowMigration: types.BoolUnknown(),
			}).Equal,
		},
		"unknown block": {
			seal:  types.ObjectUnknown(openbaoSealObjectType()),
			check: func(planned attr.Value) bool { return planned.IsUnknown() },
		},
	}

	for name, tt := range tests {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			config := openbaoConfigOf(stored)
			config.Seal = tt.seal

			if planned := openbaoPlan(t, &stored, config); !tt.check(planned.Seal) {
				t.Errorf("seal planned %v, want the configured unknown kept", planned.Seal)
			}
		})
	}
}

func TestOpenbaoSeal_PlannedUpdateLeavesStoredNullsUnknown(t *testing.T) {
	t.Parallel()

	stored := storedOpenbao()
	stored.Seal = openbaoSeal(openbaoSealFields{Type: types.StringValue("shamir")})

	config := openbaoConfigOf(stored)
	config.Size = types.StringValue("20Gi")
	config.Seal = types.ObjectNull(openbaoSealObjectType())

	planned := openbaoPlan(t, &stored, config)

	if keyID := planned.Seal.Attributes()["key_id"]; !keyID.IsUnknown() {
		t.Errorf("key_id planned %v with nothing stored, want unknown", keyID)
	}

	app, diags := planned.expand(context.Background())
	if diags.HasError() {
		t.Fatalf("expand diagnostics: %v", diags)
	}

	if got, want := app.Spec["seal"], (map[string]any{"type": "shamir"}); !reflect.DeepEqual(got, want) {
		t.Errorf("seal on the wire = %#v, want %#v", got, want)
	}
}

func TestOpenbaoSeal_PlannedCreateLeavesTheBlockOut(t *testing.T) {
	t.Parallel()

	config := openbaoResourceModel{openbaoModel: fullOpenbaoModel()}
	config.Seal = types.ObjectNull(openbaoSealObjectType())

	planned := openbaoPlan(t, nil, config)

	app, diags := planned.expand(context.Background())
	if diags.HasError() {
		t.Fatalf("expand diagnostics: %v", diags)
	}

	if got, ok := app.Spec["seal"]; ok {
		t.Errorf("seal on a create = %#v, want the key left out", got)
	}
}
