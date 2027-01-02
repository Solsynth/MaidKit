package app

import (
	"errors"
	"fmt"
	"sort"
	"strconv"
	"strings"

	"maidkit/internal/model"
	"maidkit/internal/sshx"
	"maidkit/internal/store"
	"maidkit/internal/tailscale"

	"src.solsynth.dev/islandui/iuf/blueprints/iui"
	"src.solsynth.dev/islandui/iuf/ui"
)

// serverForm holds the editable fields of the server dialog.
type serverForm struct {
	id int64

	connectionType   *ui.Signal[string]
	name             *ui.Signal[string]
	host             *ui.Signal[string]
	port             *ui.Signal[string]
	username         *ui.Signal[string]
	credentialChoice *ui.Signal[string] // none | new | id:<credential id>
	credentialTypes  map[int64]string
	jumpHost         *ui.Signal[string] // none | <server id>
	snippetToggles   map[int64]*ui.Signal[bool]

	authType       *ui.Signal[string]
	password       *ui.Signal[string]
	privateKey     *ui.Signal[string]
	passphrase     *ui.Signal[string]
	agentPublicKey *ui.Signal[string]
	agentComment   *ui.Signal[string]
	agentKeysOpen  *ui.Signal[bool]
	agentKeyList   *ui.Signal[[]sshx.AgentKey]
	agentKeyError  *ui.Signal[string]
	agentKeyBusy   *ui.Signal[bool]
	agentKeyLoaded *ui.Signal[bool]

	proxyType     *ui.Signal[string]
	proxyHost     *ui.Signal[string]
	proxyPort     *ui.Signal[string]
	proxyUsername *ui.Signal[string]
	proxyPassword *ui.Signal[string]

	tags          *ui.Signal[string]
	environment   *ui.Signal[string]
	initialPath   *ui.Signal[string]
	favorites     *ui.Signal[string]
	collectStats  *ui.Signal[bool]
	collectSystem *ui.Signal[bool]

	serialDevice    *ui.Signal[string]
	serialBaud      *ui.Signal[string]
	serialParity    *ui.Signal[string]
	serialBits      *ui.Signal[string]
	serialStop      *ui.Signal[string]
	serialFlow      *ui.Signal[string]
	serialDevices   *ui.Signal[[]string]
	serialScanBusy  *ui.Signal[bool]
	serialScanError *ui.Signal[string]

	maidCafeURL      *ui.Signal[string]
	maidCafeSecret   *ui.Signal[string]
	maidCafeDaemonID *ui.Signal[string]
	maidCafeUser     *ui.Signal[string]
	maidCafeViaCloud *ui.Signal[bool]

	tailscalePickerOpen  *ui.Signal[bool]
	tailscalePickerBusy  *ui.Signal[bool]
	tailscalePickerError *ui.Signal[string]
	tailscalePickerNodes *ui.Signal[[]tailscale.Node]

	formError *ui.Signal[string]
}

func newServerForm(server *model.Server) *serverForm {
	f := &serverForm{
		connectionType:   ui.NewSignal("ssh"),
		name:             ui.NewSignal(""),
		host:             ui.NewSignal(""),
		port:             ui.NewSignal("22"),
		username:         ui.NewSignal(""),
		credentialChoice: ui.NewSignal("new"),
		credentialTypes:  map[int64]string{},
		jumpHost:         ui.NewSignal("none"),
		snippetToggles:   map[int64]*ui.Signal[bool]{},
		authType:         ui.NewSignal("password"),
		password:         ui.NewSignal(""),
		privateKey:       ui.NewSignal(""),
		passphrase:       ui.NewSignal(""),
		agentPublicKey:   ui.NewSignal(""),
		agentComment:     ui.NewSignal(""),
		agentKeysOpen:    ui.NewSignal(false),
		agentKeyList:     ui.NewSignalFunc[[]sshx.AgentKey](nil, nil),
		agentKeyError:    ui.NewSignal(""),
		agentKeyBusy:     ui.NewSignal(false),
		agentKeyLoaded:   ui.NewSignal(false),
		proxyType:        ui.NewSignal("none"),
		proxyHost:        ui.NewSignal(""),
		proxyPort:        ui.NewSignal("1080"),
		proxyUsername:    ui.NewSignal(""),
		proxyPassword:    ui.NewSignal(""),
		tags:             ui.NewSignal(""),
		environment:      ui.NewSignal(""),
		initialPath:      ui.NewSignal(""),
		favorites:        ui.NewSignal(""),
		collectStats:     ui.NewSignal(true),
		collectSystem:    ui.NewSignal(true),
		serialDevice:     ui.NewSignal(""),
		serialBaud:       ui.NewSignal("115200"),
		serialParity:     ui.NewSignal("none"),
		serialBits:       ui.NewSignal("8"),
		serialStop:       ui.NewSignal("1"),
		serialFlow:       ui.NewSignal("none"),
		serialDevices:    ui.NewSignalFunc[[]string](nil, nil),
		serialScanBusy:   ui.NewSignal(false),
		serialScanError:  ui.NewSignal(""),
		maidCafeURL:      ui.NewSignal(""),
		maidCafeSecret:   ui.NewSignal(""),
		maidCafeDaemonID: ui.NewSignal(""),
		maidCafeUser:     ui.NewSignal(""),
		maidCafeViaCloud: ui.NewSignal(false),

		tailscalePickerOpen:  ui.NewSignal(false),
		tailscalePickerBusy:  ui.NewSignal(false),
		tailscalePickerError: ui.NewSignal(""),
		tailscalePickerNodes: ui.NewSignalFunc[[]tailscale.Node](nil, nil),

		formError: ui.NewSignal(""),
	}
	if server != nil {
		f.id = server.ID
		if server.CredentialID != nil {
			f.credentialChoice.Set("id:" + strconv.FormatInt(*server.CredentialID, 10))
		} else {
			f.credentialChoice.Set("none")
		}
		if server.JumpHostServerID != nil {
			f.jumpHost.Set(strconv.FormatInt(*server.JumpHostServerID, 10))
		}
		f.connectionType.Set(string(server.ConnectionType))
		f.name.Set(server.Name)
		f.host.Set(server.Host)
		f.port.Set(strconv.Itoa(server.Port))
		f.username.Set(server.Username)
		f.tags.Set(strings.Join(server.Tags, ", "))
		f.environment.Set(encodeEnvLines(server.Environment))
		if server.FileManagementInitialPath != nil {
			f.initialPath.Set(*server.FileManagementInitialPath)
		}
		f.favorites.Set(strings.Join(server.FileManagementFavorites, ", "))
		f.collectStats.Set(server.CollectStats)
		f.collectSystem.Set(server.CollectSystemInfo)
		if server.Proxy != nil {
			f.proxyType.Set(string(server.Proxy.Type))
			f.proxyHost.Set(server.Proxy.Host)
			f.proxyPort.Set(strconv.Itoa(server.Proxy.Port))
			if server.Proxy.Username != nil {
				f.proxyUsername.Set(*server.Proxy.Username)
			}
		}
		if server.Serial != nil {
			f.serialDevice.Set(server.Serial.Device)
			f.serialBaud.Set(strconv.Itoa(server.Serial.BaudRate))
			f.serialParity.Set(string(server.Serial.Parity))
			f.serialBits.Set(strconv.Itoa(server.Serial.DataBits))
			f.serialStop.Set(strconv.Itoa(server.Serial.StopBits))
			f.serialFlow.Set(string(server.Serial.FlowControl))
		}
		if server.MaidCafeTerminalURL != nil {
			f.maidCafeURL.Set(*server.MaidCafeTerminalURL)
		}
		if server.MaidCafeDaemonID != nil {
			f.maidCafeDaemonID.Set(*server.MaidCafeDaemonID)
		}
		if server.MaidCafeTerminalUser != nil {
			f.maidCafeUser.Set(*server.MaidCafeTerminalUser)
		}
		f.maidCafeViaCloud.Set(server.MaidCafeTerminalViaCloud)
	}
	return f
}

func encodeEnvLines(env map[string]string) string {
	if len(env) == 0 {
		return ""
	}
	keys := make([]string, 0, len(env))
	for k := range env {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	lines := make([]string, 0, len(keys))
	for _, k := range keys {
		lines = append(lines, k+"="+env[k])
	}
	return strings.Join(lines, "\n")
}

func decodeEnvLines(text string) map[string]string {
	out := map[string]string{}
	for _, line := range strings.Split(text, "\n") {
		line = strings.TrimSpace(line)
		if line == "" {
			continue
		}
		k, v, ok := strings.Cut(line, "=")
		k = strings.TrimSpace(k)
		if !ok || k == "" {
			continue
		}
		out[k] = strings.TrimSpace(v)
	}
	if len(out) == 0 {
		return nil
	}
	return out
}

func splitCommaList(text string) []string {
	var out []string
	for _, part := range strings.Split(text, ",") {
		if p := strings.TrimSpace(part); p != "" {
			out = append(out, p)
		}
	}
	return out
}

// openServerEditor opens the editor for server, or a blank form when nil.
func (a *App) openServerEditor(server *model.Server) {
	form := newServerForm(server)
	for _, cred := range a.credentials.Peek() {
		form.credentialTypes[cred.ID] = string(cred.Type)
	}
	if server != nil && server.CredentialID != nil {
		if cred, err := a.store.CredentialByID(a.ctx, *server.CredentialID); err == nil {
			form.authType.Set(string(cred.Type))
			form.credentialTypes[cred.ID] = string(cred.Type)
		} else {
			form.credentialChoice.Set("none")
		}
	}
	selected := map[int64]bool{}
	if server != nil {
		for _, id := range server.InitialSnippets {
			selected[id] = true
		}
	}
	for id := range selected {
		form.snippetToggles[id] = ui.NewSignal(true)
	}
	for _, snippet := range a.snippets.Peek() {
		if _, ok := form.snippetToggles[snippet.ID]; !ok {
			form.snippetToggles[snippet.ID] = ui.NewSignal(false)
		}
	}
	a.serverForm.Set(form)
	a.serverFormOpen.Set(true)
	if form.connectionType.Peek() == string(model.ConnectionSerial) {
		a.scanSerialDevices(form)
	}
}

// saveServerForm validates the form and creates or updates the server.
func (a *App) saveServerForm() {
	form := a.serverForm.Peek()
	if form == nil || a.store == nil {
		return
	}
	connType := model.ConnectionType(form.connectionType.Peek())
	name := strings.TrimSpace(form.name.Peek())
	host := strings.TrimSpace(form.host.Peek())
	username := strings.TrimSpace(form.username.Peek())
	port, err := strconv.Atoi(strings.TrimSpace(form.port.Peek()))
	if err != nil && connType != model.ConnectionSerial {
		form.formError.Set("Port must be a number.")
		return
	}
	if err != nil {
		port = 22
	}
	draft := model.ServerDraft{
		Name:           name,
		Host:           host,
		Port:           port,
		Username:       username,
		ConnectionType: connType,
		Tags:           splitCommaList(form.tags.Peek()),
		Environment:    decodeEnvLines(form.environment.Peek()),
		CollectStats:   form.collectStats.Peek(),
		CollectSystem:  form.collectSystem.Peek(),
	}
	if connType == model.ConnectionMaidCafe {
		draft.MaidCafeTerminalURL = strings.TrimSpace(form.maidCafeURL.Peek())
		draft.MaidCafeTerminalSecret = form.maidCafeSecret.Peek()
		draft.MaidCafeDaemonID = strings.TrimSpace(form.maidCafeDaemonID.Peek())
		draft.MaidCafeTerminalUser = strings.TrimSpace(form.maidCafeUser.Peek())
		draft.MaidCafeTerminalViaCloud = form.maidCafeViaCloud.Peek()
	}
	if p := strings.TrimSpace(form.initialPath.Peek()); p != "" {
		draft.FileManagementInitialPath = &p
	}
	draft.FileManagementFavorites = splitCommaList(form.favorites.Peek())
	// Proxy.
	proxyType := model.ProxyType(form.proxyType.Peek())
	if proxyType != "" && proxyType != model.ProxyNone {
		proxyPort, err := strconv.Atoi(strings.TrimSpace(form.proxyPort.Peek()))
		if err != nil || proxyPort < 1 || proxyPort > 65535 {
			form.formError.Set("Proxy port must be between 1 and 65535.")
			return
		}
		proxy := &model.ServerProxy{
			Type: proxyType,
			Host: strings.TrimSpace(form.proxyHost.Peek()),
			Port: proxyPort,
		}
		if u := strings.TrimSpace(form.proxyUsername.Peek()); u != "" {
			proxy.Username = &u
		}
		if pw := form.proxyPassword.Peek(); pw != "" {
			proxy.Password = &pw
		}
		draft.Proxy = proxy
	}
	if connType == model.ConnectionSerial {
		serial := model.DefaultSerialConfig()
		serial.Device = strings.TrimSpace(form.serialDevice.Peek())
		if n, err := strconv.Atoi(strings.TrimSpace(form.serialBaud.Peek())); err == nil {
			serial.BaudRate = n
		}
		if n, err := strconv.Atoi(strings.TrimSpace(form.serialBits.Peek())); err == nil {
			serial.DataBits = n
		}
		if n, err := strconv.Atoi(strings.TrimSpace(form.serialStop.Peek())); err == nil {
			serial.StopBits = n
		}
		serial.Parity = model.SerialParity(form.serialParity.Peek())
		serial.FlowControl = model.SerialFlowControl(form.serialFlow.Peek())
		draft.Serial = &serial
	}

	// Initial snippets.
	draft.InitialSnippets = form.selectedSnippetIDs()
	// Jump host (SSH only; Normalize drops it for other transports).
	if connType == model.ConnectionSSH {
		if raw := strings.TrimSpace(form.jumpHost.Peek()); raw != "" && raw != "none" {
			jumpID, err := strconv.ParseInt(raw, 10, 64)
			if err != nil {
				form.formError.Set("Choose a valid jump host.")
				return
			}
			if err := a.validateJumpHost(form.id, jumpID); err != nil {
				form.formError.Set(err.Error())
				return
			}
			draft.JumpHostID = &jumpID
		}
	}

	// Credential resolution: share an existing saved credential, create a new
	// one, or clear it. Serial and MaidCafe transports do not use SSH
	// credentials.
	if connType == model.ConnectionSSH {
		choice := form.credentialChoice.Peek()
		if choice == "" {
			choice = "new"
		}
		switch {
		case choice == "none":
			if form.id != 0 {
				draft.ClearCredential = true
			}
			draft.CredentialID = nil
		case strings.HasPrefix(choice, "id:"):
			credID, err := strconv.ParseInt(strings.TrimPrefix(choice, "id:"), 10, 64)
			_, ok := form.credentialTypes[credID]
			if err != nil || !ok {
				form.formError.Set("Choose a saved credential or create a new one.")
				return
			}
			draft.CredentialID = &credID
			draft.ClearCredential = false
		case choice == "new":
			form.formError.Set("")
			authType := model.CredentialType(form.authType.Peek())
			credName := name
			switch authType {
			case model.CredentialNone, "":
				if form.id != 0 {
					draft.ClearCredential = true
					draft.CredentialID = nil
				}
			case model.CredentialPassword:
				pw := form.password.Peek()
				if pw == "" {
					form.formError.Set("Enter a password or choose another authentication type.")
					return
				}
				cred := model.NewPasswordCredential(pw)
				if !a.resolveFormCredential(&draft, form, credName, cred) {
					return
				}
			case model.CredentialPrivateKey:
				key := form.privateKey.Peek()
				if strings.TrimSpace(key) == "" {
					form.formError.Set("Paste a private key or choose another authentication type.")
					return
				}
				cred := model.NewKeyCredential(key, form.passphrase.Peek())
				if !a.resolveFormCredential(&draft, form, credName, cred) {
					return
				}
			case model.CredentialAgent:
				public := strings.TrimSpace(form.agentPublicKey.Peek())
				if public == "" {
					form.formError.Set("Enter the SSH-agent public key (base64).")
					return
				}
				cred := model.AgentCredential(public, strings.TrimSpace(form.agentComment.Peek()))
				if !a.resolveFormCredential(&draft, form, credName, cred) {
					return
				}
			default:
				form.formError.Set("Unsupported authentication type.")
				return
			}
		default:
			form.formError.Set("Choose a saved credential or create a new one.")
			return
		}
	}

	if err := draft.Normalize(); err != nil {
		form.formError.Set(capitalize(err.Error()))
		return
	}
	if form.id == 0 {
		created, err := a.store.CreateServer(a.ctx, draft)
		if err != nil {
			form.formError.Set(friendlyError(err))
			return
		}
		_, _ = a.store.AddHistory(a.ctx, model.HistoryEntry{
			Kind: model.HistoryServer, ServerID: &created.ID, ServerName: created.Name,
			Title: "Created server", Detail: created.AddressLabel(false), Success: true,
		})
		a.notify(iui.ToneSuccess, "Server \""+draft.Name+"\" saved")
	} else {
		updated, err := a.store.UpdateServer(a.ctx, form.id, draft)
		if err != nil {
			form.formError.Set(friendlyError(err))
			return
		}
		_, _ = a.store.AddHistory(a.ctx, model.HistoryEntry{
			Kind: model.HistoryServer, ServerID: &updated.ID, ServerName: updated.Name,
			Title: "Updated server", Detail: updated.AddressLabel(false), Success: true,
		})
		a.notify(iui.ToneSuccess, "Server \""+draft.Name+"\" updated")
	}
	a.serverFormOpen.Set(false)
	a.serverForm.Set(nil)
	a.refreshData()
}

// resolveFormCredential creates the new credential for the form draft.
func (a *App) resolveFormCredential(draft *model.ServerDraft, form *serverForm, name string, cred model.ServerCredential) bool {
	if err := cred.Validate(); err != nil {
		form.formError.Set(friendlyError(err))
		return false
	}
	row, err := a.store.CreateCredential(a.ctx, name, cred)
	if err != nil {
		form.formError.Set(friendlyError(err))
		return false
	}
	draft.CredentialID = &row.ID
	draft.ClearCredential = false
	return true
}

// selectedSnippetIDs returns the checked initial snippets in a stable order.
func (f *serverForm) selectedSnippetIDs() []int64 {
	var ids []int64
	for id, toggle := range f.snippetToggles {
		if toggle.Peek() {
			ids = append(ids, id)
		}
	}
	sort.Slice(ids, func(i, j int) bool { return ids[i] < ids[j] })
	return ids
}

// validateJumpHost rejects a jump host that points at the edited server or
// closes a loop through the saved jump-host chain.
func (a *App) validateJumpHost(editedID, targetID int64) error {
	if targetID == 0 {
		return nil
	}
	if editedID != 0 && targetID == editedID {
		return errors.New("a server cannot use itself as a jump host")
	}
	byID := map[int64]model.Server{}
	for _, srv := range a.servers.Peek() {
		byID[srv.ID] = srv
	}
	visited := map[int64]bool{}
	current := targetID
	for current != 0 {
		if editedID != 0 && current == editedID {
			return errors.New("jump host chain would form a loop")
		}
		if visited[current] {
			return errors.New("jump host chain would form a loop")
		}
		visited[current] = true
		next, ok := byID[current]
		if !ok || next.JumpHostServerID == nil {
			break
		}
		current = *next.JumpHostServerID
	}
	return nil
}

func capitalize(s string) string {
	if s == "" {
		return s
	}
	return strings.ToUpper(s[:1]) + s[1:]
}

func friendlyError(err error) string {
	if err == nil {
		return ""
	}
	switch {
	case errors.Is(err, store.ErrNotFound):
		return "That item was not found."
	default:
		return capitalize(err.Error())
	}
}

// deleteServer soft-deletes a server after confirmation.
func (a *App) deleteServer(server model.Server) {
	srv := server
	a.confirmOpen.Set(true)
	a.confirmTitle.Set("Delete server?")
	a.confirmBody.Set(fmt.Sprintf("\"%s\" (%s) will be removed from this vault. Its saved credential stays in the credential list.", srv.Name, srv.AddressLabel(false)))
	a.confirmLabel.Set("Delete server")
	a.confirmTone.Set(iui.ToneDanger)
	a.confirmAction.Set(func() {
		if err := a.store.DeleteServer(a.ctx, srv.ID); err != nil {
			a.notify(iui.ToneDanger, friendlyError(err))
			return
		}
		a.disconnectMetrics(srv.ID)
		a.closeDetailTab(srv.ID)
		_, _ = a.store.AddHistory(a.ctx, model.HistoryEntry{
			Kind: model.HistoryServer, ServerID: &srv.ID, ServerName: srv.Name,
			Title: "Deleted server", Detail: srv.AddressLabel(false), Success: true,
		})
		a.confirmOpen.Set(false)
		a.refreshData()
		a.notify(iui.ToneSuccess, "Server \""+srv.Name+"\" deleted")
	})
}

// openConfirm shows the shared confirm dialog.
func (a *App) openConfirm(title, body, label string, tone iui.Tone, action func()) {
	a.confirmTitle.Set(title)
	a.confirmBody.Set(body)
	a.confirmLabel.Set(label)
	a.confirmTone.Set(tone)
	a.confirmAction.Set(action)
	a.confirmOpen.Set(true)
}

// credentialsById maps credential ids to types.
func (a *App) credentialTypeByID() map[int64]model.CredentialType {
	out := map[int64]model.CredentialType{}
	for _, c := range a.credentials.Peek() {
		out[c.ID] = c.Type
	}
	return out
}
