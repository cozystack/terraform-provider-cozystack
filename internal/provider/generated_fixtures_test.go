package provider

import (
	"context"
	"encoding/json"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	rschema "github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/defaults"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-go/tftypes"
)

const (
	attrReplicas  = "replicas"
	attrResources = "resources"
	attrCPU       = "cpu"
	attrMemory    = "memory"
)

// objectWithNulls is an object of typ with values where given and null
// elsewhere.
func objectWithNulls(typ types.ObjectType, values map[string]attr.Value) types.Object {
	ctx := context.Background()
	attributes := map[string]attr.Value{}

	for name, attributeType := range typ.AttrTypes {
		value, set := values[name]
		if !set {
			value, _ = attributeType.ValueFromTerraform(ctx, tftypes.NewValue(attributeType.TerraformType(ctx), nil))
		}

		attributes[name] = value
	}

	return types.ObjectValueMust(typ.AttrTypes, attributes)
}

// schemaBlock is the value of the block at names in schema, with values where
// given and null elsewhere.
func schemaBlock(schema rschema.Schema, values map[string]attr.Value, names ...string) types.Object {
	typ, _ := schema.Attributes[names[0]].GetType().(types.ObjectType)

	for _, name := range names[1:] {
		typ, _ = typ.AttrTypes[name].(types.ObjectType)
	}

	return objectWithNulls(typ, values)
}

// schemaObjects is the value of the top-level list of objects name in schema,
// one element per map, with values where given and null elsewhere.
func schemaObjects(schema rschema.Schema, name string, elements ...map[string]attr.Value) types.List {
	listType, _ := schema.Attributes[name].GetType().(types.ListType)
	elementType, _ := listType.ElemType.(types.ObjectType)
	values := make([]attr.Value, 0, len(elements))

	for _, element := range elements {
		values = append(values, objectWithNulls(elementType, element))
	}

	return types.ListValueMust(elementType, values)
}

// schemaEntries is schemaObjects for a map of objects.
func schemaEntries(schema rschema.Schema, name string, entries map[string]map[string]attr.Value) types.Map {
	mapType, _ := schema.Attributes[name].GetType().(types.MapType)
	elementType, _ := mapType.ElemType.(types.ObjectType)
	values := make(map[string]attr.Value, len(entries))

	for key, entry := range entries {
		values[key] = objectWithNulls(elementType, entry)
	}

	return types.MapValueMust(elementType, values)
}

// storedBlockWithout is the top-level block name of stored with the attributes
// left out, as a configured block that does not set them.
func storedBlockWithout(schema rschema.Schema, stored types.Object, name string, left ...string) types.Object {
	attributes := stored.Attributes()
	for _, attribute := range left {
		delete(attributes, attribute)
	}

	return schemaBlock(schema, attributes, name)
}

// computedChildren lists, for each top-level block of schema, its computed
// children and those of them that clear when a configured block leaves them
// out.
func computedChildren(schema rschema.Schema) (map[string][]string, map[string][]string) {
	computed, cleared := map[string][]string{}, map[string][]string{}

	for name, attribute := range schema.Attributes {
		block, ok := attribute.(rschema.SingleNestedAttribute)
		if !ok {
			continue
		}

		for child, nested := range block.Attributes {
			if nested.IsComputed() {
				computed[name] = append(computed[name], child)
			}

			if carriesClearWhenLeftOut(nested) {
				cleared[name] = append(cleared[name], child)
			}
		}
	}

	return computed, cleared
}

func specFields(spec any) map[string]reflect.Value {
	fields := reflect.ValueOf(spec).Elem()
	out := map[string]reflect.Value{}

	for i := range fields.NumField() {
		out[fields.Type().Field(i).Tag.Get("tfsdk")] = fields.Field(i)
	}

	return out
}

// withBlocksLeftOut sets each top-level block of config, a pointer to a
// generated spec struct, to the block of stored without its computed children,
// as a configured block that sets none of them.
func withBlocksLeftOut(schema rschema.Schema, config, stored any) {
	computed, _ := computedChildren(schema)
	configFields, storedFields := specFields(config), specFields(stored)

	for name, children := range computed {
		block, _ := storedFields[name].Interface().(types.Object)
		configFields[name].Set(reflect.ValueOf(storedBlockWithout(schema, block, name, children...)))
	}
}

// withNullClearedBlocks sets each top-level block of spec, a pointer to a
// generated spec struct, that has a child clearing when left out to a block of
// nulls.
func withNullClearedBlocks(schema rschema.Schema, spec any) {
	_, cleared := computedChildren(schema)
	fields := specFields(spec)

	for name := range cleared {
		fields[name].Set(reflect.ValueOf(schemaBlock(schema, nil, name)))
	}
}

// withoutClearedKeys deletes from spec, an expanded spec, the children that
// clear when a configured block leaves them out.
func withoutClearedKeys(schema rschema.Schema, keys map[string]string, spec map[string]any) {
	_, cleared := computedChildren(schema)

	for name, children := range cleared {
		block, _ := spec[keys[name]].(map[string]any)
		for _, child := range children {
			delete(block, keys[name+"."+child])
		}
	}
}

// emptyCollectionsSpec is a spec with an empty list or object under the key
// of every top-level list, map or object of spec, a pointer to a generated
// spec struct.
func emptyCollectionsSpec(schema rschema.Schema, keys map[string]string, spec any) map[string]any {
	out := map[string]any{}

	for name := range specFields(spec) {
		switch schema.Attributes[name].GetType().(type) {
		case types.ListType:
			out[keys[name]] = []any{}
		case types.MapType, types.ObjectType:
			out[keys[name]] = map[string]any{}
		}
	}

	return out
}

// withKeptElementValues copies into each element of configured, the expanded
// list name of a configuration, the values its list modifier keeps from the
// one stored element with the same key, where the element leaves them out.
func withKeptElementValues(schema rschema.Schema, keys map[string]string, name string, configured, stored []any) {
	list, _ := schema.Attributes[name].(rschema.ListNestedAttribute)

	for _, modifier := range list.PlanModifiers {
		keyed, ok := modifier.(keepStoredElements)
		if !ok {
			continue
		}

		for _, entry := range configured {
			element, _ := entry.(map[string]any)

			var matches []map[string]any

			for _, candidate := range stored {
				match, _ := candidate.(map[string]any)
				if slices.IndexFunc(keyed.keys, func(key string) bool {
					return element[keys[name+"."+key]] != match[keys[name+"."+key]]
				}) < 0 {
					matches = append(matches, match)
				}
			}

			if len(matches) != 1 {
				continue
			}

			for _, kept := range keyed.kept {
				copySpecValue(element, matches[0], specPath(keys, name, kept))
			}
		}
	}
}

// specPath is the spec keys of the dotted Terraform path below the top-level
// attribute name.
func specPath(keys map[string]string, name, dotted string) []string {
	parts := strings.Split(dotted, ".")
	out := make([]string, 0, len(parts))

	for i := range parts {
		out = append(out, keys[name+"."+strings.Join(parts[:i+1], ".")])
	}

	return out
}

// copySpecValue sets the value at path in to the one in from, unless to holds
// one already or from holds none.
func copySpecValue(to, from map[string]any, path []string) {
	value, ok := from[path[0]]
	if !ok {
		return
	}

	if len(path) == 1 {
		if _, set := to[path[0]]; !set {
			to[path[0]] = value
		}

		return
	}

	inner, ok := value.(map[string]any)
	if !ok {
		return
	}

	target, ok := to[path[0]].(map[string]any)

	if !ok {
		target = map[string]any{}
		to[path[0]] = target
	}

	copySpecValue(target, inner, path[1:])
}

// withTypedNullsIn sets every unset attribute of model to a null of its type in
// schema, as a plan or state read does.
func withTypedNullsIn(ctx context.Context, schema rschema.Schema, model any) {
	attributeTypes := map[string]attr.Type{}
	for name, attribute := range schema.Attributes {
		attributeTypes[name] = attribute.GetType()
	}

	if err := fillUnset(ctx, reflect.ValueOf(model).Elem(), attributeTypes); err != nil {
		panic(err)
	}
}

// planDefaultWhenLeftOut is the value that attribute plans over a stored one
// when the configuration leaves it out, or nil.
func planDefaultWhenLeftOut(attribute rschema.Attribute) attr.Value {
	ctx := context.Background()

	switch typed := attribute.(type) {
	case rschema.BoolAttribute:
		if typed.Default != nil {
			var resp defaults.BoolResponse

			typed.Default.DefaultBool(ctx, defaults.BoolRequest{}, &resp)

			return resp.PlanValue
		}
	case rschema.StringAttribute:
		if typed.Default != nil {
			var resp defaults.StringResponse

			typed.Default.DefaultString(ctx, defaults.StringRequest{}, &resp)

			return resp.PlanValue
		}
	case rschema.ListNestedAttribute:
		if slices.Contains(typed.PlanModifiers, planmodifier.List(emptyWhenLeftOut())) {
			elementType, _ := typed.GetType().(types.ListType)

			return types.ListValueMust(elementType.ElemType, []attr.Value{})
		}
	case rschema.SingleNestedAttribute:
		for _, modifier := range typed.PlanModifiers {
			if defaults, ok := modifier.(defaultsWhenLeftOutModifier); ok {
				resp := planmodifier.ObjectResponse{}
				blockType, _ := typed.GetType().(types.ObjectType)
				null := types.ObjectNull(blockType.AttrTypes)

				defaults.PlanModifyObject(ctx, planmodifier.ObjectRequest{ConfigValue: null, PlanValue: null, StateValue: null}, &resp)

				return resp.PlanValue
			}
		}
	}

	return nil
}

// withoutComputedValues resets every field of spec, a pointer to a generated
// spec struct, whose stored value the provider keeps when the configuration
// leaves the attribute out, and every map that it empties.
func withoutComputedValues(schema rschema.Schema, spec any) {
	fields := reflect.ValueOf(spec).Elem()
	for i := range fields.NumField() {
		attribute := schema.Attributes[fields.Type().Field(i).Tag.Get("tfsdk")]
		if attribute.IsComputed() && planDefaultWhenLeftOut(attribute) == nil {
			fields.Field(i).SetZero()
		}
	}
}

// recordedConfiguration is the private state Create records for a
// configuration equal to model.
func recordedConfiguration(t *testing.T, schema rschema.Schema, model any) []byte {
	t.Helper()

	ctx := context.Background()
	config := tfsdk.Config{Schema: schema, Raw: modelRaw(ctx, t, schema, model)}
	recorded := recordedPrivate{}

	var diags diag.Diagnostics

	writeConfiguredPaths(ctx, config, recorded, &diags)

	encoded, err := json.Marshal(map[string][]byte(recorded))
	if err != nil || diags.HasError() {
		t.Fatalf("recorded %v: %v %v", recorded, err, diags)
	}

	return encoded
}
