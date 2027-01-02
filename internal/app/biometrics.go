package app

import (
	"context"
	"encoding/base64"
	"errors"
	"strings"

	"src.solsynth.dev/islandui/iuf/blueprints/iui"
	"src.solsynth.dev/islandui/iuf/plugins/biometrics"
	s "src.solsynth.dev/islandui/iuf/style"
	"src.solsynth.dev/islandui/iuf/ui"
)

const biometricKeyPrefix = "maidkit_vault_data_key_"

func (a *App) biometricSecretStore() secretStore {
	if a.opts.Secrets != nil {
		return a.opts.Secrets
	}
	return iufCloudSecrets{}
}

type secretStore interface {
	Get(key string) ([]byte, error)
	Set(key string, value []byte) error
	Delete(key string) error
}

func (a *App) biometricKeyForVault(path string) string {
	persisted := a.files.PersistedPath(path)
	if persisted == "" {
		persisted = path
	}
	return biometricKeyPrefix + base64.RawURLEncoding.EncodeToString([]byte(persisted))
}

func (a *App) biometricAvailableFunc() func(context.Context) (biometrics.Kind, error) {
	if a.opts.BiometricsAvailable != nil {
		return a.opts.BiometricsAvailable
	}
	return biometrics.Available
}

func (a *App) biometricAuthFunc() func(context.Context, string) error {
	if a.opts.BiometricsAuth != nil {
		return a.opts.BiometricsAuth
	}
	return biometrics.Authenticate
}

func biometricUnlockLabel(kind biometrics.Kind) string {
	switch kind {
	case biometrics.TouchID:
		return "Touch ID"
	case biometrics.FaceID:
		return "Face ID"
	case biometrics.Iris:
		return "Optic ID"
	case biometrics.DeviceCode:
		return "system authentication"
	default:
		return "biometrics"
	}
}

// refreshBiometricState checks device capability and whether the current vault
// has a saved key in the OS credential store.
func (a *App) refreshBiometricState() {
	if a.biometricAvailable == nil || a.biometricEnabled == nil || a.biometricKind == nil {
		return
	}
	kind, err := a.biometricAvailableFunc()(a.ctx)
	if err != nil || kind == biometrics.None {
		a.biometricKind.Set(biometrics.None)
		a.biometricAvailable.Set(false)
		a.biometricEnabled.Set(false)
		return
	}
	a.biometricKind.Set(kind)
	a.biometricAvailable.Set(true)
	if a.vaultPath == "" {
		a.biometricEnabled.Set(false)
		return
	}
	key := a.biometricKeyForVault(a.vaultPath)
	raw, err := a.biometricSecretStore().Get(key)
	a.biometricEnabled.Set(err == nil && len(strings.TrimSpace(string(raw))) > 0)
}

// unlockPrimary submits the gate form, falling back to biometric unlock when
// the password field is empty and biometrics are enabled for the active vault.
func (a *App) unlockPrimary() {
	if a.biometricBusy.Peek() {
		return
	}
	if a.gatePassword.Peek() == "" && a.biometricAvailable.Peek() && a.biometricEnabled.Peek() {
		a.UnlockWithBiometrics()
		return
	}
	a.Unlock()
}

// UnlockWithBiometrics prompts the user via IUF's biometrics plugin off the
// main goroutine, then reads the vault data key from the OS credential store
// and unlocks the active vault.
func (a *App) UnlockWithBiometrics() {
	if a.vault == nil || a.biometricBusy.Peek() {
		return
	}
	secretKey := a.biometricKeyForVault(a.vaultPath)
	store := a.biometricSecretStore()
	authFn := a.biometricAuthFunc()
	a.gateError.Set("")
	a.biometricBusy.Set(true)
	go func() {
		raw, err := store.Get(secretKey)
		if err != nil || len(strings.TrimSpace(string(raw))) == 0 {
			a.post(func() {
				a.biometricBusy.Set(false)
				a.biometricEnabled.Set(false)
				a.gateError.Set("Biometric unlock is not enabled for this vault. Unlock with your password and enable it in Settings.")
			})
			return
		}
		if err := authFn(a.ctx, "Unlock MaidKit vault"); err != nil {
			a.post(func() {
				a.biometricBusy.Set(false)
				if errors.Is(err, biometrics.ErrCanceled) {
					return
				}
				a.gateError.Set("Biometric unlock failed: " + err.Error())
			})
			return
		}
		encoded := strings.TrimSpace(string(raw))
		a.post(func() {
			a.biometricBusy.Set(false)
			if a.vault == nil {
				return
			}
			if err := a.vault.UnlockWithDataKey(a.ctx, encoded); err != nil {
				a.gateError.Set("Stored biometric key is no longer valid. Unlock with your password and re-enable biometric unlock.")
				return
			}
			a.afterUnlock()
		})
	}()
}

// EnableBiometricUnlock verifies the user with biometrics and saves the active
// vault's data key in the OS credential store.
func (a *App) EnableBiometricUnlock() {
	if a.vault == nil || !a.vault.IsUnlocked() || a.biometricBusy.Peek() {
		return
	}
	encoded, err := a.vault.ExportDataKey()
	if err != nil {
		a.notify(iui.ToneDanger, "Could not enable biometric unlock: "+err.Error())
		return
	}
	secretKey := a.biometricKeyForVault(a.vaultPath)
	store := a.biometricSecretStore()
	authFn := a.biometricAuthFunc()
	a.biometricBusy.Set(true)
	go func() {
		if err := authFn(a.ctx, "Enable biometric unlock for MaidKit"); err != nil {
			a.post(func() {
				a.biometricBusy.Set(false)
				if errors.Is(err, biometrics.ErrCanceled) {
					return
				}
				a.notify(iui.ToneDanger, "Biometric setup failed: "+err.Error())
			})
			return
		}
		if err := store.Set(secretKey, []byte(encoded)); err != nil {
			a.post(func() {
				a.biometricBusy.Set(false)
				a.notify(iui.ToneDanger, "Could not store biometric key: "+err.Error())
			})
			return
		}
		a.post(func() {
			a.biometricBusy.Set(false)
			a.biometricEnabled.Set(true)
			a.notify(iui.ToneSuccess, "Biometric unlock enabled")
		})
	}()
}

// DisableBiometricUnlock removes the active vault's saved key from the OS
// credential store.
func (a *App) DisableBiometricUnlock() {
	if a.vaultPath == "" {
		return
	}
	if err := a.biometricSecretStore().Delete(a.biometricKeyForVault(a.vaultPath)); err != nil {
		a.notify(iui.ToneDanger, "Could not disable biometric unlock: "+err.Error())
		return
	}
	a.biometricEnabled.Set(false)
	a.notify(iui.ToneInfo, "Biometric unlock disabled")
}

// biometricSettingsRow renders the enable/disable control for the active vault,
// shared between Settings → Storage and the Vault page.
func (a *App) biometricSettingsRow() {
	ui.Show(a.biometricAvailable, func() {
		ui.Dynamic(func() {
			kindLabel := biometricUnlockLabel(a.biometricKind.Get())
			enabled := a.biometricEnabled.Get()
			ui.Row().Style(s.Gap(8), s.Align(s.Center), s.PaddingTop(4)).Children(func() {
				iui.FingerprintIcon.Element(16).Style(s.TextColor(iui.Primary))
				status := "Unlock this vault with " + kindLabel
				if enabled {
					status = kindLabel + " unlock is enabled for this vault."
				}
				ui.Text(status).Style(s.Grow(1), s.FontSize(12.5), s.TextColor(iui.Dim))
				if enabled {
					iui.Button("Disable "+kindLabel, iui.ButtonOptions{
						Kind: iui.KindQuiet, OnClick: a.DisableBiometricUnlock,
					})
				} else {
					iui.Button("Enable "+kindLabel, iui.ButtonOptions{
						Kind: iui.KindNeutral, OnClick: a.EnableBiometricUnlock,
					})
				}
			})
		})
	})
}
