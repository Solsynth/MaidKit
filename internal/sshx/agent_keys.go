package sshx

import (
	"encoding/base64"
	"fmt"
	"net"
	"strings"
	"time"

	"golang.org/x/crypto/ssh/agent"
)

// AgentKey is one identity offered by the running SSH agent.
type AgentKey struct {
	Type    string
	Blob    []byte
	Comment string
}

// PublicKey returns the base64 wire blob stored in ServerCredential.AgentPublicKey.
func (k AgentKey) PublicKey() string {
	return base64.StdEncoding.EncodeToString(k.Blob)
}

// Display returns a compact one-line identity label.
func (k AgentKey) Display() string {
	comment := strings.TrimSpace(k.Comment)
	if comment != "" {
		return k.Type + " " + comment
	}
	pub := k.PublicKey()
	if len(pub) > 16 {
		pub = pub[:16] + "…"
	}
	return k.Type + " " + pub
}

// ListAgentKeys lists identities from the SSH agent resolved through
// SSH_AUTH_SOCK (or the macOS launchd agent socket).
func ListAgentKeys() ([]AgentKey, error) {
	sock := sshAuthSock()
	if sock == "" {
		return nil, fmt.Errorf("no SSH agent socket (SSH_AUTH_SOCK)")
	}
	conn, err := net.DialTimeout("unix", sock, 5*time.Second)
	if err != nil {
		return nil, fmt.Errorf("connect to SSH agent: %w", err)
	}
	defer conn.Close()
	keys, err := agent.NewClient(conn).List()
	if err != nil {
		return nil, fmt.Errorf("list agent identities: %w", err)
	}
	out := make([]AgentKey, 0, len(keys))
	for _, k := range keys {
		if k == nil {
			continue
		}
		out = append(out, AgentKey{Type: k.Format, Blob: append([]byte(nil), k.Blob...), Comment: k.Comment})
	}
	return out, nil
}
