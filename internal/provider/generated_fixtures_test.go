package provider

import (
	"context"
	"encoding/json"
	"reflect"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	rschema "github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-go/tftypes"
)

// schemaBlock is the value of the block at names in schema, with values where
// given and null elsewhere.
func schemaBlock(schema rschema.Schema, values map[string]attr.Value, names ...string) types.Object {
	ctx := context.Background()
	typ, _ := schema.Attributes[names[0]].GetType().(types.ObjectType)

	for _, name := range names[1:] {
		typ, _ = typ.AttrTypes[name].(types.ObjectType)
	}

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

// withoutComputedValues resets every field of spec, a pointer to a generated
// spec struct, whose attribute schema marks computed.
func withoutComputedValues(schema rschema.Schema, spec any) {
	fields := reflect.ValueOf(spec).Elem()
	for i := range fields.NumField() {
		if schema.Attributes[fields.Type().Field(i).Tag.Get("tfsdk")].IsComputed() {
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
