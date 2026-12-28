package provider_test

import (
	"context"
	"fmt"
	"os"
	"testing"

	"github.com/cockroachdb/errors"

	"github.com/cozystack/terraform-provider-cozystack/internal/client"
	"github.com/cozystack/terraform-provider-cozystack/internal/provider"
	"github.com/hashicorp/terraform-plugin-framework/providerserver"
	"github.com/hashicorp/terraform-plugin-go/tfprotov6"
	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
)

// testAccProtoV6ProviderFactories registers the in-process provider server used
// by the acceptance tests.
var testAccProtoV6ProviderFactories = map[string]func() (tfprotov6.ProviderServer, error){
	"cozystack": providerserver.NewProtocol6WithError(provider.New("test")()),
}

// testAccPreCheck skips acceptance tests unless a kubeconfig is available. The
// cluster must already run Cozystack; the cluster name is taken from the
// environment and never hard-coded.
func testAccPreCheck(t *testing.T) {
	t.Helper()

	if os.Getenv("KUBECONFIG") == "" && os.Getenv("KUBE_CONFIG_PATH") == "" {
		t.Skip("set KUBECONFIG (and optionally KUBE_CTX) to run acceptance tests")
	}
}

// testAccTenantConfigBasic is a minimal tenant: every infrastructure flag stays
// off, so create and teardown are quick and reliable.
func testAccTenantConfigBasic(name string) string {
	return fmt.Sprintf(`
resource "cozystack_tenant" "test" {
  name      = %[1]q
  namespace = "tenant-root"
}
`, name)
}

// testAccTenantConfigQuotas exercises a spec update with a lightweight field
// (resource quotas) rather than one that deploys an infrastructure stack.
func testAccTenantConfigQuotas(name, quotas string) string {
	return fmt.Sprintf(`
resource "cozystack_tenant" "test" {
  name      = %[1]q
  namespace = "tenant-root"
  resource_quotas = %[2]s
}
`, name, quotas)
}

func newAccClient() (*client.Client, error) {
	conn := client.Config{}
	conn.ApplyEnvDefaults()

	restConfig, err := conn.RestConfig()
	if err != nil {
		return nil, errors.Wrap(err, "building rest config")
	}

	api, err := client.NewForConfig(restConfig)
	if err != nil {
		return nil, errors.Wrap(err, "building client")
	}

	return api, nil
}

// checkApplicationDestroy returns a CheckDestroy that fails when any resource of
// the given Terraform type is still in the cluster.
func checkApplicationDestroy(res client.Resource, tfType string) resource.TestCheckFunc {
	return func(state *terraform.State) error {
		api, err := newAccClient()
		if err != nil {
			return err
		}

		for _, rs := range state.RootModule().Resources {
			if rs.Type != tfType {
				continue
			}

			if err := checkApplicationGone(api, res, rs.Primary.Attributes["namespace"], rs.Primary.Attributes["name"]); err != nil {
				return err
			}
		}

		return nil
	}
}

// checkApplicationGone fails unless the application is gone. Destroy returns
// only once the object has disappeared, so even a terminating one means it
// returned too early.
func checkApplicationGone(api *client.Client, res client.Resource, namespace, name string) error {
	_, err := api.Get(context.Background(), res, namespace, name)
	if client.IsNotFound(err) {
		return nil
	}

	if err != nil {
		return errors.Wrapf(err, "checking %s %s/%s", res.Kind, namespace, name)
	}

	return errors.Errorf("%s %s/%s still exists after destroy", res.Kind, namespace, name)
}

func TestAccTenantResource(t *testing.T) {
	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { testAccPreCheck(t) },
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		CheckDestroy:             checkApplicationDestroy(client.TenantResource(), "cozystack_tenant"),
		Steps: []resource.TestStep{
			{
				Config: testAccTenantConfigBasic("tfacc"),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr("cozystack_tenant.test", "name", "tfacc"),
					resource.TestCheckResourceAttr("cozystack_tenant.test", "namespace", "tenant-root"),
					resource.TestCheckResourceAttr("cozystack_tenant.test", "monitoring", "false"),
					resource.TestCheckResourceAttr("cozystack_tenant.test", "id", "tenant-root/tfacc"),
					resource.TestCheckResourceAttrSet("cozystack_tenant.test", "status_namespace"),
					resource.TestCheckResourceAttr("cozystack_tenant.test", "gateway", "false"),
				),
			},
			{
				ResourceName:      "cozystack_tenant.test",
				ImportState:       true,
				ImportStateId:     "tenant-root/tfacc",
				ImportStateVerify: true,
				// ready and version are eventually-consistent status fields that
				// can advance between create and import.
				ImportStateVerifyIgnore: []string{"wait_for_ready", "wait_timeout", "ready", "version"},
			},
			{
				Config: testAccTenantConfigQuotas("tfacc", `{ cpu = "4" }`),
				Check: resource.TestCheckResourceAttr(
					"cozystack_tenant.test", "resource_quotas.cpu", "4",
				),
			},
			{
				Config: testAccTenantConfigBasic("tfacc"),
				Check: resource.TestCheckResourceAttr(
					"cozystack_tenant.test", "resource_quotas.cpu", "4",
				),
			},
			{
				Config: testAccTenantConfigQuotas("tfacc", "{}"),
				Check: resource.TestCheckResourceAttr(
					"cozystack_tenant.test", "resource_quotas.%", "0",
				),
			},
		},
	})
}

func TestAccTenantDataSource(t *testing.T) {
	config := testAccTenantConfigBasic("tfaccds") + `
data "cozystack_tenant" "test" {
  name      = cozystack_tenant.test.name
  namespace = cozystack_tenant.test.namespace
}
`

	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { testAccPreCheck(t) },
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		CheckDestroy:             checkApplicationDestroy(client.TenantResource(), "cozystack_tenant"),
		Steps: []resource.TestStep{
			{
				Config: config,
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttrPair(
						"data.cozystack_tenant.test", "name",
						"cozystack_tenant.test", "name",
					),
					resource.TestCheckResourceAttr("data.cozystack_tenant.test", "namespace", "tenant-root"),
					resource.TestCheckResourceAttrSet("data.cozystack_tenant.test", "id"),
				),
			},
		},
	})
}

func testAccRedisConfigBasic(name string) string {
	return fmt.Sprintf(`
resource "cozystack_redis" "test" {
  name      = %[1]q
  namespace = "tenant-root"
  replicas  = 1
}
`, name)
}

func testAccRedisConfigPreset(name string) string {
	return fmt.Sprintf(`
resource "cozystack_redis" "test" {
  name             = %[1]q
  namespace        = "tenant-root"
  replicas         = 1
  resources_preset = "t1.micro"
  maxmemory        = "64Mi"
  maxmemory_policy = "allkeys-lru"
}
`, name)
}

func TestAccRedisResource(t *testing.T) {
	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { testAccPreCheck(t) },
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		CheckDestroy:             checkApplicationDestroy(client.RedisResource(), "cozystack_redis"),
		Steps: []resource.TestStep{
			{
				Config: testAccRedisConfigBasic("tfaccredis"),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr("cozystack_redis.test", "name", "tfaccredis"),
					resource.TestCheckResourceAttr("cozystack_redis.test", "namespace", "tenant-root"),
					resource.TestCheckResourceAttr("cozystack_redis.test", "version", "v8"),
					resource.TestCheckResourceAttr("cozystack_redis.test", "replicas", "1"),
					resource.TestCheckResourceAttr("cozystack_redis.test", "id", "tenant-root/tfaccredis"),
				),
			},
			{
				ResourceName:            "cozystack_redis.test",
				ImportState:             true,
				ImportStateId:           "tenant-root/tfaccredis",
				ImportStateVerify:       true,
				ImportStateVerifyIgnore: []string{"wait_for_ready", "wait_timeout", "ready", "chart_version"},
			},
			{
				Config: testAccRedisConfigPreset("tfaccredis"),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr("cozystack_redis.test", "resources_preset", "t1.micro"),
					resource.TestCheckResourceAttr("cozystack_redis.test", "maxmemory", "64Mi"),
					resource.TestCheckResourceAttr("cozystack_redis.test", "maxmemory_policy", "allkeys-lru"),
				),
			},
		},
	})
}

func TestAccRedisDataSource(t *testing.T) {
	config := testAccRedisConfigBasic("tfaccredisds") + `
data "cozystack_redis" "test" {
  name      = cozystack_redis.test.name
  namespace = cozystack_redis.test.namespace
}
`

	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { testAccPreCheck(t) },
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		CheckDestroy:             checkApplicationDestroy(client.RedisResource(), "cozystack_redis"),
		Steps: []resource.TestStep{
			{
				Config: config,
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttrPair(
						"data.cozystack_redis.test", "name",
						"cozystack_redis.test", "name",
					),
					resource.TestCheckResourceAttr("data.cozystack_redis.test", "version", "v8"),
					resource.TestCheckResourceAttrSet("data.cozystack_redis.test", "id"),
				),
			},
		},
	})
}

func testAccQdrantConfigBasic(name string) string {
	return fmt.Sprintf(`
resource "cozystack_qdrant" "test" {
  name      = %[1]q
  namespace = "tenant-root"
  replicas  = 1
}
`, name)
}

func testAccQdrantConfigPreset(name string) string {
	return fmt.Sprintf(`
resource "cozystack_qdrant" "test" {
  name             = %[1]q
  namespace        = "tenant-root"
  replicas         = 1
  resources_preset = "t1.medium"
}
`, name)
}

func TestAccQdrantResource(t *testing.T) {
	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { testAccPreCheck(t) },
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		CheckDestroy:             checkApplicationDestroy(client.QdrantResource(), "cozystack_qdrant"),
		Steps: []resource.TestStep{
			{
				Config: testAccQdrantConfigBasic("tfaccqdrant"),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr("cozystack_qdrant.test", "name", "tfaccqdrant"),
					resource.TestCheckResourceAttr("cozystack_qdrant.test", "namespace", "tenant-root"),
					resource.TestCheckResourceAttr("cozystack_qdrant.test", "replicas", "1"),
					resource.TestCheckResourceAttr("cozystack_qdrant.test", "id", "tenant-root/tfaccqdrant"),
				),
			},
			{
				ResourceName:            "cozystack_qdrant.test",
				ImportState:             true,
				ImportStateId:           "tenant-root/tfaccqdrant",
				ImportStateVerify:       true,
				ImportStateVerifyIgnore: []string{"wait_for_ready", "wait_timeout", "ready", "chart_version"},
			},
			{
				Config: testAccQdrantConfigPreset("tfaccqdrant"),
				Check: resource.TestCheckResourceAttr(
					"cozystack_qdrant.test", "resources_preset", "t1.medium",
				),
			},
		},
	})
}

func TestAccQdrantDataSource(t *testing.T) {
	config := testAccQdrantConfigBasic("tfaccqdrantds") + `
data "cozystack_qdrant" "test" {
  name      = cozystack_qdrant.test.name
  namespace = cozystack_qdrant.test.namespace
}
`

	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { testAccPreCheck(t) },
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		CheckDestroy:             checkApplicationDestroy(client.QdrantResource(), "cozystack_qdrant"),
		Steps: []resource.TestStep{
			{
				Config: config,
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttrPair(
						"data.cozystack_qdrant.test", "name",
						"cozystack_qdrant.test", "name",
					),
					resource.TestCheckResourceAttrSet("data.cozystack_qdrant.test", "id"),
				),
			},
		},
	})
}

func testAccValkeyConfigBasic(name string) string {
	return fmt.Sprintf(`
resource "cozystack_valkey" "test" {
  name      = %[1]q
  namespace = "tenant-root"
  replicas  = 1
}
`, name)
}

func testAccValkeyConfigPreset(name string) string {
	return fmt.Sprintf(`
resource "cozystack_valkey" "test" {
  name             = %[1]q
  namespace        = "tenant-root"
  replicas         = 1
  resources_preset = "t1.medium"
}
`, name)
}

func TestAccValkeyResource(t *testing.T) {
	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { testAccPreCheck(t) },
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		CheckDestroy:             checkApplicationDestroy(client.ValkeyResource(), "cozystack_valkey"),
		Steps: []resource.TestStep{
			{
				Config: testAccValkeyConfigBasic("tfaccvalkey"),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr("cozystack_valkey.test", "name", "tfaccvalkey"),
					resource.TestCheckResourceAttr("cozystack_valkey.test", "namespace", "tenant-root"),
					resource.TestCheckResourceAttr("cozystack_valkey.test", "replicas", "1"),
					resource.TestCheckResourceAttr("cozystack_valkey.test", "id", "tenant-root/tfaccvalkey"),
				),
			},
			{
				ResourceName:            "cozystack_valkey.test",
				ImportState:             true,
				ImportStateId:           "tenant-root/tfaccvalkey",
				ImportStateVerify:       true,
				ImportStateVerifyIgnore: []string{"wait_for_ready", "wait_timeout", "ready", "chart_version"},
			},
			{
				Config: testAccValkeyConfigPreset("tfaccvalkey"),
				Check: resource.TestCheckResourceAttr(
					"cozystack_valkey.test", "resources_preset", "t1.medium",
				),
			},
		},
	})
}

func TestAccValkeyDataSource(t *testing.T) {
	config := testAccValkeyConfigBasic("tfaccvalkeyds") + `
data "cozystack_valkey" "test" {
  name      = cozystack_valkey.test.name
  namespace = cozystack_valkey.test.namespace
}
`

	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { testAccPreCheck(t) },
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		CheckDestroy:             checkApplicationDestroy(client.ValkeyResource(), "cozystack_valkey"),
		Steps: []resource.TestStep{
			{
				Config: config,
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttrPair(
						"data.cozystack_valkey.test", "name",
						"cozystack_valkey.test", "name",
					),
					resource.TestCheckResourceAttrSet("data.cozystack_valkey.test", "id"),
				),
			},
		},
	})
}

func testAccExternalDNSConfig(name, extra string) string {
	return fmt.Sprintf(`
resource "cozystack_external_dns" "test" {
  name         = %[1]q
  namespace    = "tenant-root"
  dns_provider = "inmemory"
%[2]s
}
`, name, extra)
}

func TestAccExternalDNSResource(t *testing.T) {
	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { testAccPreCheck(t) },
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		CheckDestroy:             checkApplicationDestroy(client.ExternalDNSResource(), "cozystack_external_dns"),
		Steps: []resource.TestStep{
			{
				Config: testAccExternalDNSConfig("tfaccdns", `domain_filters = ["example.com"]`),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr("cozystack_external_dns.test", "dns_provider", "inmemory"),
					resource.TestCheckResourceAttr("cozystack_external_dns.test", "domain_filters.0", "example.com"),
					resource.TestCheckResourceAttr("cozystack_external_dns.test", "id", "tenant-root/tfaccdns"),
				),
			},
			{
				ResourceName:            "cozystack_external_dns.test",
				ImportState:             true,
				ImportStateId:           "tenant-root/tfaccdns",
				ImportStateVerify:       true,
				ImportStateVerifyIgnore: []string{"wait_for_ready", "wait_timeout", "ready", "chart_version"},
			},
			{
				Config: testAccExternalDNSConfig("tfaccdns", `policy = "sync"`),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr("cozystack_external_dns.test", "policy", "sync"),
					resource.TestCheckResourceAttr("cozystack_external_dns.test", "domain_filters.0", "example.com"),
				),
			},
		},
	})
}

func TestAccExternalDNSDataSource(t *testing.T) {
	config := testAccExternalDNSConfig("tfaccdnsds", "") + `
data "cozystack_external_dns" "test" {
  name      = cozystack_external_dns.test.name
  namespace = cozystack_external_dns.test.namespace
}
`

	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { testAccPreCheck(t) },
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		CheckDestroy:             checkApplicationDestroy(client.ExternalDNSResource(), "cozystack_external_dns"),
		Steps: []resource.TestStep{
			{
				Config: config,
				Check: resource.TestCheckResourceAttrPair(
					"data.cozystack_external_dns.test", "dns_provider",
					"cozystack_external_dns.test", "dns_provider",
				),
			},
		},
	})
}

func testAccBucketConfigOneUser(name string) string {
	return fmt.Sprintf(`
resource "cozystack_bucket" "test" {
  name      = %[1]q
  namespace = "tenant-root"
  users = {
    reader = { readonly = true }
  }
}
`, name)
}

func testAccBucketConfigTwoUsers(name string) string {
	return fmt.Sprintf(`
resource "cozystack_bucket" "test" {
  name      = %[1]q
  namespace = "tenant-root"
  users = {
    reader = { readonly = true }
    writer = { readonly = false }
  }
}
`, name)
}

func TestAccBucketResource(t *testing.T) {
	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { testAccPreCheck(t) },
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		CheckDestroy:             checkApplicationDestroy(client.BucketResource(), "cozystack_bucket"),
		Steps: []resource.TestStep{
			{
				Config: testAccBucketConfigOneUser("tfaccbucket"),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr("cozystack_bucket.test", "name", "tfaccbucket"),
					resource.TestCheckResourceAttr("cozystack_bucket.test", "id", "tenant-root/tfaccbucket"),
					resource.TestCheckResourceAttr("cozystack_bucket.test", "users.reader.readonly", "true"),
				),
			},
			{
				ResourceName:            "cozystack_bucket.test",
				ImportState:             true,
				ImportStateId:           "tenant-root/tfaccbucket",
				ImportStateVerify:       true,
				ImportStateVerifyIgnore: []string{"wait_for_ready", "wait_timeout", "ready", "chart_version"},
			},
			{
				Config: testAccBucketConfigTwoUsers("tfaccbucket"),
				Check: resource.TestCheckResourceAttr(
					"cozystack_bucket.test", "users.writer.readonly", "false",
				),
			},
		},
	})
}

func testAccOpenbaoConfig(name string, ui bool) string {
	return fmt.Sprintf(`
resource "cozystack_openbao" "test" {
  name      = %[1]q
  namespace = "tenant-root"
  ui        = %[2]t
}
`, name, ui)
}

func TestAccOpenbaoResource(t *testing.T) {
	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { testAccPreCheck(t) },
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		CheckDestroy:             checkApplicationDestroy(client.OpenBaoResource(), "cozystack_openbao"),
		Steps: []resource.TestStep{
			{
				Config: testAccOpenbaoConfig("tfaccvault", true),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr("cozystack_openbao.test", "name", "tfaccvault"),
					resource.TestCheckResourceAttr("cozystack_openbao.test", "ui", "true"),
					resource.TestCheckResourceAttr("cozystack_openbao.test", "id", "tenant-root/tfaccvault"),
				),
			},
			{
				ResourceName:            "cozystack_openbao.test",
				ImportState:             true,
				ImportStateId:           "tenant-root/tfaccvault",
				ImportStateVerify:       true,
				ImportStateVerifyIgnore: []string{"wait_for_ready", "wait_timeout", "ready", "chart_version"},
			},
			{
				Config: testAccOpenbaoConfig("tfaccvault", false),
				Check:  resource.TestCheckResourceAttr("cozystack_openbao.test", "ui", "false"),
			},
		},
	})
}

func testAccVPNConfig(name string, users string) string {
	return fmt.Sprintf(`
resource "cozystack_vpn" "test" {
  name      = %[1]q
  namespace = "tenant-root"
  users = {
%[2]s
  }
}
`, name, users)
}

func TestAccVPNResource(t *testing.T) {
	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { testAccPreCheck(t) },
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		CheckDestroy:             checkApplicationDestroy(client.VPNResource(), "cozystack_vpn"),
		Steps: []resource.TestStep{
			{
				Config: testAccVPNConfig("tfaccvpn", `    alice = { password = "test-password-123" }`),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr("cozystack_vpn.test", "name", "tfaccvpn"),
					resource.TestCheckResourceAttr("cozystack_vpn.test", "id", "tenant-root/tfaccvpn"),
					resource.TestCheckResourceAttr("cozystack_vpn.test", "users.alice.password", "test-password-123"),
				),
			},
			{
				ResourceName:            "cozystack_vpn.test",
				ImportState:             true,
				ImportStateId:           "tenant-root/tfaccvpn",
				ImportStateVerify:       true,
				ImportStateVerifyIgnore: []string{"wait_for_ready", "wait_timeout", "ready", "chart_version"},
			},
			{
				Config: testAccVPNConfig("tfaccvpn", "    alice = { password = \"test-password-123\" }\n    bob = { password = \"another-pass-456\" }"),
				Check:  resource.TestCheckResourceAttr("cozystack_vpn.test", "users.bob.password", "another-pass-456"),
			},
		},
	})
}

func TestAccRabbitmqResource(t *testing.T) {
	base := `
resource "cozystack_rabbitmq" "test" {
  name      = "tfaccrabbit"
  namespace = "tenant-root"
  replicas  = 1
  users     = { app = { password = "pw-123" } }
  vhosts    = { main = { roles = { admin = ["app"] } } }
}
`
	updated := `
resource "cozystack_rabbitmq" "test" {
  name      = "tfaccrabbit"
  namespace = "tenant-root"
  replicas  = 1
  users     = { app = { password = "pw-123" }, guest = {} }
  vhosts    = { main = { roles = { admin = ["app"], readonly = ["guest"] } } }
}
`

	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { testAccPreCheck(t) },
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		CheckDestroy:             checkApplicationDestroy(client.RabbitMQResource(), "cozystack_rabbitmq"),
		Steps: []resource.TestStep{
			{
				Config: base,
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr("cozystack_rabbitmq.test", "id", "tenant-root/tfaccrabbit"),
					resource.TestCheckResourceAttr("cozystack_rabbitmq.test", "resources_preset", "s1.nano"),
					resource.TestCheckResourceAttr("cozystack_rabbitmq.test", "users.app.password", "pw-123"),
					resource.TestCheckResourceAttr("cozystack_rabbitmq.test", "vhosts.main.roles.admin.0", "app"),
				),
			},
			{
				ResourceName:            "cozystack_rabbitmq.test",
				ImportState:             true,
				ImportStateId:           "tenant-root/tfaccrabbit",
				ImportStateVerify:       true,
				ImportStateVerifyIgnore: []string{"wait_for_ready", "wait_timeout", "ready", "chart_version"},
			},
			{
				Config: updated,
				Check:  resource.TestCheckResourceAttr("cozystack_rabbitmq.test", "vhosts.main.roles.readonly.0", "guest"),
			},
		},
	})
}

func TestAccMariadbResource(t *testing.T) {
	base := `
resource "cozystack_mariadb" "test" {
  name      = "tfaccmaria"
  namespace = "tenant-root"
  replicas  = 1
  users     = { app = {} }
  databases = { appdb = { roles = { admin = ["app"] } } }
}
`
	updated := `
resource "cozystack_mariadb" "test" {
  name      = "tfaccmaria"
  namespace = "tenant-root"
  replicas  = 1
  users     = { app = {}, ro = {} }
  databases = { appdb = { roles = { admin = ["app"], readonly = ["ro"] } } }
}
`

	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { testAccPreCheck(t) },
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		CheckDestroy:             checkApplicationDestroy(client.MariaDBResource(), "cozystack_mariadb"),
		Steps: []resource.TestStep{
			{
				Config: base,
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr("cozystack_mariadb.test", "id", "tenant-root/tfaccmaria"),
					resource.TestCheckResourceAttr("cozystack_mariadb.test", "users.app.max_user_connections", "0"),
					resource.TestCheckResourceAttr("cozystack_mariadb.test", "databases.appdb.roles.admin.0", "app"),
				),
			},
			{
				ResourceName:            "cozystack_mariadb.test",
				ImportState:             true,
				ImportStateId:           "tenant-root/tfaccmaria",
				ImportStateVerify:       true,
				ImportStateVerifyIgnore: []string{"wait_for_ready", "wait_timeout", "ready", "chart_version"},
			},
			{
				Config: updated,
				Check:  resource.TestCheckResourceAttr("cozystack_mariadb.test", "databases.appdb.roles.readonly.0", "ro"),
			},
		},
	})
}

func TestAccMongodbResource(t *testing.T) {
	config := `
resource "cozystack_mongodb" "test" {
  name      = "tfaccmongo"
  namespace = "tenant-root"
  replicas  = 1
  users     = { app = { password = "pw-123" } }
  databases = { appdb = { roles = { admin = ["app"] } } }
}
`

	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { testAccPreCheck(t) },
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		CheckDestroy:             checkApplicationDestroy(client.MongoDBResource(), "cozystack_mongodb"),
		Steps: []resource.TestStep{
			{
				Config: config,
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr("cozystack_mongodb.test", "id", "tenant-root/tfaccmongo"),
					resource.TestCheckResourceAttr("cozystack_mongodb.test", "sharding", "false"),
					resource.TestCheckResourceAttr("cozystack_mongodb.test", "users.app.password", "pw-123"),
				),
			},
			{
				ResourceName:            "cozystack_mongodb.test",
				ImportState:             true,
				ImportStateId:           "tenant-root/tfaccmongo",
				ImportStateVerify:       true,
				ImportStateVerifyIgnore: []string{"wait_for_ready", "wait_timeout", "ready", "chart_version"},
			},
		},
	})
}

func TestAccBucketDataSource(t *testing.T) {
	config := testAccBucketConfigOneUser("tfaccbucketds") + `
data "cozystack_bucket" "test" {
  name      = cozystack_bucket.test.name
  namespace = cozystack_bucket.test.namespace
}
`

	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { testAccPreCheck(t) },
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		CheckDestroy:             checkApplicationDestroy(client.BucketResource(), "cozystack_bucket"),
		Steps: []resource.TestStep{
			{
				Config: config,
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttrPair(
						"data.cozystack_bucket.test", "name",
						"cozystack_bucket.test", "name",
					),
					resource.TestCheckResourceAttr("data.cozystack_bucket.test", "users.reader.readonly", "true"),
				),
			},
		},
	})
}

func TestAccClickhouseResource(t *testing.T) {
	config := func(attributes string) string {
		return fmt.Sprintf(`
resource "cozystack_clickhouse" "test" {
  name      = "tfaccch"
  namespace = "tenant-root"
  replicas  = 1
  users     = { reader = { password = "pw-123", readonly = true } }
%s
}
`, attributes)
	}
	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { testAccPreCheck(t) },
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		CheckDestroy:             checkApplicationDestroy(client.ClickHouseResource(), "cozystack_clickhouse"),
		Steps: []resource.TestStep{
			{
				Config: config(""),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr("cozystack_clickhouse.test", "id", "tenant-root/tfaccch"),
					resource.TestCheckResourceAttr("cozystack_clickhouse.test", "users.reader.readonly", "true"),
					resource.TestCheckResourceAttr("cozystack_clickhouse.test", "clickhouse_keeper.replicas", "3"),
					resource.TestCheckResourceAttr("cozystack_clickhouse.test", "backup.enabled", "false"),
				),
			},
			{
				Config: config(`
  clickhouse_keeper = { replicas = 1 }
  resources         = { memory = "1Gi" }`),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr("cozystack_clickhouse.test", "clickhouse_keeper.replicas", "1"),
					resource.TestCheckResourceAttr("cozystack_clickhouse.test", "clickhouse_keeper.size", "1Gi"),
					resource.TestCheckResourceAttr("cozystack_clickhouse.test", "resources.memory", "1Gi"),
				),
			},
			{
				Config: config("  resources = {}"),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr("cozystack_clickhouse.test", "clickhouse_keeper.replicas", "1"),
					resource.TestCheckNoResourceAttr("cozystack_clickhouse.test", "resources.memory"),
				),
			},
			{
				ResourceName:            "cozystack_clickhouse.test",
				ImportState:             true,
				ImportStateId:           "tenant-root/tfaccch",
				ImportStateVerify:       true,
				ImportStateVerifyIgnore: []string{"wait_for_ready", "wait_timeout", "ready", "chart_version"},
			},
		},
	})
}

func TestAccPostgresResource(t *testing.T) {
	config := `
resource "cozystack_postgres" "test" {
  name      = "tfaccpg"
  namespace = "tenant-root"
  replicas  = 1
  users     = { app = {} }
  databases = { appdb = { roles = { admin = ["app"] } } }
}
`
	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { testAccPreCheck(t) },
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		CheckDestroy:             checkApplicationDestroy(client.PostgresResource(), "cozystack_postgres"),
		Steps: []resource.TestStep{
			{
				Config: config,
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr("cozystack_postgres.test", "id", "tenant-root/tfaccpg"),
					resource.TestCheckNoResourceAttr("cozystack_postgres.test", "users.app.replication"),
					resource.TestCheckResourceAttr("cozystack_postgres.test", "databases.appdb.roles.admin.0", "app"),
				),
			},
			{
				ResourceName:            "cozystack_postgres.test",
				ImportState:             true,
				ImportStateId:           "tenant-root/tfaccpg",
				ImportStateVerify:       true,
				ImportStateVerifyIgnore: []string{"wait_for_ready", "wait_timeout", "ready", "chart_version"},
			},
		},
	})
}

func TestAccTCPBalancerResource(t *testing.T) {
	config := `
resource "cozystack_tcpbalancer" "test" {
  name           = "tfacclb"
  namespace      = "tenant-root"
  replicas       = 1
  whitelist_http = true
  whitelist      = ["192.0.2.0/24"]
}
`
	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { testAccPreCheck(t) },
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		CheckDestroy:             checkApplicationDestroy(client.TCPBalancerResource(), "cozystack_tcpbalancer"),
		Steps: []resource.TestStep{
			{
				Config: config,
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr("cozystack_tcpbalancer.test", "id", "tenant-root/tfacclb"),
					resource.TestCheckResourceAttr("cozystack_tcpbalancer.test", "whitelist.0", "192.0.2.0/24"),
				),
			},
			{
				ResourceName:            "cozystack_tcpbalancer.test",
				ImportState:             true,
				ImportStateId:           "tenant-root/tfacclb",
				ImportStateVerify:       true,
				ImportStateVerifyIgnore: []string{"wait_for_ready", "wait_timeout", "ready", "chart_version"},
			},
		},
	})
}

func TestAccHarborResource(t *testing.T) {
	config := func(attributes string) string {
		return fmt.Sprintf(`
resource "cozystack_harbor" "test" {
  name      = "tfacchb"
  namespace = "tenant-root"
%s
}
`, attributes)
	}
	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { testAccPreCheck(t) },
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		CheckDestroy:             checkApplicationDestroy(client.HarborResource(), "cozystack_harbor"),
		Steps: []resource.TestStep{
			{
				Config: config(""),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr("cozystack_harbor.test", "id", "tenant-root/tfacchb"),
				),
			},
			{
				Config: config(`
  core  = { resources = { memory = "1Gi" } }
  trivy = { enabled = false }`),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr("cozystack_harbor.test", "core.resources.memory", "1Gi"),
					resource.TestCheckResourceAttr("cozystack_harbor.test", "core.replicas", "1"),
					resource.TestCheckResourceAttr("cozystack_harbor.test", "trivy.enabled", "false"),
				),
			},
			{
				Config: config("  core = { resources = {} }"),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckNoResourceAttr("cozystack_harbor.test", "core.resources.memory"),
					resource.TestCheckResourceAttr("cozystack_harbor.test", "trivy.enabled", "false"),
				),
			},
			{
				ResourceName:            "cozystack_harbor.test",
				ImportState:             true,
				ImportStateId:           "tenant-root/tfacchb",
				ImportStateVerify:       true,
				ImportStateVerifyIgnore: []string{"wait_for_ready", "wait_timeout", "ready", "chart_version"},
			},
		},
	})
}

func TestAccVPCResource(t *testing.T) {
	config := `
resource "cozystack_vpc" "test" {
  name      = "tfaccvpc"
  namespace = "tenant-root"
  subnets = [
    { name = "web", cidr = "10.0.0.0/24" },
  ]
}
`
	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { testAccPreCheck(t) },
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		CheckDestroy:             checkApplicationDestroy(client.VPCResource(), "cozystack_vpc"),
		Steps: []resource.TestStep{
			{
				Config: config,
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr("cozystack_vpc.test", "id", "tenant-root/tfaccvpc"),
					resource.TestCheckResourceAttr("cozystack_vpc.test", "subnets.0.name", "web"),
				),
			},
			{
				ResourceName:            "cozystack_vpc.test",
				ImportState:             true,
				ImportStateId:           "tenant-root/tfaccvpc",
				ImportStateVerify:       true,
				ImportStateVerifyIgnore: []string{"wait_for_ready", "wait_timeout", "ready", "chart_version"},
			},
		},
	})
}

func TestAccVMDiskResource(t *testing.T) {
	config := `
resource "cozystack_vmdisk" "test" {
  name      = "tfaccdisk"
  namespace = "tenant-root"
  storage   = "1Gi"
  source = {
    http = { url = "http://download.cirros-cloud.net/0.6.2/cirros-0.6.2-x86_64-disk.img" }
  }
}
`
	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { testAccPreCheck(t) },
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		CheckDestroy:             checkApplicationDestroy(client.VMDiskResource(), "cozystack_vmdisk"),
		Steps: []resource.TestStep{
			{
				Config: config,
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr("cozystack_vmdisk.test", "id", "tenant-root/tfaccdisk"),
					resource.TestCheckResourceAttrSet("cozystack_vmdisk.test", "source.http.url"),
				),
			},
			{
				ResourceName:            "cozystack_vmdisk.test",
				ImportState:             true,
				ImportStateId:           "tenant-root/tfaccdisk",
				ImportStateVerify:       true,
				ImportStateVerifyIgnore: []string{"wait_for_ready", "wait_timeout", "ready", "chart_version"},
			},
		},
	})
}

func TestAccKafkaResource(t *testing.T) {
	config := func(attributes string) string {
		return fmt.Sprintf(`
resource "cozystack_kafka" "test" {
  name      = "tfacckafka"
  namespace = "tenant-root"
%s
}
`, attributes)
	}
	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { testAccPreCheck(t) },
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		CheckDestroy:             checkApplicationDestroy(client.KafkaResource(), "cozystack_kafka"),
		Steps: []resource.TestStep{
			{
				Config: config(`
  kafka  = { replicas = 1 }
  topics = [{ name = "events", partitions = 1, replicas = 1 }]
  users  = { app = {} }`),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr("cozystack_kafka.test", "id", "tenant-root/tfacckafka"),
					resource.TestCheckResourceAttr("cozystack_kafka.test", "topics.0.name", "events"),
					resource.TestCheckResourceAttr("cozystack_kafka.test", "kafka.replicas", "1"),
					resource.TestCheckResourceAttr("cozystack_kafka.test", "kafka.size", "10Gi"),
					resource.TestCheckResourceAttr("cozystack_kafka.test", "kafka.controller_storage_size", "5Gi"),
					resource.TestCheckResourceAttr("cozystack_kafka.test", "version", "v4.3"),
					resource.TestCheckResourceAttr("cozystack_kafka.test", "users.%", "1"),
				),
			},
			{
				Config: config(`
  kafka  = { resources = { memory = "1Gi" } }
  topics = [{ name = "events", partitions = 1, replicas = 1, config = jsonencode({ "retention.ms" = 3600000 }) }]`),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr("cozystack_kafka.test", "kafka.replicas", "1"),
					resource.TestCheckResourceAttr("cozystack_kafka.test", "kafka.resources.memory", "1Gi"),
					resource.TestCheckResourceAttr("cozystack_kafka.test", "topics.0.config", `{"retention.ms":3600000}`),
					resource.TestCheckResourceAttr("cozystack_kafka.test", "users.%", "0"),
				),
			},
			{
				Config: config("  kafka = { resources = {} }"),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr("cozystack_kafka.test", "topics.#", "1"),
					resource.TestCheckNoResourceAttr("cozystack_kafka.test", "kafka.resources.memory"),
				),
			},
			{
				ResourceName:            "cozystack_kafka.test",
				ImportState:             true,
				ImportStateId:           "tenant-root/tfacckafka",
				ImportStateVerify:       true,
				ImportStateVerifyIgnore: []string{"wait_for_ready", "wait_timeout", "ready", "chart_version"},
			},
		},
	})
}

func TestAccFoundationDBResource(t *testing.T) {
	config := func(attributes string) string {
		return fmt.Sprintf(`
resource "cozystack_foundationdb" "test" {
  name      = "tfaccfdb"
  namespace = "tenant-root"
  storage   = { size = "1Gi" }
%s
}
`, attributes)
	}
	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { testAccPreCheck(t) },
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		CheckDestroy:             checkApplicationDestroy(client.FoundationDBResource(), "cozystack_foundationdb"),
		Steps: []resource.TestStep{
			{
				Config: config(""),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr("cozystack_foundationdb.test", "id", "tenant-root/tfaccfdb"),
					resource.TestCheckResourceAttr("cozystack_foundationdb.test", "storage.size", "1Gi"),
					resource.TestCheckResourceAttr("cozystack_foundationdb.test", "image_type", "split"),
				),
			},
			{
				Config: config(`
  cluster   = { process_counts = { stateless = 2 } }
  resources = { memory = "1Gi" }`),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr("cozystack_foundationdb.test", "cluster.process_counts.stateless", "2"),
					resource.TestCheckResourceAttr("cozystack_foundationdb.test", "cluster.redundancy_mode", "double"),
					resource.TestCheckResourceAttr("cozystack_foundationdb.test", "resources.memory", "1Gi"),
				),
			},
			{
				Config: config("  resources = {}"),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr("cozystack_foundationdb.test", "cluster.process_counts.stateless", "2"),
					resource.TestCheckNoResourceAttr("cozystack_foundationdb.test", "resources.memory"),
				),
			},
			{
				ResourceName:            "cozystack_foundationdb.test",
				ImportState:             true,
				ImportStateId:           "tenant-root/tfaccfdb",
				ImportStateVerify:       true,
				ImportStateVerifyIgnore: []string{"wait_for_ready", "wait_timeout", "ready", "chart_version"},
			},
		},
	})
}

func TestAccVMInstanceResource(t *testing.T) {
	config := `
resource "cozystack_vminstance" "test" {
  name           = "tfaccvm"
  namespace      = "tenant-root"
  instance_type  = "u1.medium"
  external_ports = [22, 443]
}
`
	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { testAccPreCheck(t) },
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		CheckDestroy:             checkApplicationDestroy(client.VMInstanceResource(), "cozystack_vminstance"),
		Steps: []resource.TestStep{
			{
				Config: config,
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr("cozystack_vminstance.test", "id", "tenant-root/tfaccvm"),
					resource.TestCheckResourceAttr("cozystack_vminstance.test", "instance_type", "u1.medium"),
					resource.TestCheckResourceAttr("cozystack_vminstance.test", "external_ports.0", "22"),
				),
			},
			{
				ResourceName:            "cozystack_vminstance.test",
				ImportState:             true,
				ImportStateId:           "tenant-root/tfaccvm",
				ImportStateVerify:       true,
				ImportStateVerifyIgnore: []string{"wait_for_ready", "wait_timeout", "ready", "chart_version"},
			},
		},
	})
}

func kubernetesAccConfig(host string) string {
	return fmt.Sprintf(`
resource "cozystack_kubernetes" "test" {
  name      = "tfacck8s"
  namespace = "tenant-root"
  version   = "v1.35"
  host      = %[1]q
}
`, host)
}

func TestAccKubernetesResource(t *testing.T) {
	config := kubernetesAccConfig("tfacck8s.example.test")
	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { testAccPreCheck(t) },
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		CheckDestroy:             checkApplicationDestroy(client.KubernetesResource(), "cozystack_kubernetes"),
		Steps: []resource.TestStep{
			{
				Config: config,
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr("cozystack_kubernetes.test", "id", "tenant-root/tfacck8s"),
					resource.TestCheckResourceAttr("cozystack_kubernetes.test", "host", "tfacck8s.example.test"),
					resource.TestCheckResourceAttr("cozystack_kubernetes.test", "control_plane.replicas", "2"),
					resource.TestCheckResourceAttr("cozystack_kubernetes.test", "oidc.mode", "None"),
				),
			},
			{
				Config: kubernetesAccConfig("tfacck8s-updated.example.test"),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr("cozystack_kubernetes.test", "host", "tfacck8s-updated.example.test"),
					resource.TestCheckResourceAttr("cozystack_kubernetes.test", "oidc.mode", "None"),
				),
			},
			{
				Config: `
resource "cozystack_kubernetes" "test" {
  name      = "tfacck8s"
  namespace = "tenant-root"
  version   = "v1.35"
  host      = "tfacck8s-updated.example.test"
  oidc = {
    users = []
  }
}
`,
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr("cozystack_kubernetes.test", "oidc.users.#", "0"),
				),
			},
			{
				ResourceName:            "cozystack_kubernetes.test",
				ImportState:             true,
				ImportStateId:           "tenant-root/tfacck8s",
				ImportStateVerify:       true,
				ImportStateVerifyIgnore: []string{"wait_for_ready", "wait_timeout", "ready", "chart_version"},
			},
		},
	})
}

func TestAccNATSResource(t *testing.T) {
	config := `
resource "cozystack_nats" "test" {
  name      = "tfaccnats"
  namespace = "tenant-root"
  replicas  = 1
}
`
	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { testAccPreCheck(t) },
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		CheckDestroy:             checkApplicationDestroy(client.NATSResource(), "cozystack_nats"),
		Steps: []resource.TestStep{
			{
				Config: config,
				Check:  resource.TestCheckResourceAttr("cozystack_nats.test", "id", "tenant-root/tfaccnats"),
			},
			{
				ResourceName:            "cozystack_nats.test",
				ImportState:             true,
				ImportStateId:           "tenant-root/tfaccnats",
				ImportStateVerify:       true,
				ImportStateVerifyIgnore: []string{"wait_for_ready", "wait_timeout", "ready", "chart_version"},
			},
		},
	})
}

func TestAccOpenSearchResource(t *testing.T) {
	config := `
resource "cozystack_opensearch" "test" {
  name      = "tfaccos"
  namespace = "tenant-root"
  replicas  = 1
}
`
	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { testAccPreCheck(t) },
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		CheckDestroy:             checkApplicationDestroy(client.OpenSearchResource(), "cozystack_opensearch"),
		Steps: []resource.TestStep{
			{
				Config: config,
				Check:  resource.TestCheckResourceAttr("cozystack_opensearch.test", "id", "tenant-root/tfaccos"),
			},
			{
				ResourceName:            "cozystack_opensearch.test",
				ImportState:             true,
				ImportStateId:           "tenant-root/tfaccos",
				ImportStateVerify:       true,
				ImportStateVerifyIgnore: []string{"wait_for_ready", "wait_timeout", "ready", "chart_version"},
			},
		},
	})
}

func TestAccTenantSecretResource(t *testing.T) {
	config := `
resource "cozystack_tenant_secret" "test" {
  name      = "tfaccsecret"
  namespace = "tenant-root"
  data = {
    username = "app"
    password = "hunter2"
  }
}
`
	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { testAccPreCheck(t) },
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		CheckDestroy:             checkApplicationDestroy(client.TenantSecretResource(), "cozystack_tenant_secret"),
		Steps: []resource.TestStep{
			{
				Config: config,
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr("cozystack_tenant_secret.test", "id", "tenant-root/tfaccsecret"),
					resource.TestCheckResourceAttr("cozystack_tenant_secret.test", "data.username", "app"),
					resource.TestCheckResourceAttr("cozystack_tenant_secret.test", "type", "Opaque"),
				),
			},
			{
				ResourceName:      "cozystack_tenant_secret.test",
				ImportState:       true,
				ImportStateId:     "tenant-root/tfaccsecret",
				ImportStateVerify: true,
				// An import does not read data: it may be managed through data_wo,
				// which keeps the values out of state.
				ImportStateVerifyIgnore: []string{"data."},
			},
		},
	})
}

func TestAccSchedulingClassResource(t *testing.T) {
	config := `
resource "cozystack_scheduling_class" "test" {
  name = "tfaccsched"
  spec = jsonencode({ nodeSelector = { "kubernetes.io/os" = "linux" } })
}
`
	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { testAccPreCheck(t) },
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		CheckDestroy:             checkApplicationDestroy(client.SchedulingClassResource(), "cozystack_scheduling_class"),
		Steps: []resource.TestStep{
			{
				Config: config,
				Check:  resource.TestCheckResourceAttr("cozystack_scheduling_class.test", "id", "tfaccsched"),
			},
			{
				ResourceName:            "cozystack_scheduling_class.test",
				ImportState:             true,
				ImportStateId:           "tfaccsched",
				ImportStateVerify:       true,
				ImportStateVerifyIgnore: []string{"wait_for_ready", "wait_timeout", "ready", "chart_version"},
			},
		},
	})
}

// The tenant is created here, so the test changes no controller in use.
func TestAccIngressResource(t *testing.T) {
	config := func(settings string) string {
		return `
resource "cozystack_tenant" "test" {
  name      = "tfaccmod"
  namespace = "tenant-root"
  ingress   = true
}

resource "cozystack_ingress" "test" {
  namespace = cozystack_tenant.test.status_namespace
  ` + settings + `
}
`
	}

	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { testAccPreCheck(t) },
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		CheckDestroy:             checkApplicationDestroy(client.TenantResource(), "cozystack_tenant"),
		Steps: []resource.TestStep{
			{
				Config: config("replicas = 1"),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr("cozystack_ingress.test", "id", "tenant-tfaccmod/ingress"),
					resource.TestCheckResourceAttr("cozystack_ingress.test", "replicas", "1"),
				),
			},
			{
				ResourceName:            "cozystack_ingress.test",
				ImportState:             true,
				ImportStateId:           "tenant-tfaccmod",
				ImportStateVerify:       true,
				ImportStateVerifyIgnore: []string{"wait_for_ready", "wait_timeout", "ready", "chart_version"},
			},
			{
				Config: config(`whitelist = ["192.0.2.0/24"]`),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr("cozystack_ingress.test", "replicas", "1"),
					resource.TestCheckResourceAttr("cozystack_ingress.test", "whitelist.0", "192.0.2.0/24"),
				),
			},
		},
	})
}
