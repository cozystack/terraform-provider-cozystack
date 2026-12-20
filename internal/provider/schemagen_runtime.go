//go:build schemagen

package provider

import (
	"context"
	"encoding/json"
	"regexp"

	"github.com/hashicorp/terraform-plugin-framework-jsontypes/jsontypes"
	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-framework/types/basetypes"
	"github.com/hashicorp/terraform-plugin-go/tftypes"
)

// quantityRegexp is the resource.Quantity pattern the definitions put on every
// int-or-string quantity.
var quantityRegexp = regexp.MustCompile(`^(\+|-)?(([0-9]+(\.[0-9]*)?)|(\.[0-9]+))(([KMGTPE]i)|[numkMGTPE]|([eE](\+|-)?(([0-9]+(\.[0-9]*)?)|(\.[0-9]+))))?$`)

// fieldKind is the wire shape of one generated attribute.
type fieldKind int

const (
	fieldString fieldKind = iota
	fieldQuantity
	fieldInt64
	fieldBool
	fieldFloat64
	fieldJSON
	fieldObject
	fieldList
	fieldMap
)

// specField ties a generated attribute to its spec key. Elem is the element
// shape of a list or map; Children are the attributes of an object, or of the
// object elements of a list or map. Default is the schema default as compact
// JSON, empty when the schema has none.
type specField struct {
	Attr     string
	Spec     string
	Kind     fieldKind
	Elem     fieldKind
	Default  string
	Children []specField
}

func (field specField) element() specField {
	return specField{Attr: field.Attr, Spec: field.Spec, Kind: field.Elem, Children: field.Children}
}

// expandFields writes every known, non-null attribute to its spec key and
// leaves the rest out, so an unset attribute never reaches the request.
func expandFields(fields []specField, values map[string]attr.Value) (map[string]any, diag.Diagnostics) {
	var diags diag.Diagnostics

	out := map[string]any{}

	for _, field := range fields {
		value, ok := values[field.Attr]
		if !ok || value.IsNull() || value.IsUnknown() {
			continue
		}

		expanded, expandDiags := expandField(field, value)
		diags.Append(expandDiags...)

		out[field.Spec] = expanded
	}

	return out, diags
}

func expandField(field specField, value attr.Value) (any, diag.Diagnostics) {
	var diags diag.Diagnostics

	switch v := value.(type) {
	case jsontypes.Normalized:
		var decoded any

		diags.Append(v.Unmarshal(&decoded)...)

		return decoded, diags
	case basetypes.StringValue:
		return v.ValueString(), nil
	case basetypes.Int64Value:
		return v.ValueInt64(), nil
	case basetypes.BoolValue:
		return v.ValueBool(), nil
	case basetypes.Float64Value:
		return v.ValueFloat64(), nil
	case basetypes.ObjectValue:
		return expandFields(field.Children, v.Attributes())
	case basetypes.ListValue:
		items := make([]any, 0, len(v.Elements()))

		for _, element := range v.Elements() {
			item, itemDiags := expandField(field.element(), element)
			diags.Append(itemDiags...)

			items = append(items, item)
		}

		return items, diags
	case basetypes.MapValue:
		entries := make(map[string]any, len(v.Elements()))

		for key, element := range v.Elements() {
			entry, entryDiags := expandField(field.element(), element)
			diags.Append(entryDiags...)

			entries[key] = entry
		}

		return entries, diags
	}

	diags.AddError("Unsupported attribute value", field.Attr+": "+value.Type(context.Background()).String())

	return nil, diags
}

// flattenFields reads the attributes of objectType from spec. An absent key is
// null; a present empty object or list stays empty, so the two survive a
// round trip.
func flattenFields(fields []specField, spec map[string]any, objectType map[string]attr.Type) (map[string]attr.Value, diag.Diagnostics) {
	var diags diag.Diagnostics

	out := make(map[string]attr.Value, len(fields))

	for _, field := range fields {
		value, flattenDiags := flattenField(field, spec[field.Spec], objectType[field.Attr])
		diags.Append(flattenDiags...)

		out[field.Attr] = value
	}

	return out, diags
}

func flattenField(field specField, raw any, typ attr.Type) (attr.Value, diag.Diagnostics) {
	if raw == nil {
		return nullValueOf(typ)
	}

	switch field.Kind {
	case fieldObject:
		return flattenObject(field, raw, typ)
	case fieldList:
		return flattenList(field, raw, typ)
	case fieldMap:
		return flattenMap(field, raw, typ)
	case fieldString, fieldQuantity, fieldInt64, fieldBool, fieldFloat64, fieldJSON:
		if value, ok := flattenScalar(field, raw); ok {
			return value, nil
		}
	}

	var diags diag.Diagnostics

	diags.AddError("Unexpected spec value", field.Spec+" has an unexpected type")

	value, nullDiags := nullValueOf(typ)
	diags.Append(nullDiags...)

	return value, diags
}

func flattenScalar(field specField, raw any) (attr.Value, bool) {
	switch field.Kind {
	case fieldString:
		if s, ok := raw.(string); ok {
			return types.StringValue(s), true
		}
	case fieldQuantity:
		if s, ok := quantityString(raw); ok {
			return types.StringValue(s), true
		}
	case fieldInt64:
		return types.Int64Value(specInt64(map[string]any{field.Spec: raw}, field.Spec)), true
	case fieldBool:
		if b, ok := raw.(bool); ok {
			return types.BoolValue(b), true
		}
	case fieldFloat64:
		if n, ok := raw.(float64); ok {
			return types.Float64Value(n), true
		}
	case fieldJSON:
		encoded, err := json.Marshal(raw)
		if err == nil {
			return jsontypes.NewNormalizedValue(string(encoded)), true
		}
	case fieldObject, fieldList, fieldMap:
	}

	return nil, false
}

func flattenObject(field specField, raw any, typ attr.Type) (attr.Value, diag.Diagnostics) {
	block, ok := raw.(map[string]any)
	objectType, typed := typ.(basetypes.ObjectType)

	if !ok || !typed {
		return nullValueOf(typ)
	}

	values, diags := flattenFields(field.Children, block, objectType.AttrTypes)
	object, objectDiags := types.ObjectValue(objectType.AttrTypes, values)
	diags.Append(objectDiags...)

	return object, diags
}

func flattenList(field specField, raw any, typ attr.Type) (attr.Value, diag.Diagnostics) {
	var diags diag.Diagnostics

	items, ok := raw.([]any)
	listType, typed := typ.(basetypes.ListType)

	if !ok || !typed {
		return nullValueOf(typ)
	}

	elements := make([]attr.Value, 0, len(items))

	for _, item := range items {
		element, elementDiags := flattenField(field.element(), item, listType.ElemType)
		diags.Append(elementDiags...)

		elements = append(elements, element)
	}

	list, listDiags := types.ListValue(listType.ElemType, elements)
	diags.Append(listDiags...)

	return list, diags
}

func flattenMap(field specField, raw any, typ attr.Type) (attr.Value, diag.Diagnostics) {
	var diags diag.Diagnostics

	entries, ok := raw.(map[string]any)
	mapType, typed := typ.(basetypes.MapType)

	if !ok || !typed {
		return nullValueOf(typ)
	}

	elements := make(map[string]attr.Value, len(entries))

	for key, entry := range entries {
		element, elementDiags := flattenField(field.element(), entry, mapType.ElemType)
		diags.Append(elementDiags...)

		elements[key] = element
	}

	value, mapDiags := types.MapValue(mapType.ElemType, elements)
	diags.Append(mapDiags...)

	return value, diags
}

// nullValueOf builds the null value of any attribute type, custom types included.
func nullValueOf(typ attr.Type) (attr.Value, diag.Diagnostics) {
	var diags diag.Diagnostics

	ctx := context.Background()

	value, err := typ.ValueFromTerraform(ctx, tftypes.NewValue(typ.TerraformType(ctx), nil))
	if err != nil {
		diags.AddError("Null value", err.Error())
	}

	return value, diags
}

// requiredInConfig is Required for an attribute rule 4 forces to be computed:
// it fails a configured object that leaves the attribute out, and is silent
// where the enclosing object is not configured, because the framework does not
// validate the attributes of a null object.
func requiredInConfig() requiredInConfigValidator { return requiredInConfigValidator{} }

type requiredInConfigValidator struct{}

func (requiredInConfigValidator) Description(context.Context) string {
	return "must be set when the enclosing object is configured"
}

func (v requiredInConfigValidator) MarkdownDescription(ctx context.Context) string {
	return v.Description(ctx)
}

func (v requiredInConfigValidator) check(ctx context.Context, value attr.Value, diags *diag.Diagnostics) {
	if value.IsNull() {
		diags.AddError("Missing required attribute", v.Description(ctx))
	}
}

func (v requiredInConfigValidator) ValidateString(ctx context.Context, req validator.StringRequest, resp *validator.StringResponse) {
	v.check(ctx, req.ConfigValue, &resp.Diagnostics)
}

func (v requiredInConfigValidator) ValidateInt64(ctx context.Context, req validator.Int64Request, resp *validator.Int64Response) {
	v.check(ctx, req.ConfigValue, &resp.Diagnostics)
}

func (v requiredInConfigValidator) ValidateBool(ctx context.Context, req validator.BoolRequest, resp *validator.BoolResponse) {
	v.check(ctx, req.ConfigValue, &resp.Diagnostics)
}

func (v requiredInConfigValidator) ValidateObject(ctx context.Context, req validator.ObjectRequest, resp *validator.ObjectResponse) {
	v.check(ctx, req.ConfigValue, &resp.Diagnostics)
}

func (v requiredInConfigValidator) ValidateList(ctx context.Context, req validator.ListRequest, resp *validator.ListResponse) {
	v.check(ctx, req.ConfigValue, &resp.Diagnostics)
}

func (v requiredInConfigValidator) ValidateMap(ctx context.Context, req validator.MapRequest, resp *validator.MapResponse) {
	v.check(ctx, req.ConfigValue, &resp.Diagnostics)
}
