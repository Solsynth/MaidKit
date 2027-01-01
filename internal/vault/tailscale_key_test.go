package vault

import (
	"context"
	"path/filepath"
	"strings"
	"testing"
)

func TestTailscaleAuthKeyRoundTrip(t *testing.T) {
	ctx := context.Background()
	v, err := Create(ctx, filepath.Join(t.TempDir(), "ts.maidkit"), "pw")
	if err != nil {
		t.Fatal(err)
	}
	defer v.Close()
	key := "ts-auth-key-for-test"
	if err := v.StoreTailscaleAuthKey(ctx, key); err != nil {
		t.Fatal(err)
	}
	got, err := v.TailscaleAuthKey(ctx)
	if err != nil || got != key {
		t.Fatalf("key = %q err=%v", got, err)
	}
	// Ciphertext must not contain the plaintext.
	m, err := v.metadata(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if m.EncryptedTailscaleKey == nil || strings.Contains(*m.EncryptedTailscaleKey, "tskey-auth") {
		t.Fatalf("ciphertext = %v", m.EncryptedTailscaleKey)
	}
	if err := v.ClearTailscaleAuthKey(ctx); err != nil {
		t.Fatal(err)
	}
	got, err = v.TailscaleAuthKey(ctx)
	if err != nil || got != "" {
		t.Fatalf("cleared key = %q err=%v", got, err)
	}
}
