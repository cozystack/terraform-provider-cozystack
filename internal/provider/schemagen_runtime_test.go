package provider

import (
	"context"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/datasource"
	fwprovider "github.com/hashicorp/terraform-plugin-framework/provider"
	"github.com/hashicorp/terraform-plugin-framework/providerserver"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	rschema "github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-go/tfprotov6"
	"github.com/hashicorp/terraform-plugin-go/tftypes"
)

type requiredInConfigProvider struct{}

func (requiredInConfigProvider) Metadata(_ context.Context, _ fwprovider.MetadataRequest, resp *fwprovider.MetadataResponse) {
	resp.TypeName = "test"
}

func (requiredInConfigProvider) Schema(context.Context, fwprovider.SchemaRequest, *fwprovider.SchemaResponse) {
}

func (requiredInConfigProvider) Configure(context.Context, fwprovider.ConfigureRequest, *fwprovider.ConfigureResponse) {
}

func (requiredInConfigProvider) Resources(context.Context) []func() resource.Resource {
	return []func() resource.Resource{func() resource.Resource { return requiredInConfigResource{} }}
}

func (requiredInConfigProvider) DataSources(context.Context) []func() datasource.DataSource {
	return nil
}

type requiredInConfigResource struct{}

func (requiredInConfigResource) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_widget"
}

func requiredInConfigChildren() map[string]rschema.Attribute {
	return map[string]rschema.Attribute{
		"s": rschema.StringAttribute{Optional: true, Computed: true, Validators: []validator.String{requiredInConfig()}},
		"i": rschema.Int64Attribute{Optional: true, Computed: true, Validators: []validator.Int64{requiredInConfig()}},
		"f": rschema.Float64Attribute{Optional: true, Computed: true, Validators: []validator.Float64{requiredInConfig()}},
		"b": rschema.BoolAttribute{Optional: true, Computed: true, Validators: []validator.Bool{requiredInConfig()}},
		"o": rschema.SingleNestedAttribute{
			Optional: true, Computed: true, Validators: []validator.Object{requiredInConfig()},
			Attributes: map[string]rschema.Attribute{"x": rschema.StringAttribute{Optional: true, Computed: true}},
		},
		"l": rschema.ListAttribute{
			Optional: true, Computed: true, ElementType: types.StringType, Validators: []validator.List{requiredInConfig()},
		},
		"m": rschema.MapAttribute{
			Optional: true, Computed: true, ElementType: types.StringType, Validators: []validator.Map{requiredInConfig()},
		},
		"other": rschema.StringAttribute{Optional: true, Computed: true},
	}
}

func (requiredInConfigResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = rschema.Schema{Attributes: map[string]rschema.Attribute{
		"block": rschema.SingleNestedAttribute{Optional: true, Computed: true, Attributes: requiredInConfigChildren()},
		"items": rschema.ListNestedAttribute{
			Optional: true, Computed: true,
			NestedObject: rschema.NestedAttributeObject{Attributes: requiredInConfigChildren()},
		},
	}}
}

func (requiredInConfigResource) Create(context.Context, resource.CreateRequest, *resource.CreateResponse) {
}

func (requiredInConfigResource) Read(context.Context, resource.ReadRequest, *resource.ReadResponse) {}

func (requiredInConfigResource) Update(context.Context, resource.UpdateRequest, *resource.UpdateResponse) {
}

func (requiredInConfigResource) Delete(context.Context, resource.DeleteRequest, *resource.DeleteResponse) {
}

// TestRequiredInConfigFailsOnlyInAConfiguredObject drives the framework's own
// configuration validation, which is what decides whether the validator runs
// for an object the configuration leaves out.
func TestRequiredInConfigFailsOnlyInAConfiguredObject(t *testing.T) {
	t.Parallel()

	ctx := context.Background()
	inner := tftypes.Object{AttributeTypes: map[string]tftypes.Type{"x": tftypes.String}}
	strings := tftypes.List{ElementType: tftypes.String}
	labels := tftypes.Map{ElementType: tftypes.String}
	child := tftypes.Object{AttributeTypes: map[string]tftypes.Type{
		"s": tftypes.String, "i": tftypes.Number, "f": tftypes.Number, "b": tftypes.Bool,
		"o": inner, "l": strings, "m": labels, "other": tftypes.String,
	}}
	list := tftypes.List{ElementType: child}
	root := tftypes.Object{AttributeTypes: map[string]tftypes.Type{"block": child, "items": list}}

	full := func() map[string]tftypes.Value {
		return map[string]tftypes.Value{
			"s":     tftypes.NewValue(tftypes.String, "a"),
			"i":     tftypes.NewValue(tftypes.Number, 1),
			"f":     tftypes.NewValue(tftypes.Number, 1.5),
			"b":     tftypes.NewValue(tftypes.Bool, true),
			"o":     tftypes.NewValue(inner, map[string]tftypes.Value{"x": tftypes.NewValue(tftypes.String, "x")}),
			"l":     tftypes.NewValue(strings, []tftypes.Value{tftypes.NewValue(tftypes.String, "a")}),
			"m":     tftypes.NewValue(labels, map[string]tftypes.Value{"k": tftypes.NewValue(tftypes.String, "v")}),
			"other": tftypes.NewValue(tftypes.String, "x"),
		}
	}
	without := func(name string, value any) tftypes.Value {
		attrs := full()
		attrs[name] = tftypes.NewValue(child.AttributeTypes[name], value)

		return tftypes.NewValue(child, attrs)
	}
	config := func(block, items tftypes.Value) tftypes.Value {
		return tftypes.NewValue(root, map[string]tftypes.Value{"block": block, "items": items})
	}
	nullBlock := tftypes.NewValue(child, nil)
	nullItems := tftypes.NewValue(list, nil)
	blockPath := func(name string) *tftypes.AttributePath {
		return tftypes.NewAttributePath().WithAttributeName("block").WithAttributeName(name)
	}

	type testCase struct {
		name   string
		config tftypes.Value
		want   *tftypes.AttributePath
	}

	kinds := []string{"s", "i", "f", "b", "o", "l", "m"}
	tests := make([]testCase, 0, 4+len(kinds))
	tests = append(tests,
		testCase{name: "nothing configured", config: config(nullBlock, nullItems)},
		testCase{name: "configured block with every field", config: config(tftypes.NewValue(child, full()), nullItems)},
		testCase{name: "unknown field", config: config(without("s", tftypes.UnknownValue), nullItems)},
		testCase{
			name: "list element without the field",
			config: config(nullBlock, tftypes.NewValue(list, []tftypes.Value{
				tftypes.NewValue(child, full()), without("s", nil),
			})),
			want: tftypes.NewAttributePath().WithAttributeName("items").WithElementKeyInt(1).WithAttributeName("s"),
		},
	)

	for _, name := range kinds {
		tests = append(tests, testCase{
			name: "configured block without " + name, config: config(without(name, nil), nullItems), want: blockPath(name),
		})
	}

	server := providerserver.NewProtocol6(requiredInConfigProvider{})()

	for _, tt := range tests {
		dynamic, err := tfprotov6.NewDynamicValue(root, tt.config)
		if err != nil {
			t.Fatal(err)
		}

		resp, err := server.ValidateResourceConfig(ctx, &tfprotov6.ValidateResourceConfigRequest{
			TypeName: "test_widget", Config: &dynamic,
		})
		if err != nil {
			t.Fatal(err)
		}

		var got []*tftypes.AttributePath

		for _, d := range resp.Diagnostics {
			if d.Severity != tfprotov6.DiagnosticSeverityError || d.Summary != "Missing required attribute" ||
				d.Detail != "must be set when the enclosing object is configured" {
				t.Errorf("%s: unexpected diagnostic %s: %s", tt.name, d.Summary, d.Detail)

				continue
			}

			got = append(got, d.Attribute)
		}

		switch {
		case tt.want == nil && len(got) > 0:
			t.Errorf("%s: errors at %v, want none", tt.name, got)
		case tt.want != nil && (len(got) != 1 || !got[0].Equal(tt.want)):
			t.Errorf("%s: errors at %v, want one at %s", tt.name, got, tt.want)
		}
	}
}
