package provider

import (
	"context"
	"encoding/json"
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
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-go/tftypes"
)

// defaultWaitTimeout bounds how long Create/Update block on readiness.
const defaultWaitTimeout = 10 * time.Minute

// outputsPollInterval sets how often Create/Update re-read outputs that have not
// materialised yet.
const outputsPollInterval = 2 * time.Second

// outputsReadAttempts bounds the reads that fail with an error that repeating
// alone does not cure. Transient errors are repeated until the deadline.
const outputsReadAttempts = 3

// readModel is the behaviour a data source model provides to the shared read
// helper: it can be flattened from an Application and report its identity.
type readModel interface {
	flatten(app *client.Application) diag.Diagnostics
	identity() (namespace, name string)
}

// planModel additionally supports being expanded to an Application and exposing
// its create/update wait settings. Resource models implement it.
type planModel interface {
	readModel

	expand(ctx context.Context) (*client.Application, diag.Diagnostics)
	waitConfig() (waitForReady types.Bool, timeout types.String)
}

// outputsReader is an optional behaviour: a model that has server-generated
// outputs (connection details, credentials, addresses) materialised outside the
// aggregated API reads them from the related Secrets/Services/status here. It is
// invoked after flatten, once identity is populated. A missing artifact is not
// an error — outputs are asynchronous, so the model leaves the field null and
// reports outputsPending, which is what lets create and update wait for it.
type outputsReader interface {
	readOutputs(ctx context.Context, api *client.Client) diag.Diagnostics
	outputsPending() bool
}

// transientReadError is an error diagnostic for a read worth repeating.
type transientReadError struct{ diag.ErrorDiagnostic }

func outputsReadError(summary string, err error) diag.Diagnostic {
	diagnostic := diag.NewErrorDiagnostic(summary, err.Error())
	if client.IsTransient(err) {
		return transientReadError{diagnostic}
	}

	return diagnostic
}

func isTransientRead(diagnostic diag.Diagnostic) bool {
	_, ok := diagnostic.(transientReadError)

	return ok
}

// readModelOutputs invokes the optional outputs hook when the model implements it.
func readModelOutputs(ctx context.Context, model any, api *client.Client, diags *diag.Diagnostics) {
	if reader, ok := model.(outputsReader); ok {
		diags.Append(reader.readOutputs(ctx, api)...)
	}
}

// readOutputsAfterPersist reads a model's outputs once created or updated. When
// the practitioner asked to wait for readiness, outputs that are still missing
// are polled until the shared deadline, which the readiness wait has already
// consumed part of.
//
// Update polls as well: adding a bucket user materialises a new artifact the
// same way creating the object does, and returning outputs that grew is legal
// because a plan that changes the object marks every Computed attribute with a
// null config value unknown, prior state notwithstanding (fwserver's
// MarkComputedNilsAsUnknown).
func readOutputsAfterPersist(
	ctx context.Context,
	model any,
	api *client.Client,
	wait bool,
	deadline time.Time,
	diags *diag.Diagnostics,
) {
	reader, ok := model.(outputsReader)
	if !ok {
		return
	}

	if !wait {
		diags.Append(reader.readOutputs(ctx, api)...)

		return
	}

	diags.Append(pollOutputs(ctx, reader, api, deadline, outputsPollInterval)...)
}

// pollOutputs re-reads outputs until they appear, the deadline passes, or the
// read fails. Outputs that never appear are a warning, not an error: the object
// itself is already created and the next refresh picks them up.
func pollOutputs(
	ctx context.Context,
	reader outputsReader,
	api *client.Client,
	deadline time.Time,
	interval time.Duration,
) diag.Diagnostics {
	failures := 0

	for {
		diags := reader.readOutputs(ctx, api)

		switch {
		case slices.ContainsFunc(diags, isTransientRead):
		case diags.HasError():
			failures++
			if failures >= outputsReadAttempts {
				return diags
			}
		case !reader.outputsPending():
			return diags
		default:
			failures = 0
		}

		remaining := time.Until(deadline)
		if remaining <= 0 {
			var timedOut diag.Diagnostics

			timedOut.AddWarning(
				"Timed out waiting for generated outputs",
				"The object is ready, but the Secrets, Services, or addresses carrying its outputs "+
					"have not appeared within wait_timeout. The attributes are null for now and are "+
					"populated by the next refresh.",
			)

			// A read that failed within its retry budget still explains the
			// timeout better than the timeout does.
			for _, failed := range diags.Errors() {
				timedOut.AddWarning(failed.Summary(), failed.Detail())
			}

			return timedOut
		}

		select {
		// A cancelled apply reports nothing: the last read's failure, if any,
		// describes the cluster, not the cancellation the practitioner asked for.
		case <-ctx.Done():
			return nil
		case <-time.After(min(interval, remaining)):
		}
	}
}

// readModelPtr / planModelPtr bind a concrete struct M to its pointer methods so
// the generic helpers can allocate a model and operate on it.
type readModelPtr[M any] interface {
	*M
	readModel
}

type planModelPtr[M any] interface {
	*M
	planModel
}

// createOrUpdate is the shared Create/Update implementation for every kind.
func createOrUpdate[M any, PM planModelPtr[M]](
	ctx context.Context,
	api *client.Client,
	res client.Resource,
	create bool,
	config tfsdk.Config,
	plan tfsdk.Plan,
	state *tfsdk.State,
	private privateState,
	diags *diag.Diagnostics,
) {
	var model M

	pm := PM(&model)

	diags.Append(plan.Get(ctx, &model)...)

	if diags.HasError() {
		return
	}

	app, expandDiags := pm.expand(ctx)
	diags.Append(expandDiags...)

	if diags.HasError() {
		return
	}

	// Until the result is set, state holds the prior state.
	if generated, ok := any(pm).(generatedSpec); ok && !create {
		guardLive(ctx, &res, config, plan, *state, generated, diags)
	}

	wait, duration, parseDiags := waitSettings(pm)
	diags.Append(parseDiags...)

	if diags.HasError() {
		return
	}

	deadline := time.Now().Add(duration)
	send, unchanged := sendOrObserve(ctx, create, config, plan, *state, private, diags)
	if diags.HasError() {
		return
	}

	result, ok := send(ctx, api, res, create, app, wait, duration, diags)
	if !ok {
		return
	}

	recordConfigured(ctx, config, plan, private, diags)
	diags.Append(pm.flatten(&result)...)

	// An object that never became ready has no outputs to wait for, and the
	// timeout warning would contradict the readiness error already raised.
	readOutputsAfterPersist(ctx, pm, api, wait && !diags.HasError(), deadline, diags)
	diags.Append(state.Set(ctx, &model)...)

	if create {
		keepPlannedNulls(ctx, plan, state, diags)
	} else if unchanged {
		// The object may hold what the refresh did not see, and the result has
		// to match the plan.
		keepPlannedSettings(plan, state, diags)
	}
}

func guardLive(
	ctx context.Context,
	res *client.Resource,
	config tfsdk.Config,
	plan tfsdk.Plan,
	state tfsdk.State,
	generated generatedSpec,
	diags *diag.Diagnostics,
) {
	res.RefuseLive = refuseEither(res.RefuseLive, refuseUnplannedValues(ctx, config, plan, state, generated, diags))
	res.KeepLive = keepLivePaths(ctx, plan, state, generated.specKeys(), diags)
}

func waitSettings(model planModel) (bool, time.Duration, diag.Diagnostics) {
	waitFor, timeout := model.waitConfig()
	wait := waitFor.ValueBool()
	duration, diags := waitDuration(wait, timeout)

	return wait, duration, diags
}

// privateState is the private state of a resource as an apply holds it.
type privateState interface {
	privateGetter
	privateSetter
}

type sendFunc func(
	context.Context, *client.Client, client.Resource, bool, *client.Application, bool, time.Duration, *diag.Diagnostics,
) (client.Application, bool)

// sendOrObserve picks what reaches the API. An update that plans no change of
// the spec writes nothing: any write makes the platform rebuild the HelmRelease
// of the object, without the settings that charts put on the release of a tenant
// module. state is null for the create of a module resource, which has to write.
func sendOrObserve(
	ctx context.Context, create bool, config tfsdk.Config, plan tfsdk.Plan, state tfsdk.State,
	private privateGetter, diags *diag.Diagnostics,
) (sendFunc, bool) {
	if !create && !state.Raw.IsNull() && !plansSpecChange(ctx, config, plan, state, private, diags) {
		return observeApplication, true
	}

	return persistApplication, false
}

// configurableAttributes names the attributes of the spec that a configuration
// can set. Left out are the wait settings, which are the provider's own, and the
// name and namespace, a change of which replaces the object. The others only
// report what the server holds.
func configurableAttributes(plan tfsdk.Plan) []string {
	var names []string

	wait := waitBehaviorAttributes()

	for name, attribute := range plan.Schema.GetAttributes() {
		if _, waits := wait[name]; waits || name == attrName || name == attrNamespace {
			continue
		}

		if attribute.IsOptional() || attribute.IsRequired() {
			names = append(names, name)
		}
	}

	return names
}

// plansSpecChange reports whether the plan holds another value than state for
// an attribute that reaches the object. An unknown value is no change where the
// configuration is null and private state does not record the path as set by the
// last apply.
func plansSpecChange(
	ctx context.Context, config tfsdk.Config, plan tfsdk.Plan, state tfsdk.State,
	private privateGetter, diags *diag.Diagnostics,
) bool {
	var configured, planned, prior map[string]tftypes.Value

	for _, err := range []error{config.Raw.As(&configured), plan.Raw.As(&planned), state.Raw.As(&prior)} {
		if err != nil {
			diags.AddError("Unable to compare the plan with the state", err.Error())

			return true
		}
	}

	set := setPaths(ctx, private, diags)
	recorded := func(at path.Path) bool {
		return slices.Contains(set, at.String()) || private != nil && wasConfigured(ctx, private, at)
	}

	return slices.ContainsFunc(configurableAttributes(plan), func(name string) bool {
		return planDiffers(path.Root(name), configured[name], planned[name], prior[name], recorded)
	})
}

// setPathsKey names the private state entry in which Create and Update record
// the path of every value the configuration sets, list elements by index.
const setPathsKey = "set"

func setPaths(ctx context.Context, private privateGetter, diags *diag.Diagnostics) []string {
	if private == nil {
		return nil
	}

	encoded, read := private.GetKey(ctx, setPathsKey)
	diags.Append(read...)

	var paths []string

	if len(encoded) > 0 {
		err := json.Unmarshal(encoded, &paths)
		if err != nil {
			diags.AddError("Private state", err.Error())
		}
	}

	return paths
}

// recordConfigured records in private state what the configuration sets.
func recordConfigured(
	ctx context.Context, config tfsdk.Config, plan tfsdk.Plan, private privateSetter, diags *diag.Diagnostics,
) {
	writeConfiguredPaths(ctx, config, private, diags)
	writeSetPaths(ctx, config, plan, private, diags)
}

func writeSetPaths(
	ctx context.Context, config tfsdk.Config, plan tfsdk.Plan, private privateSetter, diags *diag.Diagnostics,
) {
	if private == nil || reflect.ValueOf(private).IsNil() {
		return
	}

	var configured map[string]tftypes.Value

	err := config.Raw.As(&configured)
	if err != nil {
		diags.AddError("Private state", err.Error())

		return
	}

	paths := []string{}

	for _, name := range configurableAttributes(plan) {
		paths = appendSetPaths(paths, path.Root(name), configured[name])
	}

	slices.Sort(paths)

	encoded, err := json.Marshal(paths)
	if err != nil {
		diags.AddError("Private state", err.Error())

		return
	}

	diags.Append(private.SetKey(ctx, setPathsKey, encoded)...)
}

// appendSetPaths appends the path of value and of everything set below it.
func appendSetPaths(paths []string, attribute path.Path, value tftypes.Value) []string {
	if value.IsNull() {
		return paths
	}

	paths = append(paths, attribute.String())

	var (
		members  map[string]tftypes.Value
		elements []tftypes.Value
	)

	switch value.Type().(type) {
	case tftypes.Object:
		if value.As(&members) == nil {
			for name, member := range members {
				paths = appendSetPaths(paths, attribute.AtName(name), member)
			}
		}
	case tftypes.Map:
		if value.As(&members) == nil {
			for name, member := range members {
				paths = appendSetPaths(paths, attribute.AtMapKey(name), member)
			}
		}
	case tftypes.List:
		if value.As(&elements) == nil {
			for index, element := range elements {
				paths = appendSetPaths(paths, attribute.AtListIndex(index), element)
			}
		}
	}

	return paths
}

// planDiffers is plansSpecChange for the value at one path. configured has no type
// where the configuration holds nothing above it.
func planDiffers(attribute path.Path, configured, planned, prior tftypes.Value, recorded func(path.Path) bool) bool {
	if !planned.IsKnown() {
		leftOut := configured.Type() == nil || configured.IsNull()

		return !leftOut || recorded(attribute)
	}

	switch {
	case planned.Equal(prior):
		return false
	case planned.IsNull() || prior.IsNull() || !prior.IsKnown():
		return true
	}

	switch planned.Type().(type) {
	case tftypes.Object, tftypes.Map:
		return membersDiffer(attribute, configured, planned, prior, recorded)
	case tftypes.List:
		return elementsDiffer(attribute, configured, planned, prior, recorded)
	default:
		return true
	}
}

func membersDiffer(attribute path.Path, configured, planned, prior tftypes.Value, recorded func(path.Path) bool) bool {
	var configuredMembers, plannedMembers, priorMembers map[string]tftypes.Value

	if configured.Type() != nil && !configured.IsNull() && configured.As(&configuredMembers) != nil {
		return true
	}

	if planned.As(&plannedMembers) != nil || prior.As(&priorMembers) != nil || len(plannedMembers) != len(priorMembers) {
		return true
	}

	_, isMap := planned.Type().(tftypes.Map)

	for name, member := range plannedMembers {
		before, found := priorMembers[name]

		next := attribute.AtName(name)
		if isMap {
			next = attribute.AtMapKey(name)
		}

		if !found || planDiffers(next, configuredMembers[name], member, before, recorded) {
			return true
		}
	}

	return false
}

func elementsDiffer(attribute path.Path, configured, planned, prior tftypes.Value, recorded func(path.Path) bool) bool {
	var configuredElements, plannedElements, priorElements []tftypes.Value

	if configured.Type() != nil && !configured.IsNull() && configured.As(&configuredElements) != nil {
		return true
	}

	if planned.As(&plannedElements) != nil || prior.As(&priorElements) != nil || len(plannedElements) != len(priorElements) {
		return true
	}

	for index, element := range plannedElements {
		var below tftypes.Value

		if index < len(configuredElements) {
			below = configuredElements[index]
		}

		if planDiffers(attribute.AtListIndex(index), below, element, priorElements[index], recorded) {
			return true
		}
	}

	return false
}

// keepPlannedSettings puts the planned settings into the state of an update
// that wrote nothing, taking what was read where the plan holds an unknown.
func keepPlannedSettings(plan tfsdk.Plan, state *tfsdk.State, diags *diag.Diagnostics) {
	var planned, read map[string]tftypes.Value

	for _, err := range []error{plan.Raw.As(&planned), state.Raw.As(&read)} {
		if err != nil {
			diags.AddError("Unable to keep the planned settings", err.Error())

			return
		}
	}

	read = maps.Clone(read)

	for _, name := range configurableAttributes(plan) {
		current := read[name]

		kept, err := tftypes.Transform(planned[name],
			func(at *tftypes.AttributePath, value tftypes.Value) (tftypes.Value, error) {
				if value.IsKnown() {
					return value, nil
				}

				found, _, err := tftypes.WalkAttributePath(current, at)
				if below, ok := found.(tftypes.Value); err == nil && ok {
					return below, nil
				}

				return tftypes.NewValue(value.Type(), nil), nil
			})
		if err != nil {
			diags.AddError("Unable to keep the planned settings", err.Error())

			return
		}

		read[name] = kept
	}

	state.Raw = tftypes.NewValue(state.Raw.Type(), read)
}

// observeApplication reads the object of an update that writes nothing and,
// when requested, blocks until it is Ready. It reports false when the object
// could not be read.
func observeApplication(
	ctx context.Context,
	api *client.Client,
	res client.Resource,
	_ bool,
	app *client.Application,
	wait bool,
	timeout time.Duration,
	diags *diag.Diagnostics,
) (client.Application, bool) {
	result, err := api.Get(ctx, res, app.Namespace, app.Name)
	if err != nil {
		diags.AddError("Unable to read "+res.Kind, err.Error())

		return client.Application{}, false
	}

	if wait {
		result = waitForPersisted(ctx, api, res, result, timeout, diags)
	}

	return result, true
}

// keepPlannedNulls stores every top-level null of the plan as null, because
// the installation's application defaults can fill an unset attribute in a new
// object's spec and Terraform rejects a create whose result differs from a
// planned null.
func keepPlannedNulls(ctx context.Context, plan tfsdk.Plan, state *tfsdk.State, diags *diag.Diagnostics) {
	if state.Raw.IsNull() {
		return
	}

	for name := range plan.Schema.GetAttributes() {
		var planned attr.Value

		diags.Append(plan.GetAttribute(ctx, path.Root(name), &planned)...)

		if planned != nil && planned.IsNull() {
			diags.Append(state.SetAttribute(ctx, path.Root(name), planned)...)
		}
	}
}

// readResource is the shared resource Read implementation. A missing object is
// removed from state.
func readResource[M any, PM planModelPtr[M]](
	ctx context.Context,
	api *client.Client,
	res client.Resource,
	state *tfsdk.State,
	diags *diag.Diagnostics,
) {
	var model M

	pm := PM(&model)

	diags.Append(state.Get(ctx, &model)...)

	if diags.HasError() {
		return
	}

	namespace, name := pm.identity()

	app, err := api.Get(ctx, res, namespace, name)
	if err != nil {
		if client.IsNotFound(err) {
			state.RemoveResource(ctx)

			return
		}

		diags.AddError("Unable to read "+res.Kind, err.Error())

		return
	}

	diags.Append(pm.flatten(&app)...)
	readModelOutputs(ctx, pm, api, diags)
	diags.Append(state.Set(ctx, &model)...)
}

// deleteResource is the shared resource Delete implementation.
func deleteResource[M any, PM planModelPtr[M]](
	ctx context.Context,
	api *client.Client,
	res client.Resource,
	state *tfsdk.State,
	diags *diag.Diagnostics,
) {
	var model M

	pm := PM(&model)

	diags.Append(state.Get(ctx, &model)...)

	if diags.HasError() {
		return
	}

	namespace, name := pm.identity()

	deleteAndWait(ctx, api, res, namespace, name, diags)
}

// deleteAndWait returns once the object is gone rather than once the API
// accepts the request: the object can outlive the request, and until it is gone
// a replacement that reuses its name is rejected with AlreadyExists.
func deleteAndWait(
	ctx context.Context,
	api *client.Client,
	res client.Resource,
	namespace, name string,
	diags *diag.Diagnostics,
) {
	err := api.Delete(ctx, res, namespace, name)
	if err != nil {
		diags.AddError("Unable to delete "+res.Kind, err.Error())

		return
	}

	err = waitForDeletion(ctx, api, res, namespace, name, deleteWaitTimeout, deletePollInterval)
	if err != nil {
		summary := "Unable to wait for " + res.Kind + " to be deleted"
		if errors.Is(err, context.DeadlineExceeded) {
			summary = "Timed out waiting for " + res.Kind + " to be deleted"
		}

		diags.AddError(summary, err.Error()+". It stays in Terraform state.")
	}
}

// deleteWaitTimeout bounds how long Delete waits for the object to disappear.
const deleteWaitTimeout = 10 * time.Minute

const deletePollInterval = 2 * time.Second

// waitForDeletion polls until a read reports the object missing. An object that
// is still terminating counts as present.
func waitForDeletion(
	ctx context.Context,
	api *client.Client,
	res client.Resource,
	namespace, name string,
	timeout, interval time.Duration,
) error {
	err := client.Poll(ctx, interval, timeout, func(ctx context.Context) (bool, error) {
		_, err := api.Get(ctx, res, namespace, name)
		if client.IsNotFound(err) {
			return true, nil
		}

		return false, err //nolint:wrapcheck // wrapped below with the object identity
	})

	switch {
	case err == nil:
		return nil
	case errors.Is(err, context.DeadlineExceeded) && !errors.Is(err, client.ErrLastReadFailed):
		return errors.Wrapf(err, "%s %s/%s still exists %s after the delete request", res.Kind, namespace, name, timeout)
	default:
		return errors.Wrapf(err, "waiting for %s %s/%s to be deleted", res.Kind, namespace, name)
	}
}

// readDataSource is the shared data source Read implementation.
func readDataSource[M any, PM readModelPtr[M]](
	ctx context.Context,
	api *client.Client,
	res client.Resource,
	config tfsdk.Config,
	state *tfsdk.State,
	diags *diag.Diagnostics,
) {
	var model M

	pm := PM(&model)

	diags.Append(config.Get(ctx, &model)...)

	if diags.HasError() {
		return
	}

	namespace, name := pm.identity()

	app, err := api.Get(ctx, res, namespace, name)
	if err != nil {
		diags.AddError("Unable to read "+res.Kind, err.Error())

		return
	}

	diags.Append(pm.flatten(&app)...)
	readModelOutputs(ctx, pm, api, diags)
	diags.Append(state.Set(ctx, &model)...)
}

// persistApplication creates or updates an application and, when requested,
// blocks until it is Ready. It reports false only when nothing was written; a
// failed readiness wait reports true with the last observation and an error
// diagnostic, so the caller still records the object that does exist instead of
// leaving it behind with no state.
func persistApplication(
	ctx context.Context,
	api *client.Client,
	res client.Resource,
	create bool,
	app *client.Application,
	wait bool,
	timeout time.Duration,
	diags *diag.Diagnostics,
) (client.Application, bool) {
	action := "update"
	persist := api.Update

	if create {
		action = "create"
		persist = api.Create
	}

	result, err := persist(ctx, res, app)
	if err != nil {
		diags.AddError("Unable to "+action+" "+res.Kind, err.Error())

		return client.Application{}, false
	}

	if wait {
		result = waitForPersisted(ctx, api, res, result, timeout, diags)
	}

	return result, true
}

// waitForPersisted blocks until the object is Ready. It returns the last
// observation, or written when there was none.
func waitForPersisted(
	ctx context.Context,
	api *client.Client,
	res client.Resource,
	written client.Application,
	timeout time.Duration,
	diags *diag.Diagnostics,
) client.Application {
	ready, stale, err := api.WaitForFreshReady(ctx, res, written.Namespace, written.Name, timeout, written.ReadyBeforeWrite)
	if stale {
		diags.AddWarning("Readiness of "+res.Kind+" did not change after the update",
			"The Ready condition stayed as it was before the update for as long as the provider waits for it "+
				"to change, so it may describe the previous spec.")
	}

	if err != nil {
		summary := "Unable to wait for " + res.Kind + " to become ready"
		if errors.Is(err, context.DeadlineExceeded) {
			summary = "Timed out waiting for " + res.Kind + " to become ready"
		}

		diags.AddError(summary, err.Error())
	}

	if ready.Name == "" {
		return written
	}

	return ready
}

// waitDuration parses the wait_timeout attribute as a Go duration. It is parsed
// only when the practitioner asked to wait, so an unused malformed value stays
// as harmless as it was before.
func waitDuration(wait bool, timeout types.String) (time.Duration, diag.Diagnostics) {
	if !wait {
		return 0, nil
	}

	return parseWaitTimeout(timeout)
}

// parseWaitTimeout parses the wait_timeout attribute as a Go duration.
func parseWaitTimeout(value types.String) (time.Duration, diag.Diagnostics) {
	var diags diag.Diagnostics

	raw := value.ValueString()
	if raw == "" {
		return defaultWaitTimeout, diags
	}

	duration, err := time.ParseDuration(raw)
	if err != nil {
		diags.AddError("Invalid wait_timeout", fmt.Sprintf("%q is not a valid Go duration: %s", raw, err))

		return 0, diags
	}

	if duration <= 0 {
		diags.AddError("Invalid wait_timeout", fmt.Sprintf("%q is not a positive duration.", raw))

		return 0, diags
	}

	return duration, diags
}

// parseImportID splits a "namespace/name" import identifier, reporting false
// when it is malformed.
func parseImportID(id string) (string, string, bool) {
	parts := strings.SplitN(id, "/", 2)
	if len(parts) != 2 || parts[0] == "" || parts[1] == "" {
		return "", "", false
	}

	return parts[0], parts[1], true
}
