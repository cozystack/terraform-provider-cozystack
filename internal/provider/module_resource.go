package provider

import (
	"context"
	"fmt"
	"maps"
	"reflect"
	"slices"
	"strings"
	"time"

	"github.com/cockroachdb/errors"
	"github.com/cozystack/terraform-provider-cozystack/internal/client"
	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	rschema "github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-framework/types"
	k8swait "k8s.io/apimachinery/pkg/util/wait"
)

const modulePollInterval = 2 * time.Second

var (
	errModuleMissing = errors.New("the object did not appear")
	errUnseenChange  = errors.New("the object holds a value here that the configuration leaves out, and the plan of a create does not " +
		"show that it would be changed or removed; add it to the configuration, or import the object, so that the next plan shows the change")
)

// module names the one object of a Kind that the platform creates in a tenant.
type module struct {
	name string
	// enable is how to make the platform create the object.
	enable string
}

func tenantModule(name string) module {
	return module{name, "Set `" + name + " = true` on the cozystack_tenant of the namespace."}
}

// moduleResource manages the settings of an object that the platform creates
// and deletes: Create updates the existing object and Delete leaves it alone.
type moduleResource[M any, PM planModelPtr[M]] struct {
	appResource[M, PM]

	module module
}

func newModuleResource[M any, PM planModelPtr[M]](
	res client.Resource,
	typeSuffix string,
	schemaFunc func() rschema.Schema,
	object module,
) func() resource.Resource {
	return func() resource.Resource {
		return &moduleResource[M, PM]{appResource[M, PM]{res: res, typeSuffix: typeSuffix, schemaFunc: schemaFunc}, object}
	}
}

func (r *moduleResource[M, PM]) ModifyPlan(ctx context.Context, req resource.ModifyPlanRequest, resp *resource.ModifyPlanResponse) {
	r.appResource.ModifyPlan(ctx, req, resp)

	switch {
	case req.Plan.Raw.IsNull():
		resp.Diagnostics.AddWarning(r.res.Kind+" stays on the cluster",
			"Destroying this resource only removes it from the Terraform state. The object and its settings stay as they are.")
	case req.State.Raw.IsNull():
		resp.Diagnostics.AddWarning("The apply changes an existing "+r.res.Kind,
			"The platform creates this object, so creating this resource updates the settings of the running one. "+
				"The plan does not show the values it holds now.")
	}
}

func (r *moduleResource[M, PM]) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var namespace, timeout types.String

	resp.Diagnostics.Append(req.Plan.GetAttribute(ctx, path.Root(attrNamespace), &namespace)...)
	resp.Diagnostics.Append(req.Plan.GetAttribute(ctx, path.Root("wait_timeout"), &timeout)...)
	resp.Diagnostics.Append(req.Plan.SetAttribute(ctx, path.Root(attrName), r.module.name)...)

	limit, diags := parseWaitTimeout(timeout)
	resp.Diagnostics.Append(diags...)

	if resp.Diagnostics.HasError() {
		return
	}

	live, err := waitForModule(ctx, r.client, r.res, namespace.ValueString(), r.module.name, limit, modulePollInterval)
	if err != nil {
		detail := err.Error()
		if errors.Is(err, errModuleMissing) {
			detail += ". The provider does not create it. " + r.module.enable
		}

		resp.Diagnostics.AddError("Unable to find "+r.res.Kind, detail)

		return
	}

	// A live value that the schema cannot hold has to stop the create before the write.
	var current M

	resp.Diagnostics.Append(PM(&current).flatten(&live)...)

	if resp.Diagnostics.HasError() {
		return
	}

	res := r.res

	if spec, ok := any(PM(&current)).(generatedSpec); ok {
		keys := spec.specKeys()
		res.RefuseLive = refuseUnseenChanges(ctx, req.Config, req.Plan, keys, &resp.Diagnostics)
		res.FillLive = func(spec, live map[string]any) map[string]any {
			out := maps.Clone(spec)

			for name, attribute := range req.Plan.Schema.GetAttributes() {
				if value, set := spec[keys[name]]; set {
					out[keys[name]] = fillFromStored(ctx, attribute, value, live[keys[name]], name, keys)
				}
			}

			return out
		}
	}

	createOrUpdate[M, PM](ctx, r.client, res, false, req.Config, req.Plan, &resp.State, resp.Private, &resp.Diagnostics)
}

// refuseUnseenChanges returns a check of the live spec for what the create would
// change or remove although the configuration does not say it. The plan of a
// create, which has no state, does not show that.
func refuseUnseenChanges(
	ctx context.Context, config tfsdk.Config, plan tfsdk.Plan, keys map[string]string, diags *diag.Diagnostics,
) func(live map[string]any) error {
	type attributeValues struct{ configured, planned attr.Value }

	values := map[string]attributeValues{}

	for name := range keys {
		if strings.Contains(name, ".") {
			continue
		}

		var configured, planned attr.Value

		diags.Append(config.GetAttribute(ctx, path.Root(name), &configured)...)
		diags.Append(plan.GetAttribute(ctx, path.Root(name), &planned)...)
		values[name] = attributeValues{configured, planned}
	}

	return func(live map[string]any) error {
		changes := make([]string, 0, len(values))

		for name, value := range values {
			changes = append(changes, unseenChanges(ctx, plan.Schema.GetAttributes()[name],
				value.configured, value.planned, live[keys[name]], path.Root(name), name, keys)...)
		}

		if len(changes) == 0 {
			return nil
		}

		slices.Sort(changes)

		return errors.Wrap(errUnseenChange, strings.Join(changes, ", "))
	}
}

// unseenChanges lists, at and below configured, the live entries that it leaves
// out, the live values that a protective list leaves out, and the attributes that
// it leaves out while the plan holds another value than live.
func unseenChanges(
	ctx context.Context, attribute any, configured, planned attr.Value, live any, attributePath path.Path, dotted string, keys map[string]string,
) []string {
	if configured == nil || planned == nil || planned.IsUnknown() {
		return nil
	}

	if configured.IsNull() {
		if replacesLive(ctx, planned, live, dotted, keys) {
			return []string{attributePath.String()}
		}

		return nil
	}

	var out []string

	switch typed := configured.(type) {
	case types.Object:
		fields, _ := live.(map[string]any)
		values, _ := planned.(types.Object)

		for name, part := range typed.Attributes() {
			child := childPath(dotted, name)
			out = append(out, unseenChanges(ctx, childAttribute(attribute, name), part, values.Attributes()[name],
				fields[keys[child]], attributePath.AtName(name), child, keys)...)
		}
	case types.Map:
		entries, _ := live.(map[string]any)
		values, _ := planned.(types.Map)

		for name, entry := range entries {
			entryPath := attributePath.AtMapKey(name)

			if value, found := typed.Elements()[name]; found {
				out = append(out, unseenChanges(ctx, attribute, value, values.Elements()[name], entry, entryPath, dotted, keys)...)
			} else {
				out = append(out, entryPath.String())
			}
		}
	case types.List:
		elements, _ := live.([]any)
		values, _ := planned.(types.List)

		if isProtective(attribute, dotted) {
			return missingValues(ctx, typed, elements, attributePath, dotted, keys)
		}

		if key := entryKey(attribute); key != "" {
			return unseenListChanges(ctx, attribute, key, typed.Elements(), values.Elements(), elements, attributePath, dotted, keys)
		}
	}

	return out
}

// missingValues lists the values of live that configured lacks.
func missingValues(ctx context.Context, configured types.List, live []any, attributePath path.Path, dotted string, keys map[string]string) []string {
	var out []string

	for _, element := range live {
		if !slices.ContainsFunc(configured.Elements(), func(value attr.Value) bool { return readsAs(ctx, value, element, dotted, keys) }) {
			out = append(out, attributePath.AtMapKey(fmt.Sprint(element)).String())
		}
	}

	return out
}

func unseenListChanges(
	ctx context.Context,
	attribute any,
	key string,
	configured, planned []attr.Value,
	live []any,
	attributePath path.Path,
	dotted string,
	keys map[string]string,
) []string {
	var out []string

	matched := map[int]bool{}

	for _, element := range live {
		fields, _ := element.(map[string]any)
		entryPath := attributePath.AtMapKey(fmt.Sprint(fields[keys[childPath(dotted, key)]]))

		index := 0
		for index < len(configured) && (matched[index] || !hasKeyOf(ctx, keepStoredElements{keys: []string{key}}, configured[index], element, dotted, keys)) {
			index++
		}

		if index == len(configured) {
			out = append(out, entryPath.String())

			continue
		}

		matched[index] = true
		out = append(out, unseenChanges(ctx, attribute, configured[index], elementAt(planned, index), element, entryPath, dotted, keys)...)
	}

	return out
}

// isProtective reports whether attribute is a list of plain values that limits
// access or hides data.
func isProtective(attribute any, dotted string) bool {
	_, plain := attribute.(rschema.ListAttribute)

	return plain && (dotted == "whitelist" || strings.HasSuffix(dotted, ".whitelist") || dotted == "tracing_collector.redact_attributes")
}

// replacesLive reports whether writing planned would change a value that live
// holds. A value that live lacks does not count.
func replacesLive(ctx context.Context, planned attr.Value, live any, dotted string, keys map[string]string) bool {
	if live == nil {
		return false
	}

	var diags diag.Diagnostics

	after, _ := expandSpecValue(ctx, planned, dotted, keys, &diags)
	before, _ := expandSpecValue(ctx, flattenSpecValue(ctx, live, planned.Type(ctx), dotted, keys, &diags), dotted, keys, &diags)

	return diags.HasError() || differs(after, before)
}

// differs reports whether after lacks or changes a value of before. An empty
// value of before equals an absent one.
func differs(after, before any) bool {
	fields, isMap := before.(map[string]any)
	if !isMap {
		if after == nil {
			value := reflect.ValueOf(before)

			return value.IsValid() && !value.IsZero() && (value.Kind() != reflect.Slice || value.Len() > 0)
		}

		return before != nil && !reflect.DeepEqual(after, before)
	}

	others, _ := after.(map[string]any)

	for key, value := range fields {
		if differs(others[key], value) {
			return true
		}
	}

	return false
}

// entryKey returns the attribute that names an entry of a list of objects, or an
// empty string for any other attribute.
func entryKey(attribute any) string {
	list, ok := attribute.(rschema.ListNestedAttribute)
	if !ok {
		return ""
	}

	for _, name := range []string{"name", "hostname", "email"} {
		if _, found := list.NestedObject.Attributes[name]; found {
			return name
		}
	}

	return ""
}

func refuseEither(first, second func(live map[string]any) error) func(live map[string]any) error {
	if first == nil {
		return second
	}

	return func(live map[string]any) error {
		if err := first(live); err != nil {
			return err
		}

		return second(live)
	}
}

// fillFromStored returns value with everything that live holds and value leaves
// out, in every block and in every entry that both have. The update writes a
// block with an unknown key and a list whole, and the plan of a create does not
// show what that would drop.
func fillFromStored(ctx context.Context, attribute, value, live any, dotted string, keys map[string]string) any {
	// A part that the configuration leaves out already is the live one, and its
	// entries are not to be matched with one another.
	if reflect.DeepEqual(value, live) {
		return value
	}

	switch attribute.(type) {
	case rschema.SingleNestedAttribute:
		return fillObject(ctx, attribute, value, live, dotted, keys)
	case rschema.MapNestedAttribute:
		entries, _ := value.(map[string]any)
		stored, _ := live.(map[string]any)
		out := maps.Clone(entries)

		for name, entry := range entries {
			out[name] = fillObject(ctx, attribute, entry, stored[name], dotted, keys)
		}

		return out
	case rschema.ListNestedAttribute:
		entries, _ := value.([]any)
		stored, _ := live.([]any)

		return fillEntries(ctx, attribute, entries, slices.Clone(stored), dotted, keys)
	}

	return value
}

// fillEntries fills each entry from the first stored entry of the same key that
// no other entry took. It changes stored.
func fillEntries(ctx context.Context, attribute any, entries, stored []any, dotted string, keys map[string]string) []any {
	named := childPath(dotted, entryKey(attribute))
	filled := slices.Clone(entries)

	for index, entry := range filled {
		fields, _ := entry.(map[string]any)
		label, _ := quantityString(fields[keys[named]])

		match := slices.IndexFunc(stored, func(candidate any) bool {
			other, _ := candidate.(map[string]any)

			return readsAs(ctx, types.StringValue(label), other[keys[named]], named, keys)
		})
		if match < 0 {
			continue
		}

		filled[index] = fillObject(ctx, attribute, entry, stored[match], dotted, keys)
		stored = slices.Delete(stored, match, match+1)
	}

	return filled
}

func fillObject(ctx context.Context, attribute, value, live any, dotted string, keys map[string]string) any {
	fields, isObject := value.(map[string]any)
	stored, wasObject := live.(map[string]any)

	if !isObject || !wasObject {
		return value
	}

	out := maps.Clone(stored)
	maps.Copy(out, fields)

	for name, key := range keys {
		field, nested := strings.CutPrefix(name, dotted+".")
		if current, set := fields[key]; nested && set && !strings.Contains(field, ".") {
			out[key] = fillFromStored(ctx, childAttribute(attribute, field), current, stored[key], name, keys)
		}
	}

	return out
}

// waitForModule returns the object once it exists. The platform creates it some
// time after the tenant asks for it, and both can happen in one apply.
func waitForModule(
	ctx context.Context, api *client.Client, res client.Resource, namespace, name string, timeout, interval time.Duration,
) (client.Application, error) {
	var live client.Application

	missing := false

	err := k8swait.PollUntilContextTimeout(ctx, interval, timeout, true, func(ctx context.Context) (bool, error) {
		var err error

		live, err = api.Get(ctx, res, namespace, name)
		if client.IsNotFound(err) {
			missing = true

			return false, nil
		}

		return err == nil, err //nolint:wrapcheck // wrapped below with the object identity
	})

	switch {
	case err == nil:
		return live, nil
	case missing && errors.Is(err, context.DeadlineExceeded):
		return live, errors.Wrapf(errModuleMissing, "%s %s/%s within %s", res.Kind, namespace, name, timeout)
	default:
		return live, errors.Wrapf(err, "waiting for %s %s/%s", res.Kind, namespace, name)
	}
}

// Delete leaves the object alone; the framework removes it from state.
func (*moduleResource[M, PM]) Delete(context.Context, resource.DeleteRequest, *resource.DeleteResponse) {
}

// ImportState takes the namespace, or the id of the resource.
func (r *moduleResource[M, PM]) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	namespace := strings.TrimSuffix(req.ID, "/"+r.module.name)
	if namespace == "" || strings.Contains(namespace, "/") {
		resp.Diagnostics.AddError("Invalid import ID", `expected a tenant namespace, for example "tenant-root"`)

		return
	}

	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root(attrNamespace), namespace)...)
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root(attrName), r.module.name)...)
}

func moduleResourceSchema(name string, generated func(map[string]rschema.Attribute) rschema.Schema) func() rschema.Schema {
	return func() rschema.Schema {
		attributes := identityResourceAttributes("")
		attributes[attrName] = rschema.StringAttribute{
			Computed:            true,
			MarkdownDescription: "Object name, always `" + name + "`.",
			PlanModifiers:       []planmodifier.String{stringplanmodifier.UseStateForUnknown()},
		}
		attributes[attrNamespace] = rschema.StringAttribute{
			Required: true,
			MarkdownDescription: "Tenant namespace the object is in. Changing it leaves the object in the old namespace as it is " +
				"and applies the settings to the one in the new namespace.",
			PlanModifiers: []planmodifier.String{stringplanmodifier.RequiresReplace()},
		}

		maps.Copy(attributes, statusResourceAttributes())
		maps.Copy(attributes, waitBehaviorAttributes())

		attributes["wait_timeout"] = moduleWaitTimeoutAttribute()

		return generated(attributes)
	}
}

func moduleWaitTimeoutAttribute() rschema.StringAttribute {
	timeout, _ := waitBehaviorAttributes()["wait_timeout"].(rschema.StringAttribute)
	timeout.MarkdownDescription = "Maximum time a create waits for the platform to create the object, and maximum time to wait " +
		"for readiness when `wait_for_ready` is set (positive Go duration, e.g. `10m`)."
	timeout.Validators = []validator.String{waitTimeoutValidator{always: true}}

	return timeout
}

type moduleWait struct {
	WaitForReady types.Bool   `tfsdk:"wait_for_ready"`
	WaitTimeout  types.String `tfsdk:"wait_timeout"`
}

func (m *moduleWait) waitConfig() (types.Bool, types.String) {
	return m.WaitForReady, m.WaitTimeout
}

// application is the object to send, nil when the spec did not expand.
func (m *moduleIdentity) application(spec map[string]any) *client.Application {
	if spec == nil {
		return nil
	}

	return &client.Application{Name: m.Name.ValueString(), Namespace: m.Namespace.ValueString(), Spec: spec}
}

type etcdResourceModel struct {
	etcdModel
	moduleWait
}

func (m *etcdResourceModel) flatten(app *client.Application) diag.Diagnostics {
	m.flattenIdentity(app)

	return m.flattenSpec(context.Background(), app.Spec)
}

func (m *etcdResourceModel) expand(ctx context.Context) (*client.Application, diag.Diagnostics) {
	spec, diags := m.expandSpec(ctx)

	return m.application(spec), diags
}

type bootboxResourceModel struct {
	bootboxModel
	moduleWait
}

func (m *bootboxResourceModel) flatten(app *client.Application) diag.Diagnostics {
	m.flattenIdentity(app)

	return m.flattenSpec(context.Background(), app.Spec)
}

func (m *bootboxResourceModel) expand(ctx context.Context) (*client.Application, diag.Diagnostics) {
	spec, diags := m.expandSpec(ctx)

	return m.application(spec), diags
}

type ingressResourceModel struct {
	ingressModel
	moduleWait
}

func (m *ingressResourceModel) flatten(app *client.Application) diag.Diagnostics {
	m.flattenIdentity(app)

	return m.flattenSpec(context.Background(), app.Spec)
}

func (m *ingressResourceModel) expand(ctx context.Context) (*client.Application, diag.Diagnostics) {
	spec, diags := m.expandSpec(ctx)

	return m.application(spec), diags
}

// validatePlan refuses two settings that the chart does not render together.
func (m *ingressResourceModel) validatePlan(ctx context.Context, config tfsdk.Config, _ tfsdk.State) diag.Diagnostics {
	var cloudflare, proxy types.Bool

	diags := config.GetAttribute(ctx, path.Root("cloudflare_proxy"), &cloudflare)
	diags.Append(config.GetAttribute(ctx, path.Root("proxy_protocol"), &proxy)...)

	if diags.HasError() || cloudflare.IsNull() && proxy.IsNull() {
		return diags
	}

	if m.CloudflareProxy.ValueBool() && m.ProxyProtocol.ValueBool() {
		diags.AddAttributeError(path.Root("proxy_protocol"), "Conflicting Ingress configuration",
			"cloudflare_proxy and proxy_protocol cannot both be true: the chart of Ingress refuses it. "+
				"An attribute left out of the configuration keeps the stored value, so set one of them to false.")
	}

	return diags
}

type monitoringResourceModel struct {
	monitoringModel
	moduleWait
}

func (m *monitoringResourceModel) flatten(app *client.Application) diag.Diagnostics {
	m.flattenIdentity(app)

	return m.flattenSpec(context.Background(), app.Spec)
}

func (m *monitoringResourceModel) expand(ctx context.Context) (*client.Application, diag.Diagnostics) {
	spec, diags := m.expandSpec(ctx)

	return m.application(spec), diags
}

type seaweedfsResourceModel struct {
	seaweedfsModel
	moduleWait
}

func (m *seaweedfsResourceModel) flatten(app *client.Application) diag.Diagnostics {
	m.flattenIdentity(app)

	return m.flattenSpec(context.Background(), app.Spec)
}

func (m *seaweedfsResourceModel) expand(ctx context.Context) (*client.Application, diag.Diagnostics) {
	spec, diags := m.expandSpec(ctx)

	return m.application(spec), diags
}

type computeplaneResourceModel struct {
	computeplaneModel
	moduleWait
}

func (m *computeplaneResourceModel) flatten(app *client.Application) diag.Diagnostics {
	m.flattenIdentity(app)

	return m.flattenSpec(context.Background(), app.Spec)
}

func (m *computeplaneResourceModel) expand(ctx context.Context) (*client.Application, diag.Diagnostics) {
	spec, diags := m.expandSpec(ctx)

	return m.application(spec), diags
}
