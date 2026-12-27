package provider

import (
	"context"
	"maps"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/cockroachdb/errors"
	"github.com/cozystack/terraform-provider-cozystack/internal/client"
	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-go/tftypes"
)

func allNull(objectType tftypes.Type) tftypes.Value {
	object, _ := objectType.(tftypes.Object)

	values := make(map[string]tftypes.Value, len(object.AttributeTypes))
	for name, attributeType := range object.AttributeTypes {
		values[name] = tftypes.NewValue(attributeType, nil)
	}

	return tftypes.NewValue(objectType, values)
}

type flattener interface {
	flatten(app *client.Application) diag.Diagnostics
}

// flattenEmpty flattens a ready Application with an empty spec into a new model
// and gives every field flatten leaves unset, such as an output, a typed
// null of its schema type, so that setting the model into state checks the
// types flatten produces.
func flattenEmpty(ctx context.Context, model any, schemaType attr.Type) (any, error) {
	target := reflect.New(reflect.TypeOf(model))

	reader, ok := target.Interface().(flattener)
	if !ok {
		return nil, errors.Newf("%T has no flatten", model)
	}

	if diags := reader.flatten(&client.Application{
		Name: "n", Namespace: "ns", UID: "u", Spec: map[string]any{},
		Status: client.ApplicationStatus{Version: "1.2.3", Ready: true},
	}); diags.HasError() {
		return nil, errors.Newf("flatten: %v", diags)
	}

	object, _ := schemaType.(attr.TypeWithAttributeTypes)

	return target.Interface(), fillUnset(ctx, target.Elem(), object.AttributeTypes())
}

func fillUnset(ctx context.Context, value reflect.Value, attributeTypes map[string]attr.Type) error {
	for i := range value.NumField() {
		field, info := value.Field(i), value.Type().Field(i)

		if info.Anonymous {
			err := fillUnset(ctx, field, attributeTypes)
			if err != nil {
				return err
			}

			continue
		}

		name, _, _ := strings.Cut(info.Tag.Get("tfsdk"), ",")
		if name == "" || !field.IsZero() {
			continue
		}

		attributeType, ok := attributeTypes[name]
		if !ok {
			return errors.Newf("model field %s has no schema attribute", name)
		}

		null, err := attributeType.ValueFromTerraform(ctx, tftypes.NewValue(attributeType.TerraformType(ctx), nil))
		if err != nil {
			return errors.Wrapf(err, "null %s", name)
		}

		field.Set(reflect.ValueOf(null))
	}

	return nil
}

// kindModels holds the models of every Kind that goes through the shared CRUD
// code; resource is nil for a Kind with a data source only.
var kindModels = map[string]struct{ resource, dataSource any }{
	"application_definition": {rawSpecResourceModel{}, rawSpecModel{}},
	"backup":                 {rawSpecNsResourceModel{}, rawSpecNsModel{}},
	"backup_class":           {rawSpecResourceModel{}, rawSpecModel{}},
	"backup_job":             {rawSpecNsResourceModel{}, rawSpecNsModel{}},
	"backup_plan":            {backupPlanResourceModel{}, backupPlanModel{}},
	"bootbox":                {bootboxResourceModel{}, bootboxModel{}},
	"bucket":                 {bucketResourceModel{}, bucketModel{}},
	"clickhouse":             {clickhouseResourceModel{}, clickhouseModel{}},
	"computeplane":           {computeplaneResourceModel{}, computeplaneModel{}},
	"etcd":                   {etcdResourceModel{}, etcdModel{}},
	"external_dns":           {externalDNSResourceModel{}, externalDNSModel{}},
	"foundationdb":           {foundationdbResourceModel{}, foundationdbModel{}},
	"harbor":                 {harborResourceModel{}, harborModel{}},
	"info":                   {dataSource: infoModel{}},
	"ingress":                {ingressResourceModel{}, ingressModel{}},
	"kafka":                  {kafkaResourceModel{}, kafkaModel{}},
	"kubernetes":             {kubernetesResourceModel{}, kubernetesModel{}},
	"kubernetes_nodes":       {kubernetesNodesResourceModel{}, kubernetesNodesModel{}},
	"mariadb":                {mariadbResourceModel{}, mariadbModel{}},
	"mongodb":                {mongodbResourceModel{}, mongodbModel{}},
	"monitoring":             {monitoringResourceModel{}, monitoringModel{}},
	"nats":                   {natsResourceModel{}, natsModel{}},
	"openbao":                {openbaoResourceModel{}, openbaoModel{}},
	"opensearch":             {opensearchResourceModel{}, opensearchModel{}},
	"package":                {packageResourceModel{}, packageModel{}},
	"package_source":         {rawSpecResourceModel{}, rawSpecModel{}},
	"postgres":               {postgresqlResourceModel{}, postgresqlModel{}},
	"qdrant":                 {qdrantResourceModel{}, qdrantModel{}},
	"rabbitmq":               {rabbitmqResourceModel{}, rabbitmqModel{}},
	"redis":                  {redisResourceModel{}, redisModel{}},
	"restore_job":            {restoreJobResourceModel{}, restoreJobModel{}},
	"scheduling_class":       {rawSpecResourceModel{}, rawSpecModel{}},
	"seaweedfs":              {seaweedfsResourceModel{}, seaweedfsModel{}},
	"tcpbalancer":            {tcpbalancerResourceModel{}, tcpbalancerModel{}},
	"tenant":                 {tenantResourceModel{}, tenantModel{}},
	"tenant_gateway":         {rawSpecNsResourceModel{}, rawSpecNsModel{}},
	"tenant_module":          {dataSource: markerNsModel{}},
	"tenant_namespace":       {dataSource: markerModel{}},
	"valkey":                 {valkeyResourceModel{}, valkeyModel{}},
	"vmdisk":                 {vmdiskResourceModel{}, vmdiskModel{}},
	"vminstance":             {vminstanceResourceModel{}, vminstanceModel{}},
	"vpc":                    {vpcResourceModel{}, vpcModel{}},
	"vpc_cozyplane":          {vpcCozyplaneResourceModel{}, vpcCozyplaneModel{}},
	"vpn":                    {vpnResourceModel{}, vpnModel{}},
}

func TestEveryKindHasItsModelsListed(t *testing.T) {
	t.Parallel()

	resources, dataSources := registeredSchemas(t)
	delete(resources, "tenant_secret")
	delete(dataSources, "tenant_secret")

	var withResource []string

	for name, models := range kindModels {
		if models.resource != nil {
			withResource = append(withResource, name)
		}
	}

	slices.Sort(withResource)

	if want := slices.Sorted(maps.Keys(resources)); !slices.Equal(withResource, want) {
		t.Errorf("resource models listed for %v, want %v", withResource, want)
	}

	if got, want := slices.Sorted(maps.Keys(kindModels)), slices.Sorted(maps.Keys(dataSources)); !slices.Equal(got, want) {
		t.Errorf("data source models listed for %v, want %v", got, want)
	}
}

func TestSchemasFitTheModels(t *testing.T) {
	t.Parallel()

	ctx := context.Background()
	resources, dataSources := registeredSchemas(t)

	for name, models := range kindModels {
		if models.resource != nil {
			schema := resources[name]
			config := tfsdk.Config{Schema: schema, Raw: allNull(schema.Type().TerraformType(ctx))}

			if diags := config.Get(ctx, reflect.New(reflect.TypeOf(models.resource)).Interface()); diags.HasError() {
				t.Errorf("resource %s: %v", name, diags)
			}

			flattenedState(t, "resource "+name, models.resource, tfsdk.State{Schema: schema})
		}

		schema := dataSources[name]
		state := tfsdk.State{Schema: schema, Raw: allNull(schema.Type().TerraformType(ctx))}

		if diags := state.Get(ctx, reflect.New(reflect.TypeOf(models.dataSource)).Interface()); diags.HasError() {
			t.Errorf("data source %s: %v", name, diags)
		}

		flattenedState(t, "data source "+name, models.dataSource, tfsdk.State{Schema: schema})
	}
}

// flattenedState returns state, of which only the schema is read, with what
// flattenEmpty makes of the model.
func flattenedState(t *testing.T, what string, model any, state tfsdk.State) tfsdk.State {
	t.Helper()

	ctx := context.Background()
	state.Raw = tftypes.NewValue(state.Schema.Type().TerraformType(ctx), nil)

	flattened, err := flattenEmpty(ctx, model, state.Schema.Type())
	if err != nil {
		t.Fatalf("%s flattened: %v", what, err)
	}

	if diags := state.Set(ctx, flattened); diags.HasError() {
		t.Fatalf("%s flattened: %v", what, diags)
	}

	return state
}

func TestEveryKindReadsItsStatus(t *testing.T) {
	t.Parallel()

	resources, dataSources := registeredSchemas(t)

	check := func(what, kind string, model any, state tfsdk.State) {
		state = flattenedState(t, what, model, state)
		want := map[string]attr.Value{"uid": types.StringValue("u")}

		switch kind {
		case "tenant":
			want["ready"], want["version"] = types.BoolValue(true), types.StringValue("1.2.3")
		case "tenant_namespace": // has no status
		default:
			want["ready"], want["chart_version"] = types.BoolValue(true), types.StringValue("1.2.3")
		}

		for name, value := range want {
			var got attr.Value
			if diags := state.GetAttribute(context.Background(), path.Root(name), &got); diags.HasError() {
				t.Errorf("%s: %v", what, diags)

				continue
			}

			if !got.Equal(value) {
				t.Errorf("%s: %s = %s, want %s", what, name, got, value)
			}
		}
	}

	for name, models := range kindModels {
		if models.resource != nil {
			check("resource "+name, name, models.resource, tfsdk.State{Schema: resources[name]})
		}

		check("data source "+name, name, models.dataSource, tfsdk.State{Schema: dataSources[name]})
	}
}

func TestEveryResourceReadsItsWaitSettings(t *testing.T) {
	t.Parallel()

	ctx := context.Background()
	resources, _ := registeredSchemas(t)

	for name, models := range kindModels {
		if models.resource == nil {
			continue
		}

		schema := resources[name]
		plan := tfsdk.Plan{Schema: schema, Raw: allNull(schema.Type().TerraformType(ctx))}
		diags := plan.SetAttribute(ctx, path.Root("wait_for_ready"), true)
		diags.Append(plan.SetAttribute(ctx, path.Root("wait_timeout"), "7m")...)

		model, ok := reflect.New(reflect.TypeOf(models.resource)).Interface().(planModel)
		if !ok {
			t.Fatalf("%s: %T is not a planModel", name, models.resource)
		}

		diags.Append(plan.Get(ctx, model)...)

		if diags.HasError() {
			t.Fatalf("%s: %v", name, diags)
		}

		if wait, timeout := model.waitConfig(); !wait.ValueBool() || timeout.ValueString() != "7m" {
			t.Errorf("%s: wait settings = %s, %s, want true, 7m", name, wait, timeout)
		}
	}
}
