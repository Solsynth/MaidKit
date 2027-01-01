package app

import (
	"context"
	"testing"

	"maidkit/internal/store"
	"maidkit/internal/vault"
)

func openStoreForTest(t *testing.T, v *vault.Vault) *store.Store {
	t.Helper()
	if err := v.Unlock(context.Background(), "ext-pass"); err != nil {
		t.Fatal(err)
	}
	return store.New(v)
}
