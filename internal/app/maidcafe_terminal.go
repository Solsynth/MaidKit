package app

import (
	"context"
	"fmt"
	"strings"
	"time"

	"maidkit/internal/maidcafe"
	"maidkit/internal/model"

	"src.solsynth.dev/islandui/iuf/plugins/terminal"
)

const (
	maidcafeTerminalInitialColumns = 120
	maidcafeTerminalInitialRows    = 36
)

// maidcafeTargetFor builds the direct terminal target for a MaidCafe row.
func (a *App) maidcafeTargetFor(server model.Server) (maidcafe.TerminalTarget, string, error) {
	endpoint := server.MaidCafeDirectEndpoint()
	if endpoint == "" {
		return maidcafe.TerminalTarget{}, "", fmt.Errorf("no MaidCafe daemon endpoint is configured for this server")
	}
	if server.MaidCafeTerminalViaCloud && server.MaidCafeDaemonID != nil && strings.TrimSpace(*server.MaidCafeDaemonID) != "" {
		return maidcafe.TerminalTarget{}, "", fmt.Errorf("cloud-relayed terminals need a Solarpass sign-in; configure a direct daemon endpoint or sign in from the MaidCafe cloud page")
	}
	secret, _ := a.store.MaidCafeSecretFor(a.ctx, server)
	if strings.TrimSpace(secret) == "" {
		return maidcafe.TerminalTarget{}, "", fmt.Errorf("no MaidCafe terminal or metrics secret is stored for this server")
	}
	user := ""
	if server.MaidCafeTerminalUser != nil {
		user = strings.TrimSpace(*server.MaidCafeTerminalUser)
	}
	return maidcafe.TerminalTarget{BaseURL: endpoint, Secret: secret, User: user}, secret, nil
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
			_ = a.store.MarkConnected(a.ctx, server.ID)
			_, _ = a.store.AddHistory(a.ctx, model.HistoryEntry{
				Kind: model.HistoryConnection, ServerID: &server.ID,
				ServerName: server.Name, Title: "Connected",
				Detail: target.BaseURL, Success: true,
			})
			a.post(func() { a.refreshHistory() })
		})
	}()
}
