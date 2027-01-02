package app

import (
	"context"
	"errors"
	"sync"
	"testing"
	"time"

	"src.solsynth.dev/islandui/iuf/plugins/biometrics"
	"src.solsynth.dev/islandui/iuf/ui"
)

type memBioSecrets struct {
	mu   sync.Mutex
	data map[string][]byte
}

func newMemBioSecrets() *memBioSecrets {
	return &memBioSecrets{data: map[string][]byte{}}
}

func (m *memBioSecrets) Get(key string) ([]byte, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	v, ok := m.data[key]
	if !ok {
		return nil, errors.New("not found")
	}
	return append([]byte(nil), v...), nil
}

func (m *memBioSecrets) Set(key string, value []byte) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.data[key] = append([]byte(nil), value...)
	return nil
}

func (m *memBioSecrets) Delete(key string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	delete(m.data, key)
	return nil
}

func TestBiometricUnlockFlow(t *testing.T) {
	secrets := newMemBioSecrets()
	var authErr error
	var authCalls int
	application := New(Options{
		DataDir: t.TempDir(),
		Store:   newMemSettings(),
		Secrets: secrets,
		BiometricsAvailable: func(context.Context) (biometrics.Kind, error) {
			return biometrics.TouchID, nil
		},
		BiometricsAuth: func(context.Context, string) error {
			authCalls++
			return authErr
		},
	})
	tt := ui.NewTester(application.View, 1200, 800)
	tt.Frame()

	if err := application.createVault("Personal", "secret-pw"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()

	// Enable biometric unlock while the vault is unlocked.
	application.EnableBiometricUnlock()
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		tt.Frame()
		if !application.biometricBusy.Peek() && application.biometricEnabled.Peek() {
			break
		}
		time.Sleep(5 * time.Millisecond)
	}
	if !application.biometricEnabled.Peek() {
		t.Fatal("expected biometric unlock to be enabled")
	}
	if authCalls != 1 {
		t.Fatalf("authCalls = %d, want 1", authCalls)
	}

	// Lock and verify the gate shows the Touch ID unlock button.
	application.Lock()
	tt.Frame()
	if !tt.HasText("Unlock with Touch ID") {
		t.Fatalf("gate missing Touch ID button: %q", tt.Texts())
	}
	noUntracked(t, tt)

	// Canceling biometrics leaves the vault locked with no error.
	authErr = biometrics.ErrCanceled
	if err := tt.Click("Unlock with Touch ID"); err != nil {
		t.Fatal(err)
	}
	deadline = time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		tt.Frame()
		if !application.biometricBusy.Peek() && authCalls >= 2 {
			break
		}
		time.Sleep(5 * time.Millisecond)
	}
	if application.unlocked.Peek() {
		t.Fatal("vault should stay locked when biometrics are canceled")
	}
	if got := application.gateError.Peek(); got != "" {
		t.Fatalf("expected no error on cancel, got %q", got)
	}

	// Succeeding with empty password unlocks the vault via biometrics.
	authErr = nil
	if err := tt.Click("Unlock"); err != nil {
		t.Fatal(err)
	}
	deadline = time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		tt.Frame()
		if application.unlocked.Peek() {
			break
		}
		time.Sleep(5 * time.Millisecond)
	}
	if !application.unlocked.Peek() {
		t.Fatalf("vault did not unlock via biometrics; error=%q", application.gateError.Peek())
	}

	// Disabling removes the key and hides the Touch ID button.
	application.DisableBiometricUnlock()
	application.Lock()
	tt.Frame()
	if tt.HasText("Unlock with Touch ID") {
		t.Fatal("Touch ID button should disappear after disabling")
	}
}

func TestSettingsStorageShowsBiometricRow(t *testing.T) {
	application := New(Options{
		DataDir: t.TempDir(),
		Store:   newMemSettings(),
		Secrets: newMemBioSecrets(),
		BiometricsAvailable: func(context.Context) (biometrics.Kind, error) {
			return biometrics.TouchID, nil
		},
		BiometricsAuth: func(context.Context, string) error {
			return nil
		},
	})
	if err := application.createVault("Personal", "secret-pw"); err != nil {
		t.Fatal(err)
	}
	application.settingsTab.Set("storage")
	tt := ui.NewTester(application.View, 1200, 800)
	application.openAuxPage("settings")
	tt.Frame()
	if !tt.HasText("Biometric unlock") {
		t.Fatalf("storage settings missing Biometric unlock row; avail=%v kind=%q texts=%q",
			application.biometricAvailable.Peek(), application.biometricKind.Peek(), tt.Texts())
	}
	noUntracked(t, tt)
}
