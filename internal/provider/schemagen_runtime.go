package provider

import (
	"context"
	"slices"
	"strings"

	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
)

// requiredInConfig stands in for Required on an attribute that has to be
// computed because it sits below an optional and computed block. It fails a
// configured object that leaves the attribute out; the framework does not
// validate the attributes of an object that is not configured.
func requiredInConfig() requiredInConfigValidator { return requiredInConfigValidator{} }

type requiredInConfigValidator struct{}

func (requiredInConfigValidator) Description(context.Context) string {
	return "must be set when the enclosing object is configured"
}

func (v requiredInConfigValidator) MarkdownDescription(ctx context.Context) string {
	return v.Description(ctx)
}

func (v requiredInConfigValidator) check(ctx context.Context, at path.Path, value attr.Value, diags *diag.Diagnostics) {
	if value.IsNull() {
		diags.AddAttributeError(at, "Missing required attribute", v.Description(ctx))
	}
}

func (v requiredInConfigValidator) ValidateString(ctx context.Context, req validator.StringRequest, resp *validator.StringResponse) {
	v.check(ctx, req.Path, req.ConfigValue, &resp.Diagnostics)
}

func (v requiredInConfigValidator) ValidateInt64(ctx context.Context, req validator.Int64Request, resp *validator.Int64Response) {
	v.check(ctx, req.Path, req.ConfigValue, &resp.Diagnostics)
}

func (v requiredInConfigValidator) ValidateFloat64(ctx context.Context, req validator.Float64Request, resp *validator.Float64Response) {
	v.check(ctx, req.Path, req.ConfigValue, &resp.Diagnostics)
}

func (v requiredInConfigValidator) ValidateBool(ctx context.Context, req validator.BoolRequest, resp *validator.BoolResponse) {
	v.check(ctx, req.Path, req.ConfigValue, &resp.Diagnostics)
}

func (v requiredInConfigValidator) ValidateObject(ctx context.Context, req validator.ObjectRequest, resp *validator.ObjectResponse) {
	v.check(ctx, req.Path, req.ConfigValue, &resp.Diagnostics)
}

func (v requiredInConfigValidator) ValidateList(ctx context.Context, req validator.ListRequest, resp *validator.ListResponse) {
	v.check(ctx, req.Path, req.ConfigValue, &resp.Diagnostics)
}

func (v requiredInConfigValidator) ValidateMap(ctx context.Context, req validator.MapRequest, resp *validator.MapResponse) {
	v.check(ctx, req.Path, req.ConfigValue, &resp.Diagnostics)
}

// keepStoredElementsByKey keeps stored values in a list of objects, which the
// framework matches to prior state by index. It matches each planned element to
// the stored element with equal key attributes instead. kept names the dotted
// element paths whose stored values it keeps.
func keepStoredElementsByKey(keys []string, kept ...string) keepStoredElements {
	return keepStoredElements{keys: keys, kept: kept}
}

type keepStoredElements struct{ keys, kept []string }

func (m keepStoredElements) Description(context.Context) string {
	return "matches list elements to stored elements by " + strings.Join(m.keys, ", ")
}

func (m keepStoredElements) MarkdownDescription(ctx context.Context) string {
	return m.Description(ctx)
}

func (m keepStoredElements) PlanModifyList(ctx context.Context, req planmodifier.ListRequest, resp *planmodifier.ListResponse) {
	if req.StateValue.IsNull() || req.StateValue.IsUnknown() || req.PlanValue.IsNull() {
		return
	}

	if req.PlanValue.IsUnknown() {
		if req.ConfigValue.IsNull() {
			resp.PlanValue = req.StateValue
		}

		return
	}

	stored := map[string][]attr.Value{}

	for _, element := range req.StateValue.Elements() {
		if key, ok := m.key(element); ok {
			stored[key] = append(stored[key], element)
		}
	}

	configured := req.ConfigValue.Elements()
	elements := make([]attr.Value, 0, len(req.PlanValue.Elements()))

	for index, element := range req.PlanValue.Elements() {
		if key, ok := m.key(element); ok && len(stored[key]) == 1 {
			var config attr.Value
			if index < len(configured) {
				config = configured[index]
			}

			element = m.keepStored(ctx, element, config, stored[key][0], "", &resp.Diagnostics)
		}

		elements = append(elements, element)
	}

	list, diags := types.ListValue(req.PlanValue.ElementType(ctx), elements)
	resp.Diagnostics.Append(diags...)

	if !diags.HasError() {
		resp.PlanValue = list
	}
}

func (m keepStoredElements) key(element attr.Value) (string, bool) {
	object, ok := element.(types.Object)
	if !ok {
		return "", false
	}

	parts := make([]string, 0, len(m.keys))

	for _, name := range m.keys {
		value, found := object.Attributes()[name]
		if !found || value.IsNull() || value.IsUnknown() {
			return "", false
		}

		parts = append(parts, value.String())
	}

	return strings.Join(parts, "\x00"), true
}

// keepStored returns planned with each unknown value at a kept path that the
// configuration leaves null replaced by the non-null stored one, descending
// into objects and maps, whose parts match by name. A nil configured value
// counts as null.
func (m keepStoredElements) keepStored(ctx context.Context, planned, configured, stored attr.Value, dotted string, diags *diag.Diagnostics) attr.Value {
	if stored.IsNull() || stored.IsUnknown() {
		return planned
	}

	if planned.IsUnknown() {
		if (configured == nil || configured.IsNull()) && slices.Contains(m.kept, dotted) {
			return stored
		}

		return planned
	}

	switch plannedValue := planned.(type) {
	case types.Object:
		storedValue, ok := stored.(types.Object)
		if !ok || plannedValue.IsNull() {
			return planned
		}

		configuredValue, _ := configured.(types.Object)
		object, objectDiags := types.ObjectValue(plannedValue.AttributeTypes(ctx), m.keepStoredParts(ctx,
			plannedValue.Attributes(), configuredValue.Attributes(), storedValue.Attributes(), dotted, true, diags))
		diags.Append(objectDiags...)

		return object
	case types.Map:
		storedValue, ok := stored.(types.Map)
		if !ok || plannedValue.IsNull() {
			return planned
		}

		configuredValue, _ := configured.(types.Map)
		mapValue, mapDiags := types.MapValue(plannedValue.ElementType(ctx), m.keepStoredParts(ctx,
			plannedValue.Elements(), configuredValue.Elements(), storedValue.Elements(), dotted, false, diags))
		diags.Append(mapDiags...)

		return mapValue
	}

	return planned
}

// keepStoredParts recurses into the attributes of an object, which extend
// the path, or the entries of a map, which do not.
func (m keepStoredElements) keepStoredParts(
	ctx context.Context,
	planned, configured, stored map[string]attr.Value,
	dotted string,
	attributes bool,
	diags *diag.Diagnostics,
) map[string]attr.Value {
	for name, value := range planned {
		part := dotted
		if attributes {
			part = strings.TrimPrefix(dotted+"."+name, ".")
		}

		if previous, found := stored[name]; found {
			planned[name] = m.keepStored(ctx, value, configured[name], previous, part, diags)
		}
	}

	return planned
}
