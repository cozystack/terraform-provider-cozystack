package provider

import (
	"strings"
	"testing"

	"github.com/cozystack/terraform-provider-cozystack/internal/client"
	"github.com/hashicorp/terraform-plugin-go/tftypes"
)

// The API checks the length of a name only on create, so an object that holds
// a longer one keeps planning and updating.
func TestKafkaNameLimitAppliesToACreate(t *testing.T) {
	t.Parallel()

	const longest = 44

	res := client.KafkaResource()
	held := strings.Repeat("k", longest+1)
	api := applicationClient(res, held, map[string]any{"external": false})
	server := newKindServer(t, "cozystack_kafka", kafkaSchema(), api,
		newAppResource[kafkaResourceModel, *kafkaResourceModel](res, "kafka", kafkaSchema))
	absent := tftypes.NewValue(server.objectType, nil)

	config := func(name tftypes.Value, external bool) tftypes.Value {
		object, _ := server.objectType.(tftypes.Object)
		values := map[string]tftypes.Value{}

		for attribute, attributeType := range object.AttributeTypes {
			values[attribute] = tftypes.NewValue(attributeType, nil)
		}

		values[attrName] = name
		values[attrNamespace] = tftypes.NewValue(tftypes.String, "tenant-root")
		values[attrExternal] = tftypes.NewValue(tftypes.Bool, external)

		return tftypes.NewValue(server.objectType, values)
	}
	named := func(name string) tftypes.Value { return tftypes.NewValue(tftypes.String, name) }

	server.plan("create at the limit", absent, config(named(strings.Repeat("k", longest)), false), nil)
	server.plan("create with an unknown name", absent, config(tftypes.NewValue(tftypes.String, tftypes.UnknownValue), false), nil)

	refused := server.planUnchecked(absent, config(named(held), false), nil).Diagnostics
	if len(refused) != 1 || !strings.Contains(refused[0].Detail, "at most 44 characters") {
		t.Errorf("create over the limit: diagnostics %v, want one naming the limit", refused)
	}

	state := server.read(held)
	changed := config(named(held), true)
	update := server.plan("update", state, changed, nil)

	if len(update.RequiresReplace) != 0 {
		t.Errorf("update requires replacing %v", update.RequiresReplace)
	}

	_, state = server.apply(state, changed, update)
	server.apply(state, absent, server.plan("destroy", state, absent, nil))
}
