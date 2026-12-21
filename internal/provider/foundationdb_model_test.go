package provider

import (
	"context"
	"testing"

	"github.com/cozystack/cozystack/api/apps/v1alpha1/foundationdb"
	"github.com/cozystack/terraform-provider-cozystack/internal/client"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/providerserver"
	rschema "github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-go/tfprotov6"
	"github.com/hashicorp/terraform-plugin-go/tftypes"
)

func fullFoundationDBModel() foundationdbModel {
	return foundationdbModel{
		Name:                  types.StringValue("fdb"),
		Namespace:             types.StringValue("tenant-root"),
		Storage:               fdbStorageDefault(),
		Resources:             resourcesBlock(),
		ResourcesPreset:       types.StringValue("c1.small"),
		CustomParameters:      types.ListNull(types.StringType),
		ImageType:             types.StringValue("unified"),
		AutomaticReplacements: types.BoolValue(true),
		Version:               types.StringValue("v7.4"),

		SchedulingClass: types.StringValue("gpu-west"),
	}
}

func TestFoundationDBExpand_Storage(t *testing.T) {
	t.Parallel()

	model := fullFoundationDBModel()

	got, diags := model.expand(context.Background())
	if diags.HasError() {
		t.Fatalf("expand diagnostics: %v", diags)
	}

	storage, _ := got.Spec["storage"].(map[string]any)
	if storage["size"] != "16Gi" {
		t.Errorf("storage.size = %v, want 16Gi", storage["size"])
	}

	if got.Spec["imageType"] != "unified" {
		t.Errorf("imageType = %v, want unified", got.Spec["imageType"])
	}
}

func TestFoundationDBFlatten_RoundTrip(t *testing.T) {
	t.Parallel()

	app := &client.Application{
		Name:      "fdb",
		Namespace: "tenant-root",
		Spec: map[string]any{
			"storage":               map[string]any{"size": "32Gi", "storageClass": "fast"},
			"resources":             map[string]any{},
			"resourcesPreset":       "c1.medium",
			"customParameters":      []any{"knob_disable_posix_kernel_aio=1"},
			"imageType":             "split",
			"automaticReplacements": false,
		},
		Status: client.ApplicationStatus{Version: "1.0.0", Ready: true},
	}

	var model foundationdbModel

	if diags := model.flatten(app); diags.HasError() {
		t.Fatalf("flatten diagnostics: %v", diags)
	}

	if model.ImageType.ValueString() != "split" {
		t.Errorf("image_type = %q, want split", model.ImageType.ValueString())
	}

	storage := model.Storage.Attributes()
	if storage["size"].(types.String).ValueString() != "32Gi" {
		t.Errorf("storage.size = %v, want 32Gi", storage["size"])
	}

	if len(model.CustomParameters.Elements()) != 1 {
		t.Errorf("custom_parameters = %v, want one element", model.CustomParameters.Elements())
	}
}

func TestFoundationDBExpandKeysMatchConfigSpec(t *testing.T) {
	t.Parallel()

	model := fullFoundationDBModel()

	got, diags := model.expand(context.Background())
	if diags.HasError() {
		t.Fatalf("expand diagnostics: %v", diags)
	}

	assertManagedKeys(t, got.Spec, client.FoundationDBResource())
	assertSpecCoverage(t, got.Spec, foundationdb.ConfigSpec{},
		"cluster", "backup", "monitoring", "securityContext",
	)
}

func TestFoundationDBFlatten_Version(t *testing.T) {
	t.Parallel()

	for name, tt := range map[string]struct {
		spec map[string]any
		want types.String
	}{
		"absent key is null": {spec: map[string]any{}, want: types.StringNull()},
		"stored value kept":  {spec: map[string]any{"version": "v7.4"}, want: types.StringValue("v7.4")},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			var model foundationdbModel

			flattenSpec(t, &model, tt.spec)

			if !model.Version.Equal(tt.want) {
				t.Errorf("version = %v, want %v", model.Version, tt.want)
			}
		})
	}
}

// fdbResourceRaw encodes a resource model as a value of the real schema type;
// a nil model encodes an absent object.
func fdbResourceRaw(ctx context.Context, t *testing.T, model *foundationdbResourceModel) tftypes.Value {
	t.Helper()

	resourceSchema := foundationdbSchema()

	state := tfsdk.State{Schema: resourceSchema, Raw: tftypes.NewValue(resourceSchema.Type().TerraformType(ctx), nil)}
	if model == nil {
		return state.Raw
	}

	if diags := state.Set(ctx, model); diags.HasError() {
		t.Fatalf("encoding a foundationdb value: %v", diags)
	}

	return state.Raw
}

// plannedFoundationDBSpec runs the provider's real PlanResourceChange, so the
// framework itself decides whether an unconfigured version becomes unknown,
// and returns the spec the planned model would send. A nil prior plans a
// create; preset stands for any other configured change.
func plannedFoundationDBSpec(
	ctx context.Context,
	t *testing.T,
	prior *foundationdbResourceModel,
	configVersion types.String,
	preset string,
) map[string]any {
	t.Helper()

	config := foundationdbResourceModel{foundationdbModel: fullFoundationDBModel()}
	config.ResourcesPreset = types.StringValue(preset)
	config.Version = configVersion
	config.WaitForReady = types.BoolValue(false)
	config.WaitTimeout = types.StringValue("10m")

	// Terraform core proposes the prior value for a computed attribute whose
	// configuration is null.
	proposed := config
	if prior != nil {
		proposed.ID, proposed.Ready, proposed.ChartVersion, proposed.UID = prior.ID, prior.Ready, prior.ChartVersion, prior.UID

		if configVersion.IsNull() {
			proposed.Version = prior.Version
		}
	}

	objectType := foundationdbSchema().Type().TerraformType(ctx)

	encode := func(model *foundationdbResourceModel) *tfprotov6.DynamicValue {
		value, err := tfprotov6.NewDynamicValue(objectType, fdbResourceRaw(ctx, t, model))
		if err != nil {
			t.Fatalf("encoding a dynamic value: %v", err)
		}

		return &value
	}

	server := providerserver.NewProtocol6(New("test")())()

	response, err := server.PlanResourceChange(ctx, &tfprotov6.PlanResourceChangeRequest{
		TypeName:         "cozystack_foundationdb",
		PriorState:       encode(prior),
		ProposedNewState: encode(&proposed),
		Config:           encode(&config),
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

	var model foundationdbResourceModel
	if diags := (tfsdk.Plan{Schema: foundationdbSchema(), Raw: planned}).Get(ctx, &model); diags.HasError() {
		t.Fatalf("reading the planned state: %v", diags)
	}

	app, diags := model.expand(ctx)
	if diags.HasError() {
		t.Fatalf("expand diagnostics: %v", diags)
	}

	return app.Spec
}

// The server default v7.3 is below v7.4, and the operator refuses a downgrade.
// An unconfigured version must carry the version in state, even when another
// attribute changes in the same apply.
func TestFoundationDBVersionPlannedIntoSpec(t *testing.T) {
	t.Parallel()

	ctx := context.Background()

	existing := foundationdbResourceModel{foundationdbModel: fullFoundationDBModel()}
	existing.ID = types.StringValue("tenant-root/fdb")
	existing.Ready = types.BoolValue(true)
	existing.ChartVersion = types.StringValue("1.0.0")
	existing.UID = types.StringValue("uid")
	existing.Version = types.StringValue("v7.4")
	existing.WaitForReady = types.BoolValue(false)
	existing.WaitTimeout = types.StringValue("10m")

	tests := []struct {
		name    string
		prior   *foundationdbResourceModel
		version types.String
		want    any
	}{
		{name: "unset on create is left to the server", prior: nil, version: types.StringNull(), want: nil},
		{name: "unset on update keeps the version in state", prior: &existing, version: types.StringNull(), want: "v7.4"},
		{name: "explicit value wins over state", prior: &existing, version: types.StringValue("v7.3"), want: "v7.3"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			spec := plannedFoundationDBSpec(ctx, t, tt.prior, tt.version, "c1.medium")

			value, present := spec[attrVersion]

			switch {
			case tt.want == nil && present:
				t.Errorf("spec.version = %v, want the key left out", value)
			case tt.want != nil && value != tt.want:
				t.Errorf("spec.version = %v, want %v", value, tt.want)
			}
		})
	}
}

func TestFoundationDBVersionValidator(t *testing.T) {
	t.Parallel()

	ctx := context.Background()

	attribute, ok := foundationdbSchema().Attributes[attrVersion].(rschema.StringAttribute)
	if !ok {
		t.Fatalf("version is not a string attribute")
	}

	for value, wantError := range map[string]bool{"v7.4": false, "v7.3": false, "7.4": true, "v7.1": true} {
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
