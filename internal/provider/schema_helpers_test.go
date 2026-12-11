package provider

import (
	"context"
	"slices"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-go/tftypes"
)

// storageClassReplaceExempt lists the storage class attributes this guard does
// not cover, by resource type and dotted attribute path. An entry belongs here
// only for a class upstream deliberately keeps mutable.
var storageClassReplaceExempt = map[string]bool{}

// TestStorageClassRequiresReplace checks that every storage_class attribute,
// nested ones included, plans a replacement when a configured value changes. A
// storage class is fixed when the volume is created: the aggregated apiserver
// accepts a change without acting on it, and nothing migrates the existing
// volume, so an in-place update would silently record a class the data does not
// live on.
func TestStorageClassRequiresReplace(t *testing.T) {
	t.Parallel()

	for typeName, found := range namedAttributes(t, attrStorageClass) {
		for path, attribute := range found {
			text, ok := attribute.(schema.StringAttribute)
			if !ok {
				t.Errorf("%s: %s is not a string attribute", typeName, path)

				continue
			}

			replaces := requiresReplace(t, text.PlanModifiers, types.StringValue("new-class"))

			// An exemption that no longer describes the schema is worse than
			// no exemption, because it keeps skipping an attribute that has
			// since joined the contract.
			if storageClassReplaceExempt[typeName+"."+path] {
				if replaces {
					t.Errorf("%s: %s requires replacement now; drop it from the exempt list", typeName, path)
				}

				continue
			}

			if !replaces {
				t.Errorf("%s: %s does not require replacement when it changes", typeName, path)
			}
		}
	}
}

// TestStorageClassKeepsUnconfiguredInstance is the other half of the contract.
// Attribute defaults are applied to the planned value whenever the
// configuration is null, and that happens before plan modifiers run, so an
// instance imported without the attribute — or one whose attribute was just
// deleted from the configuration — plans its default against the stored class.
// Replacing on that would destroy a database in response to an edit that
// removed nothing from the object.
func TestStorageClassKeepsUnconfiguredInstance(t *testing.T) {
	t.Parallel()

	for typeName, found := range namedAttributes(t, attrStorageClass) {
		for path, attribute := range found {
			text, ok := attribute.(schema.StringAttribute)
			if !ok {
				continue
			}

			if requiresReplace(t, text.PlanModifiers, types.StringNull()) {
				t.Errorf("%s: %s requires replacement when it is absent from the configuration", typeName, path)
			}
		}
	}
}

// namedAttributes collects every resource's attributes called name, keyed by
// resource type name and then by dotted attribute path.
func namedAttributes(t *testing.T, name string) map[string]map[string]schema.Attribute {
	t.Helper()

	ctx := context.Background()
	out := map[string]map[string]schema.Attribute{}

	for _, factory := range New("test")().Resources(ctx) {
		res := factory()

		var metadata resource.MetadataResponse

		res.Metadata(ctx, resource.MetadataRequest{ProviderTypeName: "cozystack"}, &metadata)

		var schemaResp resource.SchemaResponse

		res.Schema(ctx, resource.SchemaRequest{}, &schemaResp)

		if schemaResp.Diagnostics.HasError() {
			t.Fatalf("%s schema diagnostics: %v", metadata.TypeName, schemaResp.Diagnostics)
		}

		found := map[string]schema.Attribute{}
		collectNamedAttributes(schemaResp.Schema.Attributes, name, "", found)

		if len(found) > 0 {
			out[metadata.TypeName] = found
		}
	}

	return out
}

// collectNamedAttributes gathers every attribute called name in a schema,
// descending into nested blocks, keyed by its dotted path.
func collectNamedAttributes(attributes map[string]schema.Attribute, name, prefix string, found map[string]schema.Attribute) {
	for attributeName, attribute := range attributes {
		path := prefix + attributeName

		if attributeName == name {
			found[path] = attribute
		}

		switch nested := attribute.(type) {
		case schema.SingleNestedAttribute:
			collectNamedAttributes(nested.Attributes, name, path+".", found)
		case schema.ListNestedAttribute:
			collectNamedAttributes(nested.NestedObject.Attributes, name, path+".", found)
		case schema.MapNestedAttribute:
			collectNamedAttributes(nested.NestedObject.Attributes, name, path+".", found)
		}
	}
}

// requiresReplace runs the modifiers against a changed value on an existing
// object and reports whether any of them asks for a replacement. A null config
// value models the attribute being absent from the configuration, where the
// planned value is the schema default rather than anything the practitioner
// asked for.
func requiresReplace(t *testing.T, modifiers []planmodifier.String, config types.String) bool {
	t.Helper()

	ctx := context.Background()
	existing := tftypes.NewValue(
		tftypes.Object{AttributeTypes: map[string]tftypes.Type{}},
		map[string]tftypes.Value{},
	)

	planned := config
	if config.IsNull() {
		planned = types.StringValue("")
	}

	req := planmodifier.StringRequest{
		State:       tfsdk.State{Raw: existing},
		Plan:        tfsdk.Plan{Raw: existing},
		StateValue:  types.StringValue("old-class"),
		PlanValue:   planned,
		ConfigValue: config,
	}

	for _, modifier := range modifiers {
		resp := &planmodifier.StringResponse{PlanValue: req.PlanValue}

		modifier.PlanModifyString(ctx, req, resp)

		if resp.RequiresReplace {
			return true
		}
	}

	return false
}

// A zero or negative wait_timeout makes the readiness wait time out at once, so
// it fails the plan whenever wait_for_ready asks for the wait. Without the wait
// the value is unused and stays accepted.
func TestWaitTimeoutValidation(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name      string
		wait      types.Bool
		timeout   types.String
		wantError bool
	}{
		{name: "positive duration", wait: types.BoolValue(true), timeout: types.StringValue("10m")},
		{name: "zero duration", wait: types.BoolValue(true), timeout: types.StringValue("0s"), wantError: true},
		{name: "negative duration", wait: types.BoolValue(true), timeout: types.StringValue("-5m"), wantError: true},
		{name: "malformed duration", wait: types.BoolValue(true), timeout: types.StringValue("soon"), wantError: true},
		{name: "duration not yet known", wait: types.BoolValue(true), timeout: types.StringUnknown()},
		{name: "duration left to its default", wait: types.BoolValue(true), timeout: types.StringNull()},
		{name: "not waiting", wait: types.BoolValue(false), timeout: types.StringValue("-5m")},
		{name: "wait left to its default", wait: types.BoolNull(), timeout: types.StringValue("-5m")},
		{name: "wait not yet known", wait: types.BoolUnknown(), timeout: types.StringValue("-5m")},
	}

	ctx := context.Background()
	attributes := waitBehaviorAttributes()
	timeoutAttribute := attributes["wait_timeout"].(schema.StringAttribute)
	waitSchema := schema.Schema{Attributes: attributes}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			wait, err := tt.wait.ToTerraformValue(ctx)
			if err != nil {
				t.Fatal(err)
			}

			timeout, err := tt.timeout.ToTerraformValue(ctx)
			if err != nil {
				t.Fatal(err)
			}

			req := validator.StringRequest{
				Path:        path.Root("wait_timeout"),
				ConfigValue: tt.timeout,
				Config: tfsdk.Config{
					Schema: waitSchema,
					Raw: tftypes.NewValue(waitSchema.Type().TerraformType(ctx), map[string]tftypes.Value{
						"wait_for_ready": wait,
						"wait_timeout":   timeout,
					}),
				},
			}
			resp := &validator.StringResponse{}

			for _, v := range timeoutAttribute.Validators {
				v.ValidateString(ctx, req, resp)
			}

			if resp.Diagnostics.HasError() != tt.wantError {
				t.Errorf("diagnostics = %v, wantError %v", resp.Diagnostics, tt.wantError)
			}

			for _, d := range resp.Diagnostics.Errors() {
				withPath, ok := d.(diag.DiagnosticWithPath)
				if !ok || d.Summary() != "Invalid wait_timeout" || !withPath.Path().Equal(path.Root("wait_timeout")) {
					t.Errorf("error %q is not reported as an invalid wait_timeout on the attribute", d.Summary())
				}
			}
		})
	}
}

// passwordAttributes lists every password attribute the guard below expects
// to find. A walk that finds a different set fails, so a renamed attribute or a
// broken walk cannot switch the guard off, and a new password attribute has to
// be added here deliberately.
var passwordAttributes = []string{
	"cozystack_clickhouse.users.password",
	"cozystack_mongodb.users.password",
	"cozystack_nats.users.password",
	"cozystack_opensearch.users.password",
	"cozystack_rabbitmq.users.password",
	"cozystack_vpn.users.password",
}

// TestPasswordsKeptWhenUnconfigured checks every password attribute. An update
// replaces the whole spec, so a stored password has to be carried into a plan
// whose configuration leaves it out, while a user with nothing stored keeps an
// unknown password for the chart to generate rather than a known null.
func TestPasswordsKeptWhenUnconfigured(t *testing.T) {
	t.Parallel()

	ctx := context.Background()
	attributes := namedAttributes(t, "password")

	var walked []string

	for typeName, found := range attributes {
		for path := range found {
			walked = append(walked, typeName+"."+path)
		}
	}

	slices.Sort(walked)

	if !slices.Equal(walked, passwordAttributes) {
		t.Fatalf("password attributes = %v, want %v", walked, passwordAttributes)
	}

	for typeName, found := range attributes {
		for path, attribute := range found {
			text, ok := attribute.(schema.StringAttribute)
			if !ok {
				t.Errorf("%s: %s is not a string attribute", typeName, path)

				continue
			}

			for _, stored := range []types.String{types.StringValue("stored"), types.StringNull()} {
				resp := &planmodifier.StringResponse{PlanValue: types.StringUnknown()}

				for _, modifier := range text.PlanModifiers {
					modifier.PlanModifyString(ctx, planmodifier.StringRequest{
						State:       tfsdk.State{Raw: tftypes.NewValue(tftypes.Object{}, map[string]tftypes.Value{})},
						StateValue:  stored,
						PlanValue:   resp.PlanValue,
						ConfigValue: types.StringNull(),
					}, resp)
				}

				want := stored
				if stored.IsNull() {
					want = types.StringUnknown()
				}

				if !resp.PlanValue.Equal(want) {
					t.Errorf("%s: %s with %v stored plans %v, want %v", typeName, path, stored, resp.PlanValue, want)
				}
			}
		}
	}
}
