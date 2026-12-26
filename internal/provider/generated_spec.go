package provider

import (
	"context"
	"encoding/json"
	"math"
	"slices"
	"strings"

	"github.com/cockroachdb/errors"
	"github.com/hashicorp/terraform-plugin-framework-jsontypes/jsontypes"
	"github.com/hashicorp/terraform-plugin-framework/attr"
	dsschema "github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/path"
	rschema "github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-framework/types/basetypes"
	"github.com/hashicorp/terraform-plugin-go/tftypes"
	utiljson "k8s.io/apimachinery/pkg/util/json"
)

func expandGeneratedSpec(ctx context.Context, model any, schema rschema.Schema, keys map[string]string) (map[string]any, diag.Diagnostics) {
	object, diags := types.ObjectValueFrom(ctx, specAttributeTypes(schema.Attributes, keys), model)
	if diags.HasError() {
		return nil, diags
	}

	spec, _ := expandSpecValue(ctx, object, "", keys, &diags)
	out, _ := spec.(map[string]any)

	return out, diags
}

// keepLivePaths returns the spec paths of the values the plan holds as unknown
// while state holds null, as over the state of a provider without the
// attribute. Expand leaves such a value out, and the update keeps the live one.
// It does not look into lists, whose elements the update writes whole. An
// unknown value that state holds is not covered: there unknown clears it.
func keepLivePaths(ctx context.Context, plan tfsdk.Plan, state tfsdk.State, keys map[string]string, diags *diag.Diagnostics) [][]string {
	var paths [][]string

	for name, key := range keys {
		if strings.Contains(name, ".") {
			continue
		}

		var planned, stored attr.Value

		diags.Append(plan.GetAttribute(ctx, path.Root(name), &planned)...)
		diags.Append(state.GetAttribute(ctx, path.Root(name), &stored)...)

		if diags.HasError() {
			return nil
		}

		paths = appendKeepLive(paths, planned, stored, name, []string{key}, keys)
	}

	return paths
}

// appendKeepLive adds the paths at and below planned; a nil stored value counts
// as null.
func appendKeepLive(paths [][]string, planned, stored attr.Value, dotted string, specPath []string, keys map[string]string) [][]string {
	if planned.IsUnknown() {
		if stored == nil || stored.IsNull() {
			return append(paths, specPath)
		}

		return paths
	}

	switch typed := planned.(type) {
	case types.Object:
		block, _ := stored.(types.Object)
		for name, child := range typed.Attributes() {
			childDotted := childPath(dotted, name)
			paths = appendKeepLive(paths, child, block.Attributes()[name], childDotted, append(slices.Clone(specPath), keys[childDotted]), keys)
		}
	case types.Map:
		entries, _ := stored.(types.Map)
		for name, entry := range typed.Elements() {
			paths = appendKeepLive(paths, entry, entries.Elements()[name], dotted, append(slices.Clone(specPath), name), keys)
		}
	}

	return paths
}

// flattenGeneratedSpec reads the spec attributes of a generated model from a
// spec; an absent key reads as null.
func flattenGeneratedSpec(ctx context.Context, spec map[string]any, model any, schema rschema.Schema, keys map[string]string) diag.Diagnostics {
	return flattenSpecModel(ctx, spec, model, specAttributeTypes(schema.Attributes, keys), keys)
}

// flattenGeneratedDataSource is flattenGeneratedSpec for a Kind that has only a
// data source.
func flattenGeneratedDataSource(ctx context.Context, spec map[string]any, model any, schema dsschema.Schema, keys map[string]string) diag.Diagnostics {
	return flattenSpecModel(ctx, spec, model, specAttributeTypes(schema.Attributes, keys), keys)
}

func flattenSpecModel(ctx context.Context, spec map[string]any, model any, attributeTypes map[string]attr.Type, keys map[string]string) diag.Diagnostics {
	var diags diag.Diagnostics

	value := flattenSpecValue(ctx, spec, types.ObjectType{AttrTypes: attributeTypes}, "", keys, &diags)
	if diags.HasError() {
		return diags
	}

	object, _ := value.(types.Object)
	diags.Append(object.As(ctx, model, basetypes.ObjectAsOptions{})...)

	return diags
}

func specAttributeTypes[A interface{ GetType() attr.Type }](attributes map[string]A, keys map[string]string) map[string]attr.Type {
	attributeTypes := map[string]attr.Type{}

	for name := range keys {
		if !strings.Contains(name, ".") {
			attributeTypes[name] = attributes[name].GetType()
		}
	}

	return attributeTypes
}

func childPath(parent, name string) string {
	if parent == "" {
		return name
	}

	return parent + "." + name
}

func expandSpecValue(ctx context.Context, value attr.Value, dotted string, keys map[string]string, diags *diag.Diagnostics) (any, bool) {
	if value.IsNull() || value.IsUnknown() {
		return nil, false
	}

	if scalar, ok := expandSpecScalar(value, dotted, diags); ok {
		return scalar, true
	}

	switch typed := value.(type) {
	case types.List:
		out := []any{}

		for _, element := range typed.Elements() {
			if expanded, ok := expandSpecElement(ctx, element, dotted, keys, diags); ok {
				out = append(out, expanded)
			}
		}

		return out, true
	case types.Map:
		out := map[string]any{}

		for name, element := range typed.Elements() {
			if expanded, ok := expandSpecElement(ctx, element, dotted, keys, diags); ok {
				out[name] = expanded
			}
		}

		return out, true
	case types.Object:
		out := map[string]any{}

		for name, attribute := range typed.Attributes() {
			if expanded, ok := expandSpecValue(ctx, attribute, childPath(dotted, name), keys, diags); ok {
				out[keys[childPath(dotted, name)]] = expanded
			}
		}

		return out, true
	}

	diags.AddError("Unsupported value", "The provider cannot write "+dotted+" of type "+value.Type(ctx).String()+".")

	return nil, false
}

func expandSpecElement(ctx context.Context, element attr.Value, dotted string, keys map[string]string, diags *diag.Diagnostics) (any, bool) {
	if element.IsNull() {
		diags.AddError("Null element", "The provider cannot write a null element in "+dotted+".")

		return nil, false
	}

	return expandSpecValue(ctx, element, dotted, keys, diags)
}

func expandSpecScalar(value attr.Value, dotted string, diags *diag.Diagnostics) (any, bool) {
	switch typed := value.(type) {
	case jsontypes.Normalized:
		return expandSpecJSON(typed, dotted, diags), true
	case sensitiveJSON:
		return expandSpecJSON(typed.Normalized, dotted, diags), true
	case types.String:
		return typed.ValueString(), true
	case types.Int64:
		return typed.ValueInt64(), true
	case types.Float64:
		return typed.ValueFloat64(), true
	case types.Bool:
		return typed.ValueBool(), true
	}

	return nil, false
}

func expandSpecJSON(value jsontypes.Normalized, dotted string, diags *diag.Diagnostics) any {
	decoded, err := decodeSpecJSON(value.ValueString())
	if err != nil {
		diags.AddError("Invalid JSON", dotted+": "+err.Error())
	}

	return decoded
}

// decodeSpecJSON reads JSON the way the Kubernetes client does: a number that
// fits an int64 as one, which a float64 would round.
func decodeSpecJSON(text string) (any, error) {
	var decoded any

	err := utiljson.Unmarshal([]byte(text), &decoded)

	return decoded, errors.Wrap(err, "decode JSON")
}

func flattenSpecValue(ctx context.Context, raw any, typ attr.Type, dotted string, keys map[string]string, diags *diag.Diagnostics) attr.Value {
	if raw != nil {
		value, ok := flattenSpecScalar(raw, typ)
		if !ok {
			value, ok = flattenSpecCollection(ctx, raw, typ, dotted, keys, diags)
		}

		if ok {
			return value
		}

		diags.AddError("Unexpected spec value", "The server holds a value at "+dotted+" that the provider cannot read as "+typ.String()+".")
	}

	null, err := typ.ValueFromTerraform(ctx, tftypes.NewValue(typ.TerraformType(ctx), nil))
	if err != nil {
		diags.AddError("Unsupported value", dotted+": "+err.Error())
	}

	return null
}

func flattenSpecScalar(raw any, typ attr.Type) (attr.Value, bool) {
	switch typ.(type) {
	case jsontypes.NormalizedType:
		encoded, err := json.Marshal(raw)

		return jsontypes.NewNormalizedValue(string(encoded)), err == nil
	case sensitiveJSONType:
		encoded, err := json.Marshal(raw)

		return sensitiveJSON{jsontypes.NewNormalizedValue(string(encoded))}, err == nil
	case basetypes.StringType:
		text, ok := quantityString(raw)

		return types.StringValue(text), ok
	case basetypes.Int64Type:
		switch number := raw.(type) {
		case int64:
			return types.Int64Value(number), true
		case float64:
			return types.Int64Value(int64(number)), number == math.Trunc(number) && number >= math.MinInt64 && number < -math.MinInt64
		}
	case basetypes.Float64Type:
		switch number := raw.(type) {
		case float64:
			return types.Float64Value(number), true
		case int64:
			return types.Float64Value(float64(number)), true
		}
	case basetypes.BoolType:
		flag, ok := raw.(bool)

		return types.BoolValue(flag), ok
	}

	return nil, false
}

func flattenSpecCollection(ctx context.Context, raw any, typ attr.Type, dotted string, keys map[string]string, diags *diag.Diagnostics) (attr.Value, bool) {
	switch typed := typ.(type) {
	case basetypes.ListType:
		items, ok := raw.([]any)
		if !ok {
			return nil, false
		}

		elements := make([]attr.Value, 0, len(items))
		for _, item := range items {
			elements = append(elements, flattenSpecValue(ctx, item, typed.ElemType, dotted, keys, diags))
		}

		list, listDiags := types.ListValue(typed.ElemType, elements)
		diags.Append(listDiags...)

		return list, true
	case basetypes.MapType:
		entries, ok := raw.(map[string]any)
		if !ok {
			return nil, false
		}

		elements := make(map[string]attr.Value, len(entries))
		for name, entry := range entries {
			elements[name] = flattenSpecValue(ctx, entry, typed.ElemType, dotted, keys, diags)
		}

		mapValue, mapDiags := types.MapValue(typed.ElemType, elements)
		diags.Append(mapDiags...)

		return mapValue, true
	case basetypes.ObjectType:
		fields, ok := raw.(map[string]any)
		if !ok {
			return nil, false
		}

		attributes := make(map[string]attr.Value, len(typed.AttrTypes))
		for name, attributeType := range typed.AttrTypes {
			attributes[name] = flattenSpecValue(ctx, fields[keys[childPath(dotted, name)]], attributeType, childPath(dotted, name), keys, diags)
		}

		object, objectDiags := types.ObjectValue(typed.AttrTypes, attributes)
		diags.Append(objectDiags...)

		return object, true
	}

	return nil, false
}
