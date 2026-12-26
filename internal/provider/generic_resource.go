package provider

import (
	"context"
	"reflect"
	"slices"

	"github.com/cozystack/terraform-provider-cozystack/internal/client"
	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/datasource"
	dsschema "github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	rschema "github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-go/tftypes"
)

// appResource is the generic managed-resource implementation shared by every
// Cozystack kind. A kind supplies its API descriptor, type-name suffix, schema,
// and model type; all CRUD/import behaviour is handled by the shared helpers.
type appResource[M any, PM planModelPtr[M]] struct {
	res           client.Resource
	typeSuffix    string
	schemaFunc    func() rschema.Schema
	clusterScoped bool
	client        *client.Client
}

// newAppResource builds a resource factory for a namespaced kind.
func newAppResource[M any, PM planModelPtr[M]](
	res client.Resource,
	typeSuffix string,
	schemaFunc func() rschema.Schema,
) func() resource.Resource {
	return func() resource.Resource {
		return &appResource[M, PM]{res: res, typeSuffix: typeSuffix, schemaFunc: schemaFunc}
	}
}

// newClusterResource builds a resource factory for a cluster-scoped kind. It
// behaves like newAppResource but imports by name (no namespace).
func newClusterResource[M any, PM planModelPtr[M]](
	res client.Resource,
	typeSuffix string,
	schemaFunc func() rschema.Schema,
) func() resource.Resource {
	return func() resource.Resource {
		return &appResource[M, PM]{res: res, typeSuffix: typeSuffix, schemaFunc: schemaFunc, clusterScoped: true}
	}
}

func (r *appResource[M, PM]) Metadata(
	_ context.Context,
	req resource.MetadataRequest,
	resp *resource.MetadataResponse,
) {
	resp.TypeName = req.ProviderTypeName + "_" + r.typeSuffix
}

func (r *appResource[M, PM]) Schema(
	_ context.Context,
	_ resource.SchemaRequest,
	resp *resource.SchemaResponse,
) {
	resp.Schema = r.schemaFunc()
}

func (r *appResource[M, PM]) Configure(
	_ context.Context,
	req resource.ConfigureRequest,
	resp *resource.ConfigureResponse,
) {
	r.client = providerClient(req.ProviderData, &resp.Diagnostics)
}

// configValidator is an optional behaviour: a kind whose attributes constrain
// each other in a way no per-attribute validator can express implements it. The
// check runs while the plan is built, which is the only place it is useful for a
// kind with immutable attributes — by default, by the time Create runs, the
// replacement's destroy has already happened.
type configValidator interface {
	validateConfig() diag.Diagnostics
}

func (r *appResource[M, PM]) ValidateConfig(
	ctx context.Context,
	req resource.ValidateConfigRequest,
	resp *resource.ValidateConfigResponse,
) {
	var model M

	resp.Diagnostics.Append(req.Config.Get(ctx, &model)...)

	if resp.Diagnostics.HasError() {
		return
	}

	if validator, ok := any(PM(&model)).(configValidator); ok {
		resp.Diagnostics.Append(validator.validateConfig()...)
	}
}

// planValidator is an optional behaviour: a kind whose attributes constrain
// each other checks them on the planned values, which plan modifiers can take
// from state where the configuration leaves an attribute out. The
// configuration tells an unknown planned value the server fills apart from
// one the configuration does not know yet; the state shows what an update drops.
type planValidator interface {
	validatePlan(ctx context.Context, config tfsdk.Config, state tfsdk.State) diag.Diagnostics
}

func (r *appResource[M, PM]) ModifyPlan(ctx context.Context, req resource.ModifyPlanRequest, resp *resource.ModifyPlanResponse) {
	markComputedUnknownOnUpdate(ctx, req, resp)

	var model M

	if spec, generated := any(PM(&model)).(generatedSpec); generated && !resp.Diagnostics.HasError() {
		markNullsOfLeftOutBlocks(ctx, req, resp)
		planKnownNulls(ctx, req, resp, spec)
	}

	validator, ok := any(PM(&model)).(planValidator)
	if !ok || resp.Diagnostics.HasError() || resp.Plan.Raw.IsNull() {
		return
	}

	resp.Diagnostics.Append(resp.Plan.Get(ctx, &model)...)

	if !resp.Diagnostics.HasError() {
		resp.Diagnostics.Append(validator.validatePlan(ctx, req.Config, req.State)...)
	}
}

// markComputedUnknownOnUpdate covers an update that only a plan modifier
// makes. The framework marks the computed attributes the configuration leaves
// null unknown before the plan modifiers run, and only when the plan already
// differs from state. When such a top-level attribute without a default or a
// plan modifier is still known on an update, this marks it unknown, and every
// computed attribute without a default that a configured object leaves null
// and the plan holds as a known null.
func markComputedUnknownOnUpdate(ctx context.Context, req resource.ModifyPlanRequest, resp *resource.ModifyPlanResponse) {
	if !plansUpdate(req) {
		return
	}

	if markKnownServerAttributes(ctx, req, resp) && !resp.Diagnostics.HasError() {
		markKnownNulls(ctx, req, resp, false)
	}
}

func plansUpdate(req resource.ModifyPlanRequest) bool {
	return !req.State.Raw.IsNull() && !req.Plan.Raw.IsNull() && !req.Plan.Raw.Equal(req.State.Raw)
}

// markNullsOfLeftOutBlocks marks unknown, on an update, the known nulls of
// computed attributes inside a block the configuration leaves out, which a plan
// modifier takes from state whole. As a known null, an attribute with an API
// default would conflict with the value the server fills; planKnownNulls plans
// null again for the others.
func markNullsOfLeftOutBlocks(ctx context.Context, req resource.ModifyPlanRequest, resp *resource.ModifyPlanResponse) {
	if plansUpdate(req) {
		markKnownNulls(ctx, req, resp, true)
	}
}

// markKnownServerAttributes marks unknown each top-level computed attribute
// without a default or a plan modifier that the configuration leaves null and
// the plan still holds as known, and reports whether it found one.
func markKnownServerAttributes(ctx context.Context, req resource.ModifyPlanRequest, resp *resource.ModifyPlanResponse) bool {
	missed := false

	for name, attribute := range req.Plan.Schema.GetAttributes() {
		if !attribute.IsComputed() || hasField(attribute, "Default") || hasField(attribute, "PlanModifiers") {
			continue
		}

		var configured, planned attr.Value

		resp.Diagnostics.Append(req.Config.GetAttribute(ctx, path.Root(name), &configured)...)
		resp.Diagnostics.Append(resp.Plan.GetAttribute(ctx, path.Root(name), &planned)...)

		if configured == nil || !configured.IsNull() || planned == nil || planned.IsUnknown() {
			continue
		}

		missed = true

		resp.Diagnostics.Append(resp.Plan.SetAttribute(ctx, path.Root(name), unknownOf(ctx, attribute.GetType(), &resp.Diagnostics))...)
	}

	return missed
}

// exclusiveMembers is a plan modifier of an object that holds at most one of
// its members.
type exclusiveMembers interface{ exclusiveMembers() }

// besideExclusiveSibling reports whether the attribute belongs to an object of
// which only one member may be set and the plan names another one. Its null is
// then the planned value: an unknown one would take over the live member.
func besideExclusiveSibling(ctx context.Context, plan tfsdk.Plan, attributePath *tftypes.AttributePath) bool {
	parentPath := attributePath.WithoutLastStep()

	parent, err := plan.Schema.AttributeAtTerraformPath(ctx, parentPath)
	if err != nil {
		return false
	}

	object, ok := parent.(rschema.SingleNestedAttribute)
	if !ok || !slices.ContainsFunc(object.PlanModifiers, func(modifier planmodifier.Object) bool {
		_, exclusive := modifier.(exclusiveMembers)

		return exclusive
	}) {
		return false
	}

	found, _, err := tftypes.WalkAttributePath(plan.Raw, parentPath)
	value, isValue := found.(tftypes.Value)

	var members map[string]tftypes.Value
	if err != nil || !isValue || value.As(&members) != nil {
		return false
	}

	for _, member := range members {
		if member.IsKnown() && !member.IsNull() {
			return true
		}
	}

	return false
}

// markKnownNulls marks unknown each known null the plan holds for a computed
// attribute without a default, those inside a block the configuration leaves out
// only with inLeftOutBlocks, and never those beside a set exclusive sibling or
// those that nullWhenLeftOut plans in a configured block. In place of a null
// that emptyObjectWhenLeftOut saw no reason to replace, it plans the object, so
// every update that writes the entry writes the object.
func markKnownNulls(ctx context.Context, req resource.ModifyPlanRequest, resp *resource.ModifyPlanResponse, inLeftOutBlocks bool) {
	marked, err := tftypes.Transform(resp.Plan.Raw, func(attributePath *tftypes.AttributePath, value tftypes.Value) (tftypes.Value, error) {
		if !value.IsNull() || len(attributePath.Steps()) == 0 {
			return value, nil
		}

		attribute, err := req.Plan.Schema.AttributeAtTerraformPath(ctx, attributePath)
		if computed := err == nil && attribute.IsComputed() && !hasField(attribute, "Default"); !computed {
			return value, nil
		}

		// The configuration has no value at a path below a null.
		_, _, err = tftypes.WalkAttributePath(req.Config.Raw, attributePath)
		if leftOut := err != nil; leftOut && !inLeftOutBlocks {
			return value, nil
		} else if !leftOut && plansEmptyObject(attribute) {
			return withUnknownMembers(value), nil
		} else if !leftOut && carriesModifier[nullWhenLeftOutModifier](attribute) {
			return value, nil
		}

		if inEmptiedObject(ctx, req, attributePath) || besideExclusiveSibling(ctx, resp.Plan, attributePath) {
			return value, nil
		}

		return tftypes.NewValue(value.Type(), tftypes.UnknownValue), nil
	})
	if err != nil {
		resp.Diagnostics.AddError("Unknown values", err.Error())

		return
	}

	resp.Plan.Raw = marked
}

// withUnknownMembers returns a known object of the type of value, whose members
// are unknown.
func withUnknownMembers(value tftypes.Value) tftypes.Value {
	object, ok := value.Type().(tftypes.Object)
	if !ok {
		return value
	}

	members := make(map[string]tftypes.Value, len(object.AttributeTypes))
	for name, memberType := range object.AttributeTypes {
		members[name] = tftypes.NewValue(memberType, tftypes.UnknownValue)
	}

	return tftypes.NewValue(object, members)
}

// inEmptiedObject reports whether attributePath names a member of an object
// that emptyObjectWhenLeftOut plans in place of the member's stored value. A
// member that state lacks stays unknown: its null would take the live value
// away without showing it.
func inEmptiedObject(ctx context.Context, req resource.ModifyPlanRequest, attributePath *tftypes.AttributePath) bool {
	parentPath := attributePath.WithoutLastStep()

	parent, err := req.Plan.Schema.AttributeAtTerraformPath(ctx, parentPath)
	if err != nil || !carriesModifier[nullWhenLeftOutModifier](parent) {
		return false
	}

	if _, _, err := tftypes.WalkAttributePath(req.Config.Raw, parentPath); err != nil {
		return false
	}

	found, _, err := tftypes.WalkAttributePath(req.State.Raw, attributePath)
	stored, isValue := found.(tftypes.Value)

	return err == nil && isValue && !stored.IsNull()
}

func unknownOf(ctx context.Context, attributeType attr.Type, diags *diag.Diagnostics) attr.Value {
	unknown, err := attributeType.ValueFromTerraform(ctx, tftypes.NewValue(attributeType.TerraformType(ctx), tftypes.UnknownValue))
	if err != nil {
		diags.AddError("Unknown value", err.Error())
	}

	return unknown
}

// hasField reports whether a schema attribute sets the named field, which is
// a slice or an interface on every attribute type that has it.
func hasField(attribute any, name string) bool {
	field := reflect.ValueOf(attribute).FieldByName(name)
	if !field.IsValid() {
		return false
	}

	if field.Kind() == reflect.Slice {
		return field.Len() > 0
	}

	return !field.IsZero()
}

func (r *appResource[M, PM]) Create(
	ctx context.Context,
	req resource.CreateRequest,
	resp *resource.CreateResponse,
) {
	createOrUpdate[M, PM](ctx, r.client, r.res, true, req.Config, req.Plan, &resp.State, resp.Private, &resp.Diagnostics)
}

func (r *appResource[M, PM]) Update(
	ctx context.Context,
	req resource.UpdateRequest,
	resp *resource.UpdateResponse,
) {
	createOrUpdate[M, PM](ctx, r.client, r.res, false, req.Config, req.Plan, &resp.State, resp.Private, &resp.Diagnostics)
}

func (r *appResource[M, PM]) Read(
	ctx context.Context,
	_ resource.ReadRequest,
	resp *resource.ReadResponse,
) {
	readResource[M, PM](ctx, r.client, r.res, &resp.State, &resp.Diagnostics)
}

func (r *appResource[M, PM]) Delete(
	ctx context.Context,
	_ resource.DeleteRequest,
	resp *resource.DeleteResponse,
) {
	deleteResource[M, PM](ctx, r.client, r.res, &resp.State, &resp.Diagnostics)
}

func (r *appResource[M, PM]) ImportState(
	ctx context.Context,
	req resource.ImportStateRequest,
	resp *resource.ImportStateResponse,
) {
	if r.clusterScoped {
		resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root(attrName), req.ID)...)

		return
	}

	namespace, name, ok := parseImportID(req.ID)
	if !ok {
		resp.Diagnostics.AddError(
			"Invalid import ID",
			`expected "namespace/name", for example "tenant-root/example"`,
		)

		return
	}

	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root(attrNamespace), namespace)...)
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root(attrName), name)...)
}

// appDataSource is the generic data-source implementation shared by every kind.
type appDataSource[M any, PM readModelPtr[M]] struct {
	res        client.Resource
	typeSuffix string
	schemaFunc func() dsschema.Schema
	client     *client.Client
}

// newAppDataSource builds a data-source factory for a kind.
func newAppDataSource[M any, PM readModelPtr[M]](
	res client.Resource,
	typeSuffix string,
	schemaFunc func() dsschema.Schema,
) func() datasource.DataSource {
	return func() datasource.DataSource {
		return &appDataSource[M, PM]{res: res, typeSuffix: typeSuffix, schemaFunc: schemaFunc}
	}
}

func (d *appDataSource[M, PM]) Metadata(
	_ context.Context,
	req datasource.MetadataRequest,
	resp *datasource.MetadataResponse,
) {
	resp.TypeName = req.ProviderTypeName + "_" + d.typeSuffix
}

func (d *appDataSource[M, PM]) Schema(
	_ context.Context,
	_ datasource.SchemaRequest,
	resp *datasource.SchemaResponse,
) {
	resp.Schema = d.schemaFunc()
}

func (d *appDataSource[M, PM]) Configure(
	_ context.Context,
	req datasource.ConfigureRequest,
	resp *datasource.ConfigureResponse,
) {
	d.client = providerClient(req.ProviderData, &resp.Diagnostics)
}

func (d *appDataSource[M, PM]) Read(
	ctx context.Context,
	req datasource.ReadRequest,
	resp *datasource.ReadResponse,
) {
	readDataSource[M, PM](ctx, d.client, d.res, req.Config, &resp.State, &resp.Diagnostics)
}
