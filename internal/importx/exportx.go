// Package importx implements MaidKit's connection import/export formats and
// the password-encrypted .mkb database backup. Its formats match the Flutter
// app's services so exports round-trip between the two implementations.
package importx

import (
	"context"
	"encoding/csv"
	"encoding/json"
	"fmt"
	"sort"
	"strings"
	"time"

	"maidkit/internal/model"
	"maidkit/internal/store"
	"maidkit/internal/vault"
)

// Export format constants.
const (
	FormatName    = "maidkit-connections"
	FormatVersion = 1
)

// CSVHeader is the exact column order of the CSV export.
var CSVHeader = []string{"name", "host", "port", "username", "authType", "tags", "connectionType"}

// Exporter writes connection exports from a store.
type Exporter struct {
	Store *store.Store
	Now   func() time.Time
}

type exportDocument struct {
	Format           string             `json:"format"`
	Version          int                `json:"version"`
	ExportedAt       string             `json:"exportedAt"`
	Servers          []exportServer     `json:"servers"`
	SavedCredentials []exportCredential `json:"savedCredentials"`
	Secrets          string             `json:"secrets,omitempty"`
}

type exportServer struct {
	Name                      string              `json:"name"`
	Host                      string              `json:"host"`
	Port                      int                 `json:"port"`
	Username                  string              `json:"username"`
	AuthType                  *string             `json:"authType"`
	Tags                      []string            `json:"tags"`
	FileManagementInitialPath *string             `json:"fileManagementInitialPath"`
	FileManagementFavorites   []string            `json:"fileManagementFavorites"`
	ConnectionType            string              `json:"connectionType"`
	SyncID                    *string             `json:"syncId"`
	JumpHostSyncID            *string             `json:"jumpHostSyncId"`
	Proxy                     *exportProxy        `json:"proxy,omitempty"`
	Serial                    *model.SerialConfig `json:"serial,omitempty"`
}

type exportProxy struct {
	Type     string  `json:"type"`
	Host     string  `json:"host"`
	Port     int     `json:"port"`
	Username *string `json:"username"`
}

type exportCredential struct {
	Name     string `json:"name"`
	AuthType string `json:"authType"`
}

type secretsDocument struct {
	Servers          []secretServer     `json:"servers"`
	SavedCredentials []secretCredential `json:"savedCredentials"`
}

type secretServer struct {
	Index         int                     `json:"index"`
	Credential    *model.ServerCredential `json:"credential,omitempty"`
	ProxyPassword *string                 `json:"proxyPassword,omitempty"`
	Environment   map[string]string       `json:"environment,omitempty"`
}

type secretCredential struct {
	Index      int                     `json:"index"`
	Credential *model.ServerCredential `json:"credential,omitempty"`
}

// ExportJSON renders the active servers as a MaidKit connections document.
// With a passphrase, secrets (credentials, proxy passwords and environment
// maps) ride in the encrypted `secrets` block; without one they are omitted.
func (e *Exporter) ExportJSON(ctx context.Context, passphrase *string) (string, error) {
	if e.Store.Vault() == nil {
		return "", fmt.Errorf("export: no store")
	}
	servers, creds, err := e.load(ctx)
	if err != nil {
		return "", err
	}
	credByID := make(map[int64]model.Credential, len(creds))
	for _, c := range creds {
		credByID[c.ID] = c
	}
	serverByID := make(map[int64]model.Server, len(servers))
	for _, s := range servers {
		serverByID[s.ID] = s
	}
	now := time.Now
	if e.Now != nil {
		now = e.Now
	}
	doc := exportDocument{
		Format:           FormatName,
		Version:          FormatVersion,
		ExportedAt:       now().UTC().Format("2006-01-02T15:04:05.000Z"),
		Servers:          make([]exportServer, 0, len(servers)),
		SavedCredentials: make([]exportCredential, 0, len(creds)),
	}
	for _, s := range servers {
		rec := exportServer{
			Name:                      s.Name,
			Host:                      s.Host,
			Port:                      s.Port,
			Username:                  s.Username,
			Tags:                      nonNilStrings(s.Tags),
			FileManagementFavorites:   nonNilStrings(s.FileManagementFavorites),
			ConnectionType:            string(s.ConnectionType),
			FileManagementInitialPath: s.FileManagementInitialPath,
		}
		if s.CredentialID != nil {
			if c, ok := credByID[*s.CredentialID]; ok {
				t := string(c.Type)
				rec.AuthType = &t
			}
		}
		if s.SyncID != "" {
			id := s.SyncID
			rec.SyncID = &id
		}
		if s.JumpHostServerID != nil {
			if jump, ok := serverByID[*s.JumpHostServerID]; ok && jump.SyncID != "" {
				id := jump.SyncID
				rec.JumpHostSyncID = &id
			}
		}
		if p := s.Proxy; p != nil && p.Type != "" && p.Type != model.ProxyNone && p.Host != "" {
			port := p.Port
			if port == 0 {
				port = 1080
			}
			rec.Proxy = &exportProxy{Type: string(p.Type), Host: p.Host, Port: port, Username: p.Username}
		}
		if s.ConnectionType == model.ConnectionSerial && s.Serial != nil {
			rec.Serial = s.Serial
		}
		doc.Servers = append(doc.Servers, rec)
	}
	for _, c := range creds {
		doc.SavedCredentials = append(doc.SavedCredentials, exportCredential{Name: c.Name, AuthType: string(c.Type)})
	}
	if passphrase != nil {
		secrets := secretsDocument{
			Servers:          make([]secretServer, 0, len(servers)),
			SavedCredentials: make([]secretCredential, 0, len(creds)),
		}
		for i, s := range servers {
			entry := secretServer{Index: i}
			if s.CredentialID != nil {
				if c, ok := credByID[*s.CredentialID]; ok {
					cred, err := e.Store.DecryptCredential(ctx, c)
					if err != nil {
						return "", err
					}
					entry.Credential = &cred
				}
			}
			if s.EncryptedProxyPassword != nil && s.ProxyPasswordNonce != nil && *s.EncryptedProxyPassword != "" {
				plain, err := e.Store.VaultDecrypt(vault.Sealed{
					Bytes: *s.EncryptedProxyPassword, Nonce: *s.ProxyPasswordNonce,
				}, "server-proxy-password")
				if err != nil {
					return "", err
				}
				entry.ProxyPassword = &plain
			}
			if len(s.Environment) > 0 {
				entry.Environment = s.Environment
			}
			secrets.Servers = append(secrets.Servers, entry)
		}
		for i, c := range creds {
			cred, err := e.Store.DecryptCredential(ctx, c)
			if err != nil {
				return "", err
			}
			secrets.SavedCredentials = append(secrets.SavedCredentials, secretCredential{Index: i, Credential: &cred})
		}
		payload, err := json.Marshal(secrets)
		if err != nil {
			return "", err
		}
		block, err := vault.EncryptPortable(string(payload), *passphrase)
		if err != nil {
			return "", err
		}
		doc.Secrets = block
	}
	out, err := json.MarshalIndent(doc, "", "  ")
	if err != nil {
		return "", err
	}
	return string(out), nil
}

// ExportCSV renders the always-redacted connection sheet.
func (e *Exporter) ExportCSV(ctx context.Context) (string, error) {
	servers, creds, err := e.load(ctx)
	if err != nil {
		return "", err
	}
	types := make(map[int64]model.CredentialType, len(creds))
	for _, c := range creds {
		types[c.ID] = c.Type
	}
	var b strings.Builder
	w := csv.NewWriter(&b)
	w.UseCRLF = false
	if err := w.Write(CSVHeader); err != nil {
		return "", err
	}
	for _, s := range servers {
		authType := ""
		if s.CredentialID != nil {
			authType = string(types[*s.CredentialID])
		}
		escapedTags := make([]string, len(s.Tags))
		for i, tag := range s.Tags {
			escapedTags[i] = escapeTag(tag)
		}
		row := []string{
			s.Name, s.Host, fmt.Sprintf("%d", s.Port), s.Username,
			authType, strings.Join(escapedTags, ","), string(s.ConnectionType),
		}
		if err := w.Write(row); err != nil {
			return "", err
		}
	}
	w.Flush()
	return b.String(), w.Error()
}

func (e *Exporter) load(ctx context.Context) ([]model.Server, []model.Credential, error) {
	servers, err := e.Store.ListServers(ctx)
	if err != nil {
		return nil, nil, err
	}
	creds, err := e.Store.ListCredentials(ctx)
	if err != nil {
		return nil, nil, err
	}
	sort.SliceStable(servers, func(i, j int) bool { return servers[i].ID < servers[j].ID })
	sort.SliceStable(creds, func(i, j int) bool { return creds[i].ID < creds[j].ID })
	return servers, creds, nil
}

func nonNilStrings(values []string) []string {
	if values == nil {
		return []string{}
	}
	return values
}

func escapeTag(tag string) string {
	tag = strings.ReplaceAll(tag, `\`, `\\`)
	return strings.ReplaceAll(tag, ",", `\,`)
}
