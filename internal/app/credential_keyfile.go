package app

import (
	"errors"
	"os"
	"strings"

	"golang.org/x/crypto/ssh"

	"maidkit/internal/model"

	"src.solsynth.dev/islandui/iuf"
)

// credentialKeyFilePicker asks for a private-key file path. Tests replace it
// so the import flow runs without a native dialog.
var credentialKeyFilePicker = defaultCredentialKeyFilePicker

func defaultCredentialKeyFilePicker() (string, error) {
	paths, err := iuf.Dialog.Open(iuf.OpenDialogOptions{
		Title: "Import private key",
		Filters: []iuf.FileFilter{
			{Name: "Private keys", Extensions: []string{"pem", "key", "ppk", "txt"}},
			{Name: "All files", Extensions: []string{"*"}},
		},
	})
	if err != nil {
		return "", err
	}
	if len(paths) == 0 {
		return "", nil
	}
	return paths[0], nil
}

// readCredentialKeyFile reads a selected private-key file.
func readCredentialKeyFile(path string) (string, error) {
	path = strings.TrimSpace(path)
	if path == "" {
		return "", nil
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return "", err
	}
	return string(data), nil
}

// importCredentialKeyFile imports a private key into the credential dialog.
func (a *App) importCredentialKeyFile(form *credentialForm) {
	if form == nil {
		return
	}
	path, err := credentialKeyFilePicker()
	if err != nil {
		form.errorMsg.Set("Could not open the key file: " + err.Error())
		return
	}
	key, err := readCredentialKeyFile(path)
	if err != nil {
		form.errorMsg.Set("Could not read the key file: " + err.Error())
		return
	}
	if key == "" {
		return
	}
	form.kind.Set(string(model.CredentialPrivateKey))
	form.privateKey.Set(key)
	form.errorMsg.Set("")
}

// importServerKeyFile imports a private key into the server editor.
func (a *App) importServerKeyFile(form *serverForm) {
	if form == nil {
		return
	}
	path, err := credentialKeyFilePicker()
	if err != nil {
		form.formError.Set("Could not open the key file: " + err.Error())
		return
	}
	key, err := readCredentialKeyFile(path)
	if err != nil {
		form.formError.Set("Could not read the key file: " + err.Error())
		return
	}
	if key == "" {
		return
	}
	form.privateKey.Set(key)
	form.formError.Set("")
}

// privateKeyNeedsPassphrase reports whether a private key is encrypted and
// therefore unusable without its passphrase.
func privateKeyNeedsPassphrase(key string) bool {
	_, err := ssh.ParsePrivateKey([]byte(key))
	if err == nil {
		return false
	}
	var missing *ssh.PassphraseMissingError
	return errors.As(err, &missing)
}
