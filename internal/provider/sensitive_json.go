package provider

import (
	"context"
	"encoding/json"

	"github.com/cockroachdb/errors"
	"github.com/hashicorp/terraform-plugin-framework-jsontypes/jsontypes"
	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/attr/xattr"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/types/basetypes"
	"github.com/hashicorp/terraform-plugin-go/tftypes"
)

// sensitiveJSONType is jsontypes.NormalizedType for a sensitive attribute: the
// error for a value that is not JSON leaves the value out, because Terraform
// prints a diagnostic as it is.
type sensitiveJSONType struct{ jsontypes.NormalizedType }

func (sensitiveJSONType) String() string { return "sensitiveJSONType" }

func (sensitiveJSONType) ValueType(context.Context) attr.Value { return sensitiveJSON{} }

func (t sensitiveJSONType) Equal(other attr.Type) bool {
	typed, ok := other.(sensitiveJSONType)

	return ok && t.NormalizedType.Equal(typed.NormalizedType)
}

func (sensitiveJSONType) ValueFromString(_ context.Context, value basetypes.StringValue) (basetypes.StringValuable, diag.Diagnostics) {
	return sensitiveJSON{jsontypes.Normalized{StringValue: value}}, nil
}

func (t sensitiveJSONType) ValueFromTerraform(ctx context.Context, value tftypes.Value) (attr.Value, error) {
	text, err := t.StringType.ValueFromTerraform(ctx, value)
	if err != nil {
		return nil, errors.Wrap(err, "read a JSON string")
	}

	stringValue, _ := text.(basetypes.StringValue)

	return sensitiveJSON{jsontypes.Normalized{StringValue: stringValue}}, nil
}

type sensitiveJSON struct{ jsontypes.Normalized }

func (sensitiveJSON) Type(context.Context) attr.Type { return sensitiveJSONType{} }

func (v sensitiveJSON) Equal(other attr.Value) bool {
	typed, ok := other.(sensitiveJSON)

	return ok && v.Normalized.Equal(typed.Normalized)
}

func (v sensitiveJSON) StringSemanticEquals(ctx context.Context, other basetypes.StringValuable) (bool, diag.Diagnostics) {
	if typed, ok := other.(sensitiveJSON); ok {
		other = typed.Normalized
	}

	return v.Normalized.StringSemanticEquals(ctx, other)
}

func (v sensitiveJSON) ValidateAttribute(_ context.Context, req xattr.ValidateAttributeRequest, resp *xattr.ValidateAttributeResponse) {
	if !v.IsNull() && !v.IsUnknown() && !json.Valid([]byte(v.ValueString())) {
		resp.Diagnostics.AddAttributeError(req.Path, "Invalid JSON", "The value is not valid JSON.")
	}
}
