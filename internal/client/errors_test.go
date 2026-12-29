package client_test

import (
	"context"
	"encoding/base64"
	"io/fs"
	"net/http"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"github.com/cockroachdb/errors"

	"github.com/cozystack/terraform-provider-cozystack/internal/client"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/apimachinery/pkg/runtime/schema"
	dynamicfake "k8s.io/client-go/dynamic/fake"
	"k8s.io/client-go/rest"
	k8stesting "k8s.io/client-go/testing"
)

var errCause = errors.New("backend refused")

// errOf lets a table case return only the error of a client call.
func errOf[T any](_ T, err error) error { return err }

func errOf3[T any](_ T, _ bool, err error) error { return err }

func failOn(fake *dynamicfake.FakeDynamicClient, verb, resource string, err error) {
	fake.PrependReactor(verb, resource, func(k8stesting.Action) (bool, runtime.Object, error) {
		return true, nil, err
	})
}

func TestClientErrors_TextAndCause(t *testing.T) {
	t.Parallel()

	conflict := apierrors.NewConflict(schema.GroupResource{Group: "apps.cozystack.io", Resource: "tenants"}, "dev", errCause)
	refusal := errors.New("spec refused")
	app := client.Application{Name: "dev", Namespace: "tenant-root", Spec: map[string]any{}}
	secret := client.SecretObject{Name: "creds", Namespace: "tenant-root", Type: "Opaque"}
	tenant := client.TenantResource()
	refusing := client.TenantResource()
	refusing.Refuse = func(map[string]any) error { return refusal }
	tenantSecret := client.TenantSecretResource()
	ctx := context.Background()

	tests := []struct {
		name     string
		newFake  func(...runtime.Object) *dynamicfake.FakeDynamicClient
		seed     func(c *client.Client) error
		resource string
		verb     string
		cause    error
		want     string
		call     func(c *client.Client) error
	}{
		{
			name: "create", newFake: newFake, verb: "create", resource: "tenants", cause: errCause,
			want: "creating Tenant tenant-root/dev: backend refused",
			call: func(c *client.Client) error { return errOf(c.Create(ctx, tenant, &app)) },
		},
		{
			name: "update read", newFake: newFake, verb: "get", resource: "tenants", cause: errCause,
			want: "reading Tenant tenant-root/dev before update: backend refused",
			call: func(c *client.Client) error { return errOf(c.Update(ctx, tenant, &app)) },
		},
		{
			name: "update refused", newFake: newFake, cause: refusal,
			seed: func(c *client.Client) error { return errOf(c.Create(ctx, tenant, &app)) },
			want: "updating Tenant tenant-root/dev: spec refused",
			call: func(c *client.Client) error { return errOf(c.Update(ctx, refusing, &app)) },
		},
		{
			name: "update write", newFake: newFake, verb: "update", resource: "tenants", cause: errCause,
			seed: func(c *client.Client) error { return errOf(c.Create(ctx, tenant, &app)) },
			want: "updating Tenant tenant-root/dev: backend refused",
			call: func(c *client.Client) error { return errOf(c.Update(ctx, tenant, &app)) },
		},
		{
			name: "update conflicts exhausted", newFake: newFake, verb: "update", resource: "tenants", cause: conflict,
			seed: func(c *client.Client) error { return errOf(c.Create(ctx, tenant, &app)) },
			want: "updating Tenant tenant-root/dev: it kept changing concurrently through 10 attempts, run the apply again: " + conflict.Error(),
			call: func(c *client.Client) error { return errOf(c.Update(ctx, tenant, &app)) },
		},
		{
			name: "delete", newFake: newFake, verb: "delete", resource: "tenants", cause: errCause,
			want: "deleting Tenant tenant-root/dev: backend refused",
			call: func(c *client.Client) error { return c.Delete(ctx, tenant, "tenant-root", "dev") },
		},
		{
			name: "wait for ready", newFake: newFake, verb: "get", resource: "tenants", cause: errCause,
			want: "waiting for Tenant tenant-root/dev to become ready: backend refused",
			call: func(c *client.Client) error {
				return errOf3(c.WaitForFreshReady(ctx, tenant, "tenant-root", "dev", time.Second, nil))
			},
		},
		{
			name: "secret object create", newFake: newSecretFake, verb: "create", resource: "tenantsecrets", cause: errCause,
			want: "creating TenantSecret tenant-root/creds: backend refused",
			call: func(c *client.Client) error { return errOf(c.CreateSecretObject(ctx, tenantSecret, &secret)) },
		},
		{
			name: "secret object update read", newFake: newSecretFake, verb: "get", resource: "tenantsecrets", cause: errCause,
			want: "reading TenantSecret tenant-root/creds before update: backend refused",
			call: func(c *client.Client) error { return errOf(c.UpdateSecretObject(ctx, tenantSecret, &secret)) },
		},
		{
			name: "secret object update write", newFake: newSecretFake, verb: "update", resource: "tenantsecrets", cause: errCause,
			seed: func(c *client.Client) error { return errOf(c.CreateSecretObject(ctx, tenantSecret, &secret)) },
			want: "updating TenantSecret tenant-root/creds: backend refused",
			call: func(c *client.Client) error { return errOf(c.UpdateSecretObject(ctx, tenantSecret, &secret)) },
		},
		{
			name: "secret object conflicts exhausted", newFake: newSecretFake, verb: "update", resource: "tenantsecrets", cause: conflict,
			seed: func(c *client.Client) error { return errOf(c.CreateSecretObject(ctx, tenantSecret, &secret)) },
			want: "updating TenantSecret tenant-root/creds: it kept changing concurrently through 10 attempts, run the apply again: " + conflict.Error(),
			call: func(c *client.Client) error { return errOf(c.UpdateSecretObject(ctx, tenantSecret, &secret)) },
		},
		{
			name: "read secret", newFake: newOutputsFake, verb: "get", resource: "secrets", cause: errCause,
			want: "reading secret tenant-root/pg-app: backend refused",
			call: func(c *client.Client) error { return errOf3(c.GetSecretData(ctx, "tenant-root", "pg-app")) },
		},
		{
			name: "read service", newFake: newOutputsFake, verb: "get", resource: "services", cause: errCause,
			want: "reading service tenant-root/pg-rw: backend refused",
			call: func(c *client.Client) error { return errOf3(c.GetServiceEndpoint(ctx, "tenant-root", "pg-rw")) },
		},
		{
			name: "read vmi", newFake: newOutputsFake, verb: "get", resource: "virtualmachineinstances", cause: errCause,
			want: "reading virtualmachineinstance tenant-root/vm: backend refused",
			call: func(c *client.Client) error { return errOf3(c.GetVMIAddresses(ctx, "tenant-root", "vm")) },
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			// The retries of a conflict sleep.
			synctest.Test(t, func(t *testing.T) {
				fake := tt.newFake()
				c := client.New(fake)

				if tt.seed != nil {
					if err := tt.seed(c); err != nil {
						t.Fatalf("seed error = %v", err)
					}
				}

				if tt.verb != "" {
					failOn(fake, tt.verb, tt.resource, tt.cause)
				}

				err := tt.call(c)
				if err == nil {
					t.Fatal("error = nil, want error")
				}

				if err.Error() != tt.want {
					t.Errorf("error text = %q, want %q", err.Error(), tt.want)
				}

				if !errors.Is(err, tt.cause) {
					t.Errorf("errors.Is(err, cause) = false for %v", err)
				}
			})
		})
	}
}

func TestClientErrors_NotFoundSurvivesWrapping(t *testing.T) {
	t.Parallel()

	notFound := apierrors.NewNotFound(schema.GroupResource{Group: "apps.cozystack.io", Resource: "tenants"}, "dev")
	fake := newFake()
	failOn(fake, "create", "tenants", notFound)

	_, err := client.New(fake).Create(context.Background(), client.TenantResource(),
		&client.Application{Name: "dev", Namespace: "tenant-root"})
	if !client.IsNotFound(err) {
		t.Errorf("IsNotFound(%v) = false, want true through the wrapper", err)
	}
}

func TestGetSecretData_InvalidBase64NamesTheKey(t *testing.T) {
	t.Parallel()

	secret := secretObject("tenant-root", "pg-app", nil)
	secret.Object["data"] = map[string]any{"password": "!!not-base64!!"}

	_, _, err := client.New(newOutputsFake(secret)).GetSecretData(context.Background(), "tenant-root", "pg-app")
	if err == nil {
		t.Fatal("error = nil, want decode error")
	}

	const prefix = `decoding secret key "password" in tenant-root/pg-app: `
	if !strings.HasPrefix(err.Error(), prefix) {
		t.Errorf("error text = %q, want prefix %q", err.Error(), prefix)
	}

	var corrupt base64.CorruptInputError
	if !errors.As(err, &corrupt) {
		t.Errorf("errors.As(%v, base64.CorruptInputError) = false, want the decode cause", err)
	}
}

func TestNewForConfig_WrapsBuildFailure(t *testing.T) {
	t.Parallel()

	_, err := client.NewForConfig(&rest.Config{
		Host:            "https://api.example.test",
		TLSClientConfig: rest.TLSClientConfig{CertFile: "client.crt", KeyFile: "client.key"},
		Transport:       http.DefaultTransport,
	})
	if err == nil {
		t.Fatal("error = nil, want the dynamic client build failure")
	}

	if !strings.HasPrefix(err.Error(), "creating dynamic client: ") || errors.UnwrapAll(err).Error() == err.Error() {
		t.Errorf("error = %v, want a wrapped %q failure", err, "creating dynamic client")
	}
}

func TestRestConfig_LoadFailuresKeepTheirCause(t *testing.T) {
	t.Setenv("KUBERNETES_SERVICE_HOST", "")
	t.Setenv("KUBERNETES_SERVICE_PORT", "")

	_, err := (&client.Config{InCluster: true}).RestConfig()
	if !errors.Is(err, rest.ErrNotInCluster) {
		t.Errorf("in-cluster error = %v, want rest.ErrNotInCluster in the chain", err)
	}

	if err != nil && !strings.HasPrefix(err.Error(), "loading in-cluster config: ") {
		t.Errorf("in-cluster error text = %q, want the loading in-cluster config prefix", err.Error())
	}

	_, err = (&client.Config{ConfigPath: "testdata/does-not-exist"}).RestConfig()
	if err == nil || !strings.HasPrefix(err.Error(), "loading kubeconfig: ") || !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("kubeconfig error = %v, want a wrapped %q failure caused by a missing file", err, "loading kubeconfig")
	}
}
