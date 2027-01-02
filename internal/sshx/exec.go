package sshx

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"strings"
)

// Run executes command through a fresh session on the connection and returns
// its standard output. The context cancels a command that runs too long.
func (c *Conn) Run(ctx context.Context, command string) (string, error) {
	return c.RunWithStdin(ctx, command, "")
}

// RunWithStdin executes command with stdin piped to the remote process.
func (c *Conn) RunWithStdin(ctx context.Context, command, stdin string) (string, error) {
	if c == nil || c.Client == nil {
		return "", errors.New("ssh: connection is closed")
	}
	if err := ctx.Err(); err != nil {
		return "", err
	}
	session, err := c.Client.NewSession()
	if err != nil {
		return "", fmt.Errorf("ssh: open session: %w", err)
	}
	defer session.Close()
	if stdin != "" {
		session.Stdin = strings.NewReader(stdin)
	}
	var stdout, stderr bytes.Buffer
	session.Stdout = &stdout
	session.Stderr = &stderr
	if err := session.Start(command); err != nil {
		return "", fmt.Errorf("ssh: run command: %w", err)
	}
	done := make(chan error, 1)
	go func() { done <- session.Wait() }()
	select {
	case <-ctx.Done():
		_ = session.Close()
		<-done
		return "", ctx.Err()
	case err := <-done:
		if err != nil {
			msg := strings.TrimSpace(stderr.String())
			if msg != "" {
				return "", fmt.Errorf("ssh: %w: %s", err, msg)
			}
			return "", fmt.Errorf("ssh: %w", err)
		}
	}
	return stdout.String(), nil
}

// RunInDir executes command with the shell's working directory set to dir
// (`cd dir && command`), quoting dir safely.
func RunInDir(ctx context.Context, c *Conn, dir, command string) (string, error) {
	if dir == "" {
		return c.Run(ctx, command)
	}
	quoted := "'" + strings.ReplaceAll(dir, "'", `'\''`) + "'"
	return c.Run(ctx, "cd "+quoted+" && "+command)
}
