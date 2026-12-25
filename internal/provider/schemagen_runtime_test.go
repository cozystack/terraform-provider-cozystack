package provider

import (
	"context"
	"strings"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework-jsontypes/jsontypes"
	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/diag"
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

func TestJSONObjectRefusesOtherJSON(t *testing.T) {
	t.Parallel()

	for name, tt := range map[string]struct {
		value types.String
		valid bool
	}{
		"object":       {types.StringValue(`{"a":1}`), true},
		"empty object": {types.StringValue(`{}`), true},
		"null":         {types.StringValue(`null`), false},
		"list":         {types.StringValue(`[]`), false},
		"string":       {types.StringValue(`"a"`), false},
		"not JSON":     {types.StringValue(`{`), false},
		"unset":        {types.StringNull(), true},
		"unknown":      {types.StringUnknown(), true},

		"a whole number":              {types.StringValue(`{"a":1000000}`), true},
		"a fraction":                  {types.StringValue(`{"a":[0.5]}`), true},
		"the last exact integer":      {types.StringValue(`{"a":9007199254740992}`), true},
		"an integer rounded":          {types.StringValue(`{"a":9007199254740993}`), false},
		"the largest 64-bit integer":  {types.StringValue(`{"a":9223372036854775807}`), false},
		"a negative zero":             {types.StringValue(`{"a":-0}`), false},
		"a small fraction":            {types.StringValue(`{"a":1e-7}`), true},
		"a small fraction in full":    {types.StringValue(`{"a":0.0000001}`), false},
		"above 64 bits":               {types.StringValue(`{"a":92233720368547758070}`), false},
		"an exponent":                 {types.StringValue(`{"a":{"b":1e6}}`), false},
		"a whole number as a decimal": {types.StringValue(`{"a":1.0}`), false},
		"a trailing zero":             {types.StringValue(`{"a":0.50}`), false},
		"a fraction of 15 digits":     {types.StringValue(`{"a":0.666666666666667}`), true},
		"a longer fraction":           {types.StringValue(`{"a":0.66666666666666666666}`), false},
	} {
		var resp validator.StringResponse

		jsonObject().ValidateString(context.Background(), validator.StringRequest{ConfigValue: tt.value}, &resp)

		if resp.Diagnostics.HasError() == tt.valid {
			t.Errorf("%s: diagnostics %v, want valid = %v", name, resp.Diagnostics, tt.valid)
		}
	}
}

func TestJSONObjectNamesTheRefusedNumber(t *testing.T) {
	t.Parallel()

	for value, want := range map[string]string{
		`{"a":1e6}`:   "would not read back as written",
		`{"a":1e400}`: "outside the range of a 64-bit float",
	} {
		var resp validator.StringResponse

		jsonObject().ValidateString(context.Background(), validator.StringRequest{ConfigValue: types.StringValue(value)}, &resp)

		if len(resp.Diagnostics) != 1 || resp.Diagnostics[0].Summary() != "Unsupported JSON number" ||
			!strings.Contains(resp.Diagnostics[0].Detail(), want) {
			t.Errorf("%s: diagnostics %v, want one that says %q", value, resp.Diagnostics, want)
		}
	}
}

func TestJSONAttributesRefuseNumbersTheServerRewrites(t *testing.T) {
	t.Parallel()

	ctx := context.Background()
	found := 0

	var check func(name string, attributes map[string]rschema.Attribute)

	check = func(name string, attributes map[string]rschema.Attribute) {
		for key, attribute := range attributes {
			dotted := name + "." + key

			switch attribute := attribute.(type) {
			case rschema.StringAttribute:
				_, sensitive := attribute.CustomType.(sensitiveJSONType)
				if _, plain := attribute.CustomType.(jsontypes.NormalizedType); !plain && !sensitive {
					continue
				}

				found++

				for text, valid := range map[string]bool{`{"a":1000000}`: true, `{"a":1e6}`: false} {
					var resp validator.StringResponse
					for _, v := range attribute.Validators {
						v.ValidateString(ctx, validator.StringRequest{ConfigValue: types.StringValue(text)}, &resp)
					}

					if resp.Diagnostics.HasError() == valid {
						t.Errorf("%s: %s: %v, want valid = %v", dotted, text, resp.Diagnostics, valid)
					}
				}
			case rschema.ListAttribute:
				if attribute.ElementType != (jsontypes.NormalizedType{}) {
					continue
				}

				found++

				for text, valid := range map[string]bool{`{"a":1000000}`: true, `{"a":1e6}`: false} {
					var resp validator.ListResponse
					for _, v := range attribute.Validators {
						v.ValidateList(ctx, validator.ListRequest{ConfigValue: types.ListValueMust(jsontypes.NormalizedType{},
							[]attr.Value{jsontypes.NewNormalizedValue(text)})}, &resp)
					}

					if resp.Diagnostics.HasError() == valid {
						t.Errorf("%s: %s: %v, want valid = %v", dotted, text, resp.Diagnostics, valid)
					}
				}
			case rschema.SingleNestedAttribute:
				check(dotted, attribute.Attributes)
			case rschema.ListNestedAttribute:
				check(dotted, attribute.NestedObject.Attributes)
			case rschema.MapNestedAttribute:
				check(dotted, attribute.NestedObject.Attributes)
			}
		}
	}

	for name, resource := range resourceSchemas(t) {
		check(name, resource.Attributes)
	}

	if found == 0 {
		t.Error("no JSON attribute found")
	}
}

func TestSensitiveJSONComparesTheValue(t *testing.T) {
	t.Parallel()

	one := sensitiveJSON{jsontypes.NewNormalizedValue(`{"a":1}`)}

	for name, tt := range map[string]struct {
		other attr.Value
		equal bool
	}{
		"same value":    {sensitiveJSON{jsontypes.NewNormalizedValue(`{"a":1}`)}, true},
		"another value": {sensitiveJSON{jsontypes.NewNormalizedValue(`{"a":2}`)}, false},
		"null":          {sensitiveJSON{jsontypes.NewNormalizedNull()}, false},
	} {
		if got := one.Equal(tt.other); got != tt.equal {
			t.Errorf("%s: Equal = %v, want %v", name, got, tt.equal)
		}
	}
}

func TestExpandSpecJSONReportsMalformedJSON(t *testing.T) {
	t.Parallel()

	var diags diag.Diagnostics

	expandSpecJSON(jsontypes.NewNormalizedValue(`{`), "config.merge", &diags)

	if !diags.HasError() {
		t.Error("malformed JSON expanded without an error")
	}
}
