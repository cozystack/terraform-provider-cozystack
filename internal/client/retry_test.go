package client_test

import (
	"context"
	"testing"
	"testing/synctest"
	"time"

	"github.com/cockroachdb/errors"

	"github.com/cozystack/terraform-provider-cozystack/internal/client"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	"k8s.io/apimachinery/pkg/runtime"
	k8stesting "k8s.io/client-go/testing"
)

// conflictingUpdates makes the first count updates fail on a conflict and
// records when each attempt was made.
func conflictingUpdates(count int) (*client.Client, *[]time.Time) {
	fake := newFake(seedPostgres(map[string]any{"replicas": int64(2)}))
	attempts := &[]time.Time{}

	fake.PrependReactor("update", "postgreses", func(_ k8stesting.Action) (bool, runtime.Object, error) {
		*attempts = append(*attempts, time.Now())

		if len(*attempts) <= count {
			return true, nil, conflict()
		}

		return false, nil, nil
	})

	return client.New(fake), attempts
}

func updateReplicas(ctx context.Context, api *client.Client) error {
	_, err := api.Update(ctx, client.PostgresResource(), &client.Application{
		Name: "db", Namespace: "tenant-root", Spec: map[string]any{"replicas": int64(3)},
	})

	return err //nolint:wrapcheck // the tests inspect the error of Update itself
}

func TestUpdate_OutlastsSeveralConflicts(t *testing.T) {
	t.Parallel()

	synctest.Test(t, func(t *testing.T) {
		api, attempts := conflictingUpdates(5)

		if err := updateReplicas(context.Background(), api); err != nil {
			t.Fatalf("Update() error = %v, want success on the sixth attempt", err)
		}

		if len(*attempts) != 6 {
			t.Fatalf("update attempts = %d, want 6", len(*attempts))
		}

		for i := 1; i < len(*attempts); i++ {
			if pause := (*attempts)[i].Sub((*attempts)[i-1]); pause <= 0 {
				t.Errorf("attempt %d followed the previous one at once", i+1)
			}
		}
	})
}

func TestUpdateSecretObject_OutlastsSeveralConflicts(t *testing.T) {
	t.Parallel()

	synctest.Test(t, func(t *testing.T) {
		fake := newSecretFake()
		api := client.New(fake)
		res := client.TenantSecretResource()
		secret := client.SecretObject{Name: "creds", Namespace: "tenant-root", Type: "Opaque"}

		_, err := api.CreateSecretObject(context.Background(), res, &secret)
		if err != nil {
			t.Fatalf("CreateSecretObject() error = %v", err)
		}

		attempts := 0

		fake.PrependReactor("update", "tenantsecrets", func(_ k8stesting.Action) (bool, runtime.Object, error) {
			attempts++
			if attempts <= 5 {
				return true, nil, conflict()
			}

			return false, nil, nil
		})

		secret.Data = map[string][]byte{"token": []byte("new")}

		_, err = api.UpdateSecretObject(context.Background(), res, &secret)
		if err != nil || attempts != 6 {
			t.Fatalf("UpdateSecretObject() error = %v after %d attempts, want success on the sixth", err, attempts)
		}

		stored, err := api.GetSecretObject(context.Background(), res, "tenant-root", "creds")
		if err != nil || string(stored.Data["token"]) != "new" {
			t.Errorf("stored data = %q (%v), want the written token", stored.Data, err)
		}
	})
}

func TestUpdate_GivesUpOnEndlessConflicts(t *testing.T) {
	t.Parallel()

	synctest.Test(t, func(t *testing.T) {
		api, attempts := conflictingUpdates(1000)
		start := time.Now()

		err := updateReplicas(context.Background(), api)
		if !apierrors.IsConflict(err) {
			t.Errorf("Update() error = %v, want a conflict", err)
		}

		if len(*attempts) != 10 {
			t.Errorf("update attempts = %d, want 10", len(*attempts))
		}

		if took := time.Since(start); took < 15*time.Second || took > time.Minute {
			t.Errorf("Update() gave up after %v, want it patient and bounded", took)
		}
	})
}

func TestUpdate_StopsRetryingWhenTheContextEnds(t *testing.T) {
	t.Parallel()

	synctest.Test(t, func(t *testing.T) {
		api, _ := conflictingUpdates(1000)

		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		defer cancel()

		start := time.Now()
		err := updateReplicas(ctx, api)

		if !errors.Is(err, context.DeadlineExceeded) || !apierrors.IsConflict(err) {
			t.Errorf("Update() error = %v, want the deadline and the conflict", err)
		}

		if took := time.Since(start); took > 2*time.Second {
			t.Errorf("Update() returned after %v, past the deadline", took)
		}
	})
}
