package provider

import (
	"context"
	"encoding/json"
	"maps"
	"reflect"
	"slices"
	"strconv"
	"strings"

	"github.com/cockroachdb/errors"
	"github.com/hashicorp/terraform-plugin-framework-jsontypes/jsontypes"
	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/path"
	rschema "github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-go/tftypes"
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

// jsonObject refuses JSON other than an object, null included, and an object
// with a number that would not read back as written, which fails the apply.
func jsonObject() jsonObjectValidator { return jsonObjectValidator{} }

type jsonObjectValidator struct{}

func (jsonObjectValidator) Description(context.Context) string { return "must be a JSON object" }

func (v jsonObjectValidator) MarkdownDescription(ctx context.Context) string {
	return v.Description(ctx)
}

func (v jsonObjectValidator) ValidateString(ctx context.Context, req validator.StringRequest, resp *validator.StringResponse) {
	if req.ConfigValue.IsNull() || req.ConfigValue.IsUnknown() {
		return
	}

	text := req.ConfigValue.ValueString()
	decoded, err := decodeSpecJSON(text)

	if err != nil && json.Valid([]byte(text)) {
		resp.Diagnostics.AddAttributeError(req.Path, "Unsupported JSON number",
			"The value holds a number outside the range of a 64-bit float. Write it as a string.")

		return
	}

	object, _ := decoded.(map[string]any)
	if err != nil || object == nil {
		resp.Diagnostics.AddAttributeError(req.Path, "Invalid JSON object", "The value "+v.Description(ctx)+".")

		return
	}

	encoded, err := throughFloat64(object)
	if err != nil {
		resp.Diagnostics.AddAttributeError(req.Path, "Invalid JSON object", err.Error())

		return
	}

	same, diags := jsontypes.NewNormalizedValue(text).StringSemanticEquals(ctx, jsontypes.NewNormalizedValue(string(encoded)))
	resp.Diagnostics.Append(diags...)

	if !same {
		resp.Diagnostics.AddAttributeError(req.Path, "Unsupported JSON number",
			"The value holds a number that would not read back as written, which fails the apply. Write 1000000 instead of "+
				"1e6 or 1000000.0. Round a long fraction to 15 significant digits, for example with "+
				"tonumber(format(\"%.15g\", 2/3)). Write 1e-7 instead of 0.0000001, in JSON text, because jsonencode "+
				"writes the long form. Write a whole number beyond 9007199254740992 in either direction as a string.")
	}
}

// throughFloat64 encodes value with every number read as a float64, as the
// provider sends some specs and the API server returns the others.
func throughFloat64(value any) ([]byte, error) {
	sent, err := json.Marshal(value)
	if err != nil {
		return nil, errors.Wrap(err, "encode JSON")
	}

	var held any
	if err := json.Unmarshal(sent, &held); err != nil {
		return nil, errors.Wrap(err, "decode JSON")
	}

	returned, err := json.Marshal(held)

	return returned, errors.Wrap(err, "encode JSON")
}

// replacesAStoredValue is RequiresReplaceIfConfigured for an immutable
// attribute with an API default. The server returns one on every read, so a null
// in state means that no refresh has read it since the provider got the
// attribute. The plan cannot tell then whether the value changes, and an update
// stops when the object holds another one.
func replacesAStoredValue() immutableString {
	const description = "replaces the object when the configured value differs from a stored one"

	return immutableString{stringplanmodifier.RequiresReplaceIf(
		func(_ context.Context, req planmodifier.StringRequest, resp *stringplanmodifier.RequiresReplaceIfFuncResponse) {
			resp.RequiresReplace = !req.StateValue.IsNull() && !req.ConfigValue.IsNull()
		}, description, description)}
}

// immutableString marks an attribute whose planned value unplannedValues
// compares with the live one when state holds none.
type immutableString struct{ planmodifier.String }

// clearWhenLeftOut is for an attribute without a schema default that is
// computed only below an optional and computed block. Left out of a configured
// block while state holds a value, it plans unknown when private state records
// that the configuration set the attribute, so the update leaves the key out
// and the server clears it, and keeps the stored value otherwise.
func clearWhenLeftOut() clearWhenLeftOutModifier { return clearWhenLeftOutModifier{} }

type clearWhenLeftOutModifier struct{}

func (clearWhenLeftOutModifier) Description(context.Context) string {
	return "plans unknown for a configured value left out of a configured block and keeps any other stored value"
}

func (m clearWhenLeftOutModifier) MarkdownDescription(ctx context.Context) string {
	return m.Description(ctx)
}

type privateGetter interface {
	GetKey(ctx context.Context, key string) ([]byte, diag.Diagnostics)
}

// decide reports whether to clear or to keep the stored value; neither when
// the configuration sets the attribute, state holds none or the block is not
// configured.
func (clearWhenLeftOutModifier) decide(
	ctx context.Context,
	config tfsdk.Config,
	private privateGetter,
	attributePath path.Path,
	configValue, stateValue attr.Value,
) (bool, bool) {
	if !configValue.IsNull() || stateValue.IsNull() || stateValue.IsUnknown() {
		return false, false
	}

	var block types.Object
	if diags := config.GetAttribute(ctx, attributePath.ParentPath(), &block); diags.HasError() || block.IsNull() || block.IsUnknown() {
		return false, false
	}

	configured := wasConfigured(ctx, private, attributePath)

	return configured, !configured
}

func wasConfigured(ctx context.Context, private privateGetter, attributePath path.Path) bool {
	data, diags := private.GetKey(ctx, configuredPathsKey)

	var paths []string
	if diags.HasError() || json.Unmarshal(data, &paths) != nil {
		return false
	}

	return slices.Contains(paths, attributePath.String())
}

func (m clearWhenLeftOutModifier) PlanModifyString(ctx context.Context, req planmodifier.StringRequest, resp *planmodifier.StringResponse) {
	if unset, keep := m.decide(ctx, req.Config, req.Private, req.Path, req.ConfigValue, req.StateValue); unset {
		resp.PlanValue = types.StringUnknown()
	} else if keep {
		resp.PlanValue = req.StateValue
	}
}

func (m clearWhenLeftOutModifier) PlanModifyInt64(ctx context.Context, req planmodifier.Int64Request, resp *planmodifier.Int64Response) {
	if unset, keep := m.decide(ctx, req.Config, req.Private, req.Path, req.ConfigValue, req.StateValue); unset {
		resp.PlanValue = types.Int64Unknown()
	} else if keep {
		resp.PlanValue = req.StateValue
	}
}

func (m clearWhenLeftOutModifier) PlanModifyFloat64(ctx context.Context, req planmodifier.Float64Request, resp *planmodifier.Float64Response) {
	if unset, keep := m.decide(ctx, req.Config, req.Private, req.Path, req.ConfigValue, req.StateValue); unset {
		resp.PlanValue = types.Float64Unknown()
	} else if keep {
		resp.PlanValue = req.StateValue
	}
}

func (m clearWhenLeftOutModifier) PlanModifyBool(ctx context.Context, req planmodifier.BoolRequest, resp *planmodifier.BoolResponse) {
	if unset, keep := m.decide(ctx, req.Config, req.Private, req.Path, req.ConfigValue, req.StateValue); unset {
		resp.PlanValue = types.BoolUnknown()
	} else if keep {
		resp.PlanValue = req.StateValue
	}
}

func (m clearWhenLeftOutModifier) PlanModifyList(ctx context.Context, req planmodifier.ListRequest, resp *planmodifier.ListResponse) {
	if unset, keep := m.decide(ctx, req.Config, req.Private, req.Path, req.ConfigValue, req.StateValue); unset {
		resp.PlanValue = types.ListUnknown(req.PlanValue.ElementType(ctx))
	} else if keep {
		resp.PlanValue = req.StateValue
	}
}

func (m clearWhenLeftOutModifier) PlanModifyMap(ctx context.Context, req planmodifier.MapRequest, resp *planmodifier.MapResponse) {
	if unset, keep := m.decide(ctx, req.Config, req.Private, req.Path, req.ConfigValue, req.StateValue); unset {
		resp.PlanValue = types.MapUnknown(req.PlanValue.ElementType(ctx))
	} else if keep {
		resp.PlanValue = req.StateValue
	}
}

func (m clearWhenLeftOutModifier) PlanModifyObject(ctx context.Context, req planmodifier.ObjectRequest, resp *planmodifier.ObjectResponse) {
	if unset, keep := m.decide(ctx, req.Config, req.Private, req.Path, req.ConfigValue, req.StateValue); unset {
		resp.PlanValue = types.ObjectUnknown(req.PlanValue.AttributeTypes(ctx))
	} else if keep {
		resp.PlanValue = req.StateValue
	}
}

// limitName makes a plan that creates an object refuse a name longer than
// limit. A replacement counts: Terraform plans its create without a prior
// state. An existing object with a longer name keeps planning, because the API
// checks the length only on create.
func limitName(attribute rschema.Attribute, limit int) rschema.Attribute {
	name, ok := attribute.(rschema.StringAttribute)
	if !ok || slices.Contains(name.PlanModifiers, planmodifier.String(nameLimit(limit))) {
		return attribute
	}

	name.MarkdownDescription += " " + nameLimit(limit).sentence()
	name.PlanModifiers = append(name.PlanModifiers, nameLimit(limit))

	return name
}

type nameLimit int

func (l nameLimit) sentence() string {
	return "At most " + strconv.Itoa(int(l)) + " characters for a new object."
}

func (l nameLimit) Description(context.Context) string { return l.sentence() }

func (l nameLimit) MarkdownDescription(context.Context) string { return l.sentence() }

func (l nameLimit) PlanModifyString(_ context.Context, req planmodifier.StringRequest, resp *planmodifier.StringResponse) {
	if length := len(req.PlanValue.ValueString()); req.State.Raw.IsNull() && length > int(l) {
		resp.Diagnostics.AddAttributeError(req.Path, "Name too long", "The Cozystack API creates this object only with a name of at most "+
			strconv.Itoa(int(l))+" characters, and "+strconv.Quote(req.PlanValue.ValueString())+" has "+strconv.Itoa(length)+".")
	}
}

// emptyWhenLeftOut is for an optional and computed map or list whose entries
// grant access: left out of the configuration, it plans an empty one, so a create
// sends one that the installation defaults do not fill, and an update shows
// whose access it revokes. A null in the state of an existing object stays
// alone, because a plan over it cannot show the live entries. A list inside a
// block that the configuration leaves out keeps its stored value.
func emptyWhenLeftOut() emptyWhenLeftOutModifier { return emptyWhenLeftOutModifier{} }

type emptyWhenLeftOutModifier struct{}

func (emptyWhenLeftOutModifier) Description(context.Context) string {
	return "plans an empty value when the configuration leaves the attribute out"
}

func (m emptyWhenLeftOutModifier) MarkdownDescription(ctx context.Context) string {
	return m.Description(ctx)
}

func (emptyWhenLeftOutModifier) PlanModifyMap(ctx context.Context, req planmodifier.MapRequest, resp *planmodifier.MapResponse) {
	if req.ConfigValue.IsNull() && (req.State.Raw.IsNull() || !req.StateValue.IsNull()) {
		resp.PlanValue = types.MapValueMust(req.StateValue.ElementType(ctx), map[string]attr.Value{})
	}
}

func (emptyWhenLeftOutModifier) PlanModifyList(ctx context.Context, req planmodifier.ListRequest, resp *planmodifier.ListResponse) {
	if !req.ConfigValue.IsNull() {
		return
	}

	if len(req.Path.Steps()) > 1 && !configuresParent(ctx, req.Config, req.Path) {
		return
	}

	if req.State.Raw.IsNull() || !req.StateValue.IsNull() {
		resp.PlanValue = types.ListValueMust(req.StateValue.ElementType(ctx), []attr.Value{})
	}
}

// nullWhenLeftOut is for a nested flag, a list or an object of lists that grants
// access and that the API leaves out while it is unset: a configured parent
// without it plans null, so the update leaves the key out. Below a parent the
// configuration leaves out it keeps its stored value. A stored value that
// grants nothing is no reason for an update.
func nullWhenLeftOut() nullWhenLeftOutModifier { return nullWhenLeftOutModifier{} }

// emptyObjectWhenLeftOut is nullWhenLeftOut for an object that the API or the
// chart needs in every entry: it plans the object without values.
func emptyObjectWhenLeftOut() nullWhenLeftOutModifier { return nullWhenLeftOutModifier{empty: true} }

type nullWhenLeftOutModifier struct{ empty bool }

// plansEmptyObject reports whether attribute carries emptyObjectWhenLeftOut.
func plansEmptyObject(attribute any) bool {
	object, ok := attribute.(rschema.SingleNestedAttribute)

	return ok && slices.Contains(object.PlanModifiers, planmodifier.Object(emptyObjectWhenLeftOut()))
}

func (m nullWhenLeftOutModifier) Description(context.Context) string {
	if m.empty {
		return "plans an empty object when a configured parent leaves the attribute out"
	}

	return "plans null when a configured parent leaves the attribute out"
}

func (m nullWhenLeftOutModifier) MarkdownDescription(ctx context.Context) string {
	return m.Description(ctx)
}

func (nullWhenLeftOutModifier) PlanModifyBool(ctx context.Context, req planmodifier.BoolRequest, resp *planmodifier.BoolResponse) {
	if req.ConfigValue.IsNull() && configuresParent(ctx, req.Config, req.Path) && (resp.PlanValue.IsUnknown() || resp.PlanValue.ValueBool()) {
		resp.PlanValue = types.BoolNull()
	}
}

func (nullWhenLeftOutModifier) PlanModifyList(ctx context.Context, req planmodifier.ListRequest, resp *planmodifier.ListResponse) {
	if req.ConfigValue.IsNull() && configuresParent(ctx, req.Config, req.Path) && (resp.PlanValue.IsUnknown() || len(resp.PlanValue.Elements()) > 0) {
		resp.PlanValue = types.ListNull(req.PlanValue.ElementType(ctx))
	}
}

func (m nullWhenLeftOutModifier) PlanModifyObject(ctx context.Context, req planmodifier.ObjectRequest, resp *planmodifier.ObjectResponse) {
	if !req.ConfigValue.IsNull() || !configuresParent(ctx, req.Config, req.Path) {
		return
	}

	grants := func(value attr.Value) bool {
		list, _ := value.(types.List)

		return value.IsUnknown() || len(list.Elements()) > 0
	}

	if !resp.PlanValue.IsUnknown() && !slices.ContainsFunc(slices.Collect(maps.Values(resp.PlanValue.Attributes())), grants) {
		return
	}

	attributes := req.PlanValue.AttributeTypes(ctx)
	resp.PlanValue = types.ObjectNull(attributes)

	if m.empty {
		values := make(map[string]attr.Value, len(attributes))
		for name, valueType := range attributes {
			values[name] = nullOf(ctx, valueType)
		}

		resp.PlanValue = types.ObjectValueMust(attributes, values)
	}
}

// falseWhenLeftOut is for a switch that grants access inside a block: a
// configured block without it plans false. A schema default would also plan
// false for a stored block that the configuration leaves out.
func falseWhenLeftOut() falseWhenLeftOutModifier { return falseWhenLeftOutModifier{} }

type falseWhenLeftOutModifier struct{}

func (falseWhenLeftOutModifier) Description(context.Context) string {
	return "plans false when a configured block leaves the attribute out"
}

func (m falseWhenLeftOutModifier) MarkdownDescription(ctx context.Context) string {
	return m.Description(ctx)
}

func (falseWhenLeftOutModifier) PlanModifyBool(ctx context.Context, req planmodifier.BoolRequest, resp *planmodifier.BoolResponse) {
	if req.ConfigValue.IsNull() && configuresParent(ctx, req.Config, req.Path) {
		resp.PlanValue = types.BoolValue(false)
	}
}

// defaultsWhenLeftOut is for a block that grants access and whose fields all
// have an API default: whatever the configuration leaves out of it, or the whole
// block, is planned as that default. A field that is null in the state of an
// existing object stays alone, as with emptyWhenLeftOut. The parameter is the
// block of defaults as JSON.
func defaultsWhenLeftOut(block string) defaultsWhenLeftOutModifier {
	return defaultsWhenLeftOutModifier{block}
}

type defaultsWhenLeftOutModifier struct{ block string }

func (defaultsWhenLeftOutModifier) Description(context.Context) string {
	return "plans the API default of each field that the configuration leaves out"
}

func (m defaultsWhenLeftOutModifier) MarkdownDescription(ctx context.Context) string {
	return m.Description(ctx)
}

func (m defaultsWhenLeftOutModifier) PlanModifyObject(ctx context.Context, req planmodifier.ObjectRequest, resp *planmodifier.ObjectResponse) {
	var stored attr.Value
	if !req.State.Raw.IsNull() {
		stored = req.StateValue
	}

	block, err := decodeSpecJSON(m.block)
	if err != nil {
		resp.Diagnostics.AddAttributeError(req.Path, "Invalid defaults", err.Error())

		return
	}

	defaults := blockOfDefaults(ctx, block, req.PlanValue.Type(ctx), &resp.Diagnostics)
	if resp.Diagnostics.HasError() {
		return
	}

	resp.PlanValue, _ = withDefaults(ctx, req.ConfigValue, stored, defaults).(types.Object)
}

func blockOfDefaults(ctx context.Context, raw any, valueType attr.Type, diags *diag.Diagnostics) attr.Value {
	blockType, isBlock := valueType.(types.ObjectType)
	if !isBlock {
		return flattenSpecValue(ctx, raw, valueType, "", nil, diags)
	}

	fields, _ := raw.(map[string]any)
	values := make(map[string]attr.Value, len(blockType.AttrTypes))

	for name, fieldType := range blockType.AttrTypes {
		values[name] = blockOfDefaults(ctx, fields[name], fieldType, diags)
	}

	return types.ObjectValueMust(blockType.AttrTypes, values)
}

// withDefaults returns configured with its default in place of every null in it
// that is not null in stored too. A nil stored value has no object in state.
func withDefaults(ctx context.Context, configured, stored, defaults attr.Value) attr.Value {
	left := configured == nil || configured.IsNull()

	switch {
	case !left && configured.IsUnknown():
		return configured
	case left && stored != nil && stored.IsNull():
		return nullOf(ctx, defaults.Type(ctx))
	}

	block, isBlock := defaults.(types.Object)
	if !isBlock {
		if left {
			return defaults
		}

		return configured
	}

	configuredBlock, _ := configured.(types.Object)
	storedBlock, _ := stored.(types.Object)
	values := block.Attributes()

	for name, value := range values {
		var held attr.Value

		if stored != nil {
			held = storedBlock.Attributes()[name]
			if held == nil {
				held = nullOf(ctx, value.Type(ctx))
			}
		}

		values[name] = withDefaults(ctx, configuredBlock.Attributes()[name], held, value)
	}

	return types.ObjectValueMust(block.AttributeTypes(ctx), values)
}

// nullOf returns the null of a type of this provider or the framework, which
// all have one.
func nullOf(ctx context.Context, valueType attr.Type) attr.Value {
	value, _ := valueType.ValueFromTerraform(ctx, tftypes.NewValue(valueType.TerraformType(ctx), nil))

	return value
}

// configuresParent reports whether the configuration sets the object that
// holds the attribute at attributePath.
func configuresParent(ctx context.Context, config tfsdk.Config, attributePath path.Path) bool {
	var parent types.Object
	diags := config.GetAttribute(ctx, attributePath.ParentPath(), &parent)

	return !diags.HasError() && !parent.IsNull() && !parent.IsUnknown()
}

// configuredPathsKey names the private state entry in which Create and Update
// record the clearWhenLeftOut attributes the configuration sets.
const configuredPathsKey = "configured"

type privateSetter interface {
	SetKey(ctx context.Context, key string, value []byte) diag.Diagnostics
}

// writeConfiguredPaths records the clearWhenLeftOut attributes the
// configuration sets, for a schema that has any.
func writeConfiguredPaths(ctx context.Context, config tfsdk.Config, private privateSetter, diags *diag.Diagnostics) {
	schema, ok := config.Schema.(rschema.Schema)
	if !ok || !hasClearWhenLeftOut(schema.Attributes) || private == nil || reflect.ValueOf(private).IsNil() {
		return
	}

	encoded, err := encodeConfiguredPaths(configuredPaths(ctx, config, schema.Attributes, path.Empty()))
	if err != nil {
		diags.AddError("Private state", err.Error())

		return
	}

	diags.Append(private.SetKey(ctx, configuredPathsKey, encoded)...)
}

func encodeConfiguredPaths(paths []string) ([]byte, error) {
	encoded, err := json.Marshal(slices.Sorted(slices.Values(paths)))

	return encoded, errors.Wrap(err, "encode the configured paths")
}

func configuredPaths(ctx context.Context, config tfsdk.Config, attributes map[string]rschema.Attribute, parent path.Path) []string {
	paths := []string{}

	for name, attribute := range attributes {
		attributePath := parent.AtName(name)

		var value attr.Value
		if diags := config.GetAttribute(ctx, attributePath, &value); diags.HasError() || value == nil || value.IsNull() || value.IsUnknown() {
			continue
		}

		if carriesClearWhenLeftOut(attribute) {
			paths = append(paths, attributePath.String())
		}

		switch nested := attribute.(type) {
		case rschema.SingleNestedAttribute:
			paths = append(paths, configuredPaths(ctx, config, nested.Attributes, attributePath)...)
		case rschema.MapNestedAttribute:
			entries, _ := value.(types.Map)
			for key := range entries.Elements() {
				paths = append(paths, configuredPaths(ctx, config, nested.NestedObject.Attributes, attributePath.AtMapKey(key))...)
			}
		}
	}

	return paths
}

func hasClearWhenLeftOut(attributes map[string]rschema.Attribute) bool {
	for _, attribute := range attributes {
		found := carriesClearWhenLeftOut(attribute)

		switch nested := attribute.(type) {
		case rschema.SingleNestedAttribute:
			found = found || hasClearWhenLeftOut(nested.Attributes)
		case rschema.MapNestedAttribute:
			found = found || hasClearWhenLeftOut(nested.NestedObject.Attributes)
		}

		if found {
			return true
		}
	}

	return false
}

func carriesClearWhenLeftOut(attribute rschema.Attribute) bool {
	return carriesModifier[clearWhenLeftOutModifier](attribute)
}

// carriesModifier reports whether a schema attribute has a plan modifier of
// type M.
func carriesModifier[M any](attribute any) bool {
	modifiers := reflect.ValueOf(attribute).FieldByName("PlanModifiers")
	if !modifiers.IsValid() {
		return false
	}

	for i := range modifiers.Len() {
		if _, ok := reflect.TypeAssert[M](modifiers.Index(i)); ok {
			return true
		}
	}

	return false
}
