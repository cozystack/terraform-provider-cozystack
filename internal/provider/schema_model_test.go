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
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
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

// flattenEmpty flattens an Application with an empty spec into a new model
// and gives every field flatten leaves unset, such as an output, a typed
// null of its schema type, so that setting the model into state checks the
// types flatten produces.
func flattenEmpty(ctx context.Context, model any, schemaType attr.Type) (any, error) {
	target := reflect.New(reflect.TypeOf(model))

	reader, ok := target.Interface().(flattener)
	if !ok {
		return nil, errors.Newf("%T has no flatten", model)
	}

	if diags := reader.flatten(&client.Application{Name: "n", Namespace: "ns", Spec: map[string]any{}}); diags.HasError() {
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

func TestGeneratedSchemasFitTheModels(t *testing.T) {
	t.Parallel()

	models := map[string]struct{ resource, dataSource any }{
		"bootbox":          {bootboxResourceModel{}, bootboxModel{}},
		"bucket":           {bucketResourceModel{}, bucketModel{}},
		"clickhouse":       {clickhouseResourceModel{}, clickhouseModel{}},
		"computeplane":     {computeplaneResourceModel{}, computeplaneModel{}},
		"seaweedfs":        {seaweedfsResourceModel{}, seaweedfsModel{}},
		"etcd":             {etcdResourceModel{}, etcdModel{}},
		"external_dns":     {externalDNSResourceModel{}, externalDNSModel{}},
		"foundationdb":     {foundationdbResourceModel{}, foundationdbModel{}},
		"harbor":           {harborResourceModel{}, harborModel{}},
		"ingress":          {ingressResourceModel{}, ingressModel{}},
		"kafka":            {kafkaResourceModel{}, kafkaModel{}},
		"kubernetes":       {kubernetesResourceModel{}, kubernetesModel{}},
		"kubernetes_nodes": {kubernetesNodesResourceModel{}, kubernetesNodesModel{}},
		"mariadb":          {mariadbResourceModel{}, mariadbModel{}},
		"mongodb":          {mongodbResourceModel{}, mongodbModel{}},
		"monitoring":       {monitoringResourceModel{}, monitoringModel{}},
		"nats":             {natsResourceModel{}, natsModel{}},
		"openbao":          {openbaoResourceModel{}, openbaoModel{}},
		"opensearch":       {opensearchResourceModel{}, opensearchModel{}},
		"postgres":         {postgresqlResourceModel{}, postgresqlModel{}},
		"qdrant":           {qdrantResourceModel{}, qdrantModel{}},
		"rabbitmq":         {rabbitmqResourceModel{}, rabbitmqModel{}},
		"redis":            {redisResourceModel{}, redisModel{}},
		"tcpbalancer":      {tcpbalancerResourceModel{}, tcpbalancerModel{}},
		"tenant":           {tenantResourceModel{}, tenantModel{}},
		"valkey":           {valkeyResourceModel{}, valkeyModel{}},
		"vmdisk":           {vmdiskResourceModel{}, vmdiskModel{}},
		"vminstance":       {vminstanceResourceModel{}, vminstanceModel{}},
		"vpc":              {vpcResourceModel{}, vpcModel{}},
		"vpc_cozyplane":    {vpcCozyplaneResourceModel{}, vpcCozyplaneModel{}},
		"vpn":              {vpnResourceModel{}, vpnModel{}},
	}

	if got, want := slices.Sorted(maps.Keys(models)), slices.Sorted(slices.Values(generatedTypeNames)); !slices.Equal(got, want) {
		t.Errorf("models listed for %v, want %v", got, want)
	}

	ctx := context.Background()
	resources, dataSources := registeredSchemas(t)

	for name, model := range models {
		resource := resources[name]
		config := tfsdk.Config{Schema: resource, Raw: allNull(resource.Type().TerraformType(ctx))}

		if diags := config.Get(ctx, reflect.New(reflect.TypeOf(model.resource)).Interface()); diags.HasError() {
			t.Errorf("resource %s: %v", name, diags)
		}

		dataSource := dataSources[name]
		state := tfsdk.State{Schema: dataSource, Raw: allNull(dataSource.Type().TerraformType(ctx))}

		if diags := state.Get(ctx, reflect.New(reflect.TypeOf(model.dataSource)).Interface()); diags.HasError() {
			t.Errorf("data source %s: %v", name, diags)
		}

		flattened, err := flattenEmpty(ctx, model.resource, resource.Type())
		if err == nil {
			resourceState := tfsdk.State{Schema: resource, Raw: tftypes.NewValue(resource.Type().TerraformType(ctx), nil)}
			if diags := resourceState.Set(ctx, flattened); diags.HasError() {
				t.Errorf("resource %s flattened: %v", name, diags)
			}
		} else {
			t.Errorf("resource %s flattened: %v", name, err)
		}

		flattened, err = flattenEmpty(ctx, model.dataSource, dataSource.Type())
		if err == nil {
			dataSourceState := tfsdk.State{Schema: dataSource, Raw: tftypes.NewValue(dataSource.Type().TerraformType(ctx), nil)}
			if diags := dataSourceState.Set(ctx, flattened); diags.HasError() {
				t.Errorf("data source %s flattened: %v", name, diags)
			}
		} else {
			t.Errorf("data source %s flattened: %v", name, err)
		}
	}
}
