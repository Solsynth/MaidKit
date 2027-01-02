package app

import (
	"context"
	"fmt"
	"strings"
	"time"

	"maidkit/internal/cloud"
	"maidkit/internal/maidcafe"
	"maidkit/internal/model"

	"src.solsynth.dev/islandui/iuf/plugins/terminal"
)

const (
	maidcafeTerminalInitialColumns = 120
	maidcafeTerminalInitialRows    = 36
)

// maidcafeTargetFor builds the direct or cloud-relayed terminal target for a
// MaidCafe row.
func (a *App) maidcafeTargetFor(server model.Server) (maidcafe.TerminalTarget, string, error) {
	return a.maidcafeTargetForTmux(server, "")
}

// maidcafeTargetForTmux builds a terminal target that asks a MaidCafe daemon
// to run tmux control mode for sessionName. A cloud relay carries the tmux
// name in the ticket request; a direct daemon receives it as ?tmux=.
func (a *App) maidcafeTargetForTmux(server model.Server, tmuxName string) (maidcafe.TerminalTarget, string, error) {
	if server.MaidCafeTerminalViaCloud {
		daemonID := ""
		if server.MaidCafeDaemonID != nil {
			daemonID = strings.TrimSpace(*server.MaidCafeDaemonID)
		}
		if daemonID == "" {
			return maidcafe.TerminalTarget{}, "", fmt.Errorf("cloud-relayed terminals need a MaidCafe daemon ID for this server")
		}
		if a.cloud == nil || !a.cloud.auth.SignedIn() {
			return maidcafe.TerminalTarget{}, "", fmt.Errorf("cloud-relayed terminals need a Solarpass sign-in; sign in from the MaidCafe Cloud page or configure a direct daemon endpoint")
		}
		ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
		defer cancel()
		client, err := a.cloudClient(ctx)
		if err != nil {
			return maidcafe.TerminalTarget{}, "", fmt.Errorf("cloud-relayed terminal: %w", err)
		}
		user := ""
		if server.MaidCafeTerminalUser != nil {
			user = strings.TrimSpace(*server.MaidCafeTerminalUser)
		}
		ticket, err := client.CreateTerminalTicket(ctx, daemonID, cloud.TerminalTicketRequest{
			User: user, Tmux: tmuxName, Cols: maidcafeTerminalInitialColumns, Rows: maidcafeTerminalInitialRows,
		})
		if err != nil {
			return maidcafe.TerminalTarget{}, "", fmt.Errorf("cloud-relayed terminal ticket: %w", err)
		}
		if strings.TrimSpace(ticket.SessionID) == "" || strings.TrimSpace(ticket.Ticket) == "" {
			return maidcafe.TerminalTarget{}, "", fmt.Errorf("cloud returned an incomplete terminal ticket for this daemon")
		}
		return maidcafe.TerminalTarget{
			BaseURL: client.BaseURL, DaemonID: daemonID,
			SessionID: ticket.SessionID, Ticket: ticket.Ticket, User: user, Tmux: tmuxName,
		}, "", nil
	}
	user := ""
	if server.MaidCafeTerminalUser != nil {
		user = strings.TrimSpace(*server.MaidCafeTerminalUser)
	}
	endpoint := server.MaidCafeDirectEndpoint()
	if endpoint == "" {
		// No direct endpoint override: auto-forward the daemon port over the
		// server's SSH connection (matching Dart's MaidCafeStreamSession.open).
		ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
		defer cancel()
		if mc := a.ensureMaidCafeDaemon(ctx, server, a.metricFor(server.ID)); mc != nil {
			sec := strings.TrimSpace(mc.TerminalSecret)
			if sec == "" {
				sec = strings.TrimSpace(mc.Secret)
			}
			if sec != "" {
				return maidcafe.TerminalTarget{BaseURL: mc.BaseURL, Secret: sec, User: user, Tmux: tmuxName}, sec, nil
			}
		}
		return maidcafe.TerminalTarget{}, "", fmt.Errorf("no MaidCafe daemon endpoint is configured and no SSH forward is available for this server")
	}
	secret, _ := a.store.MaidCafeSecretFor(a.ctx, server)
	if strings.TrimSpace(secret) == "" {
		return maidcafe.TerminalTarget{}, "", fmt.Errorf("no MaidCafe terminal or metrics secret is stored for this server")
	}
	return maidcafe.TerminalTarget{BaseURL: endpoint, Secret: secret, User: user, Tmux: tmuxName}, secret, nil
}

// connectMaidCafeTerminal opens a WebSocket PTY terminal on a MaidCafe daemon.
func (a *App) connectMaidCafeTerminal(server model.Server) {
	sess := newSession(a.newSessionID(), server.Name)
	id := server.ID
	sess.ServerID = &id
	sess.ServerName = server.Name
	a.addSession(sess)
	go func() {
		target, secret, err := a.maidcafeTargetFor(server)
		if err != nil {
			a.post(func() { a.failSession(sess, err) })
			return
		}
		ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
		defer cancel()
		conn, err := maidcafe.DialTerminal(ctx, target, maidcafeTerminalInitialColumns, maidcafeTerminalInitialRows, secret)
		if err != nil {
			a.post(func() { a.failSession(sess, err) })
			return
		}
		a.post(func() {
			if a.sessionByID(sess.ID) == nil {
				_ = conn.Close()
				return
			}
			sess.daemonConn = conn
			opts := a.terminalOptions(sess, conn)
			term, err := terminal.New(opts)
			if err != nil {
				_ = conn.Close()
				a.failSession(sess, err)
				return
			}
			a.finishSessionSetup(sess, term, nil, nil)
			go func() {
				_ = a.store.MarkConnected(a.ctx, server.ID)
				_, _ = a.store.AddHistory(a.ctx, model.HistoryEntry{
					Kind: model.HistoryConnection, ServerID: &server.ID,
					ServerName: server.Name, Title: "Connected",
					Detail: target.BaseURL, Success: true,
				})
				a.post(func() { a.refreshHistory() })
			}()
		})
	}()
}
