package provider

import (
	"context"
	"reflect"
	"slices"
	"strings"

	"github.com/cockroachdb/errors"
	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	rschema "github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-framework/types"
)

// generatedSpec is implemented by the model of a Kind whose spec attributes
// are generated.
type generatedSpec interface {
	// specKeys maps the dotted path of each attribute to its spec key.
	specKeys() map[string]string
	// specDefaults lists the dotted paths for which the API has a default.
	specDefaults() []string
}

// handWrittenSpec is implemented by a generated model with a spec attribute that
// it writes itself, which the check of the generated attributes does not cover.
type handWrittenSpec interface {
	// unplannedLive returns a function that lists the paths of the live values
	// that neither the plan nor state holds.
	unplannedLive(ctx context.Context, state tfsdk.State, diags *diag.Diagnostics) func(live map[string]any) []string
}

var errLiveValueNotRefreshed = errors.New("the object holds a value that the plan was made without; refresh the state and plan again")

// planKnownNulls plans null, on an update, for each attribute without an API
// default that neither the configuration nor state sets. Unknown, it would
// show as a change of its block. State has to hold the enclosing block: a
// block that is null there may never have been read.
func planKnownNulls(ctx context.Context, req resource.ModifyPlanRequest, resp *resource.ModifyPlanResponse, spec generatedSpec) {
	if !plansUpdate(req) {
		return
	}

	defaults := spec.specDefaults()

	for name := range spec.specKeys() {
		if strings.Contains(name, ".") {
			continue
		}

		var planned, configured, stored attr.Value

		resp.Diagnostics.Append(resp.Plan.GetAttribute(ctx, path.Root(name), &planned)...)
		resp.Diagnostics.Append(req.Config.GetAttribute(ctx, path.Root(name), &configured)...)
		resp.Diagnostics.Append(req.State.GetAttribute(ctx, path.Root(name), &stored)...)

		if resp.Diagnostics.HasError() {
			return
		}

		settled := withKnownNulls(ctx, resp.Plan.Schema.GetAttributes()[name], planned, configured, stored, name, defaults, &resp.Diagnostics)
		if !settled.Equal(planned) {
			resp.Diagnostics.Append(resp.Plan.SetAttribute(ctx, path.Root(name), settled)...)
		}
	}
}

// withKnownNulls returns planned with the unknown values at and below it set to
// null as planKnownNulls describes. A nil stored value has no enclosing block
// in state; a nil configured value counts as null.
func withKnownNulls(
	ctx context.Context,
	attribute any,
	planned, configured, stored attr.Value,
	dotted string,
	defaults []string,
	diags *diag.Diagnostics,
) attr.Value {
	if stored == nil {
		return planned
	}

	if unsetIn(planned, configured, stored) && !slices.Contains(defaults, dotted) {
		return nullOf(ctx, planned.Type(ctx))
	}

	if planned.IsUnknown() || planned.IsNull() || stored.IsNull() {
		return planned
	}

	settled, partDiags := partsWithKnownNulls(ctx, attribute, planned, configured, stored, dotted, defaults)
	diags.Append(partDiags...)

	return settled
}

// partsWithKnownNulls is withKnownNulls for the attributes, entries or elements
// of a known value that state holds too.
func partsWithKnownNulls(
	ctx context.Context,
	attribute any,
	planned, configured, stored attr.Value,
	dotted string,
	defaults []string,
) (attr.Value, diag.Diagnostics) {
	var diags diag.Diagnostics

	switch typed := planned.(type) {
	case types.Object:
		block, _ := configured.(types.Object)
		held, _ := stored.(types.Object)
		parts := typed.Attributes()

		for name, part := range parts {
			parts[name] = withKnownNulls(ctx, childAttribute(attribute, name), part,
				block.Attributes()[name], held.Attributes()[name], childPath(dotted, name), defaults, &diags)
		}

		settled, valueDiags := types.ObjectValue(typed.AttributeTypes(ctx), parts)
		diags.Append(valueDiags...)

		return settled, diags
	case types.Map:
		block, _ := configured.(types.Map)
		held, _ := stored.(types.Map)
		entries := typed.Elements()

		for name, entry := range entries {
			entries[name] = withKnownNulls(ctx, attribute, entry, block.Elements()[name], held.Elements()[name], dotted, defaults, &diags)
		}

		settled, valueDiags := types.MapValue(typed.ElementType(ctx), entries)
		diags.Append(valueDiags...)

		return settled, diags
	case types.List:
		block, _ := configured.(types.List)
		held, _ := stored.(types.List)
		configuredElements, elements := block.Elements(), typed.Elements()

		for index, element := range elements {
			elements[index] = withKnownNulls(ctx, attribute, element, elementAt(configuredElements, index), storedElement(attribute, element, held), dotted, defaults, &diags)
		}

		settled, valueDiags := types.ListValue(typed.ElementType(ctx), elements)
		diags.Append(valueDiags...)

		return settled, diags
	}

	return planned, diags
}

// unsetIn reports whether planned is unknown while neither the configuration
// nor state sets the attribute.
func unsetIn(planned, configured, stored attr.Value) bool {
	return planned.IsUnknown() && stored.IsNull() && (configured == nil || configured.IsNull())
}

// refuseUnplannedValues returns a check of the live spec for a value where the
// plan and the state it was made from both hold null, for another value of an
// immutable attribute where state holds null, and for an entry that state lacks
// of a map or a list that the plan keeps as stored. The update would remove or
// change such a value, and the plan did not show it.
func refuseUnplannedValues(
	ctx context.Context,
	config tfsdk.Config,
	plan tfsdk.Plan,
	state tfsdk.State,
	spec generatedSpec,
	diags *diag.Diagnostics,
) func(live map[string]any) error {
	type attributeValues struct{ planned, configured, stored attr.Value }

	keys := spec.specKeys()
	values := map[string]attributeValues{}
	handWritten := func(map[string]any) []string { return nil }

	if own, ok := spec.(handWrittenSpec); ok {
		handWritten = own.unplannedLive(ctx, state, diags)
	}

	for name := range keys {
		if strings.Contains(name, ".") {
			continue
		}

		var planned, configured, stored attr.Value

		diags.Append(plan.GetAttribute(ctx, path.Root(name), &planned)...)
		diags.Append(config.GetAttribute(ctx, path.Root(name), &configured)...)
		diags.Append(state.GetAttribute(ctx, path.Root(name), &stored)...)

		values[name] = attributeValues{planned, configured, stored}
	}

	return func(live map[string]any) error {
		unplanned := handWritten(live)

		for name, value := range values {
			unplanned = append(unplanned, unplannedValues(ctx, plan.Schema.GetAttributes()[name],
				value.planned, value.configured, value.stored, live[keys[name]], path.Root(name), name, keys)...)

			if blockChanged(ctx, plan.Schema.GetAttributes()[name], value.stored, live[keys[name]], name, keys) {
				unplanned = append(unplanned, name)
			}
		}

		if len(unplanned) == 0 {
			return nil
		}

		slices.Sort(unplanned)

		return errors.Wrap(errLiveValueNotRefreshed, strings.Join(unplanned, ", "))
	}
}

// blockChanged reports whether a block that is planned with its defaults holds
// something else on the server than in state: the update would overwrite access
// that the plan did not show. A field that is null in state does not count: an
// update keeps it unless the configuration sets it.
func blockChanged(ctx context.Context, attribute any, stored attr.Value, live any, name string, keys map[string]string) bool {
	block, _ := attribute.(rschema.SingleNestedAttribute)
	followsConfig := slices.ContainsFunc(block.PlanModifiers, func(modifier planmodifier.Object) bool {
		_, ok := modifier.(defaultsWhenLeftOutModifier)

		return ok
	})

	if !followsConfig || stored.IsNull() {
		return false
	}

	var diags diag.Diagnostics

	before, _ := expandSpecValue(ctx, stored, name, keys, &diags)
	now, _ := expandSpecValue(ctx, flattenSpecValue(ctx, live, stored.Type(ctx), name, keys, &diags), name, keys, &diags)

	return diags.HasError() || !holdsStored(now, before)
}

// holdsStored reports whether live has every value of stored.
func holdsStored(live, stored any) bool {
	fields, isMap := stored.(map[string]any)
	if !isMap {
		return reflect.DeepEqual(live, stored)
	}

	current, _ := live.(map[string]any)

	for key, value := range fields {
		if !holdsStored(current[key], value) {
			return false
		}
	}

	return true
}

// unplannedValues lists the paths at and below planned that are null in the
// plan and in state while live has a value there, those of unreadImmutables and
// those of unseenEntries. A nil configured value has no enclosing block or entry
// in the configuration.
func unplannedValues(ctx context.Context, attribute any, planned, configured, stored attr.Value, live any, attributePath path.Path, dotted string, keys map[string]string) []string {
	if stored == nil || live == nil || planned.IsUnknown() {
		return nil
	}

	if stored.IsNull() {
		if planned.IsNull() {
			return []string{attributePath.String()}
		}

		return unreadImmutables(attribute, planned, live, attributePath, dotted, keys)
	}

	if planned.IsNull() {
		return nil
	}

	var out []string

	if keepsEntries(attribute, configured) {
		out = unseenEntries(ctx, attribute, stored, live, attributePath, dotted, keys)
	}

	switch typed := planned.(type) {
	case types.Object:
		block, _ := configured.(types.Object)
		held, _ := stored.(types.Object)
		fields, _ := live.(map[string]any)

		for name, part := range typed.Attributes() {
			child := childPath(dotted, name)
			out = append(out, unplannedValues(ctx, childAttribute(attribute, name), part,
				block.Attributes()[name], held.Attributes()[name], fields[keys[child]], attributePath.AtName(name), child, keys)...)
		}
	case types.Map:
		block, _ := configured.(types.Map)
		held, _ := stored.(types.Map)
		entries, _ := live.(map[string]any)

		for name, entry := range typed.Elements() {
			out = append(out, unplannedValues(ctx, attribute, entry,
				block.Elements()[name], held.Elements()[name], entries[name], attributePath.AtMapKey(name), dotted, keys)...)
		}
	case types.List:
		block, _ := configured.(types.List)
		held, _ := stored.(types.List)
		configuredElements := block.Elements()
		elements, _ := live.([]any)

		for index, element := range typed.Elements() {
			out = append(out, unplannedValues(ctx, attribute, element, elementAt(configuredElements, index), storedElement(attribute, element, held),
				liveElement(ctx, attribute, element, elements, dotted, keys), attributePath.AtListIndex(index), dotted, keys)...)
		}
	}

	return out
}

// keepsEntries reports whether the plan holds the stored entries of attribute
// because the configuration leaves it out and it does not follow the
// configuration.
func keepsEntries(attribute any, configured attr.Value) bool {
	if configured == nil {
		return true
	}

	return configured.IsNull() && !carriesModifier[emptyWhenLeftOutModifier](attribute) && !carriesModifier[nullWhenLeftOutModifier](attribute)
}

// unseenEntries lists the paths of the live map entries that stored lacks, and
// attributePath when stored lacks a live list element.
func unseenEntries(ctx context.Context, attribute any, stored attr.Value, live any, attributePath path.Path, dotted string, keys map[string]string) []string {
	var out []string

	switch held := stored.(type) {
	case types.Map:
		entries, _ := live.(map[string]any)

		for name := range entries {
			if _, seen := held.Elements()[name]; !seen {
				out = append(out, attributePath.AtMapKey(name).String())
			}
		}
	case types.List:
		elements, _ := live.([]any)
		seen := held.Elements()

		for _, element := range elements {
			index := slices.IndexFunc(seen, func(candidate attr.Value) bool {
				return sameElement(ctx, attribute, candidate, element, dotted, keys)
			})
			if index < 0 {
				return []string{attributePath.String()}
			}

			seen = slices.Delete(seen, index, index+1)
		}
	}

	return out
}

// sameElement reports whether live is the list element that value describes: the
// one with its key or, in a list without keys, an equal one.
func sameElement(ctx context.Context, attribute any, value attr.Value, live any, dotted string, keys map[string]string) bool {
	if keyed, ok := elementKeys(attribute); ok {
		return hasKeyOf(ctx, keyed, value, live, dotted, keys)
	}

	return readsAs(ctx, value, live, dotted, keys)
}

// readsAs reports whether a refresh would read live as value. The two are
// compared the way the provider writes them: live can hold what a refresh drops
// or converts, and state can hold another spelling of the same JSON.
func readsAs(ctx context.Context, value attr.Value, live any, dotted string, keys map[string]string) bool {
	var diags diag.Diagnostics

	read, _ := expandSpecValue(ctx, flattenSpecValue(ctx, live, value.Type(ctx), dotted, keys, &diags), dotted, keys, &diags)
	want, _ := expandSpecValue(ctx, value, dotted, keys, &diags)

	return reflect.DeepEqual(want, read)
}

// unreadImmutables lists the paths at and below planned of the immutable
// attributes that state holds no value of and whose planned value differs from
// the live one.
func unreadImmutables(attribute any, planned attr.Value, live any, attributePath path.Path, dotted string, keys map[string]string) []string {
	switch value := planned.(type) {
	case types.Object:
		fields, _ := live.(map[string]any)

		parts := value.Attributes()
		out := make([]string, 0, len(parts))

		for name, part := range parts {
			child := childPath(dotted, name)
			out = append(out, unreadImmutables(childAttribute(attribute, name), part, fields[keys[child]], attributePath.AtName(name), child, keys)...)
		}

		return out
	case types.String:
		text, _ := attribute.(rschema.StringAttribute)
		immutable := slices.ContainsFunc(text.PlanModifiers, func(modifier planmodifier.String) bool {
			_, ok := modifier.(immutableString)

			return ok
		})

		if immutable && value.ValueString() != live {
			return []string{attributePath.String()}
		}
	}

	return nil
}

// childAttribute returns the schema of the attribute name inside a nested
// attribute, or nil.
func childAttribute(attribute any, name string) any {
	switch nested := attribute.(type) {
	case rschema.SingleNestedAttribute:
		return nested.Attributes[name]
	case rschema.MapNestedAttribute:
		return nested.NestedObject.Attributes[name]
	case rschema.ListNestedAttribute:
		return nested.NestedObject.Attributes[name]
	}

	return nil
}

// elementKeys returns the plan modifier that matches the elements of a list to
// the stored ones by key.
func elementKeys(attribute any) (keepStoredElements, bool) {
	list, _ := attribute.(rschema.ListNestedAttribute)

	for _, modifier := range list.PlanModifiers {
		if keyed, ok := modifier.(keepStoredElements); ok {
			return keyed, true
		}
	}

	return keepStoredElements{}, false
}

// elementAt returns the element at index, or nil.
func elementAt(elements []attr.Value, index int) attr.Value {
	if index < len(elements) {
		return elements[index]
	}

	return nil
}

// storedElement returns the one stored element with the key of element, or nil.
func storedElement(attribute any, element attr.Value, stored types.List) attr.Value {
	keyed, ok := elementKeys(attribute)
	if !ok {
		return nil
	}

	want, ok := keyed.key(element)
	if !ok {
		return nil
	}

	var found attr.Value

	for _, candidate := range stored.Elements() {
		if key, ok := keyed.key(candidate); !ok || key != want {
			continue
		}

		if found != nil {
			return nil
		}

		found = candidate
	}

	return found
}

// liveElement returns the one live element with the key of element, or nil.
func liveElement(ctx context.Context, attribute any, element attr.Value, live []any, dotted string, keys map[string]string) any {
	keyed, _ := elementKeys(attribute)

	var found any

	for _, candidate := range live {
		if !hasKeyOf(ctx, keyed, element, candidate, dotted, keys) {
			continue
		}

		if found != nil {
			return nil
		}

		found = candidate
	}

	return found
}

// hasKeyOf reports whether live has the key attributes of element, and lacks those
// that element does not set.
func hasKeyOf(ctx context.Context, keyed keepStoredElements, element attr.Value, live any, dotted string, keys map[string]string) bool {
	object, _ := element.(types.Object)
	fields, _ := live.(map[string]any)

	return !slices.ContainsFunc(keyed.keys, func(name string) bool {
		child := childPath(dotted, name)

		return !readsAs(ctx, object.Attributes()[name], fields[keys[child]], child, keys)
	})
}
