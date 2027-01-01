package app

import (
	"errors"
	"strings"
	"sync/atomic"

	"maidkit/internal/sshx"

	"src.solsynth.dev/islandui/iuf/blueprints/iui"
	s "src.solsynth.dev/islandui/iuf/style"
	"src.solsynth.dev/islandui/iuf/ui"
)

// authChallengeState holds the live keyboard-interactive prompt shown while an
// SSH dial waits for answers on a background goroutine.
type authChallengeState struct {
	open    *ui.Signal[bool]
	current *ui.Signal[*authChallengeRequest]
	inputs  []*ui.Signal[string]
}

type authChallengeRequest struct {
	challenge sshx.AuthChallenge
	inputs    []*ui.Signal[string]
	done      chan []string
	settled   atomic.Bool
}

func newAuthChallengeState() *authChallengeState {
	return &authChallengeState{
		open:    ui.NewSignal(false),
		current: ui.NewSignal[*authChallengeRequest](nil),
	}
}

// askAuthChallenge blocks an SSH dial until the user submits or cancels the
// keyboard-interactive prompt. Safe to call from a background goroutine.
func (a *App) askAuthChallenge(challenge sshx.AuthChallenge) ([]string, error) {
	st := a.authChallenge
	if st == nil {
		return nil, errors.New("ssh: keyboard-interactive challenge requires user input")
	}
	req := &authChallengeRequest{
		challenge: challenge,
		done:      make(chan []string, 1),
	}
	for _, p := range challenge.Prompts {
		req.inputs = append(req.inputs, ui.NewSignal(p.InitialValue))
	}
	a.post(func() {
		if a.authChallenge != st {
			req.settle(nil)
			return
		}
		st.inputs = req.inputs
		st.current.Set(req)
		st.open.Set(true)
	})
	select {
	case answers := <-req.done:
		if answers == nil {
			return nil, errors.New("ssh: authentication challenge canceled")
		}
		out := make([]string, len(answers))
		for i, v := range answers {
			out[i] = strings.TrimSpace(v)
		}
		return out, nil
	case <-a.ctx.Done():
		return nil, a.ctx.Err()
	}
}

func (r *authChallengeRequest) settle(answers []string) {
	if r.settled.CompareAndSwap(false, true) {
		r.done <- answers
	}
}

func (a *App) authChallengeSubmit() {
	st := a.authChallenge
	if st == nil {
		return
	}
	req := st.current.Peek()
	if req == nil {
		return
	}
	answers := make([]string, len(st.inputs))
	for i, input := range st.inputs {
		answers[i] = input.Peek()
	}
	st.open.Set(false)
	st.current.Set(nil)
	st.inputs = nil
	req.settle(answers)
}

func (a *App) authChallengeCancel() {
	st := a.authChallenge
	if st == nil {
		return
	}
	req := st.current.Peek()
	st.open.Set(false)
	st.current.Set(nil)
	st.inputs = nil
	if req != nil {
		req.settle(nil)
	}
}

func (a *App) authChallengeDialog() {
	st := a.authChallenge
	if st == nil {
		return
	}
	iui.Dialog(st.open, iui.DialogOptions{
		Title:    "Verify your identity",
		MaxWidth: 460,
		OnClose:  a.authChallengeCancel,
	}, func() {
		ui.DynamicOn(st.current.Get, func(req *authChallengeRequest) {
			if req == nil {
				return
			}
			ch := req.challenge
			ui.Column().Style(s.Gap(12), s.Width(s.Fill)).Children(func() {
				iui.VerifiedIcon.Element(28).Style(s.TextColor(iui.Primary))
				subtitle := strings.TrimSpace(ch.ServerName)
				if name := strings.TrimSpace(ch.Name); name != "" {
					if subtitle != "" {
						subtitle += " · " + name
					} else {
						subtitle = name
					}
				}
				if subtitle != "" {
					ui.Text(subtitle).Style(s.FontSize(12), s.TextColor(iui.Faint))
				}
				message := strings.TrimSpace(ch.Instruction)
				if message == "" {
					message = "The server asks for additional verification to finish signing in."
				}
				ui.Text(message).Style(s.FontSize(iui.FontBodySize), s.TextColor(iui.Dim), s.LineHeight(1.55))
				ui.Column().Style(s.Gap(10), s.Width(s.Fill)).Children(func() {
					for i, prompt := range ch.Prompts {
						label := strings.TrimSpace(prompt.Text)
						if label == "" {
							label = "Response"
						}
						field := iui.TextField(req.inputs[i], iui.FieldOptions{
							Label: label, Password: prompt.Obscure,
						})
						field.Style(s.Width(s.Fill))
						if i == len(ch.Prompts)-1 {
							field.Input.OnSubmit(a.authChallengeSubmit)
						}
					}
				})
				ui.Row().Style(s.Gap(8), s.Justify(s.End), s.Align(s.Center), s.Width(s.Fill), s.PaddingTop(4)).Children(func() {
					iui.Button("Cancel", iui.ButtonOptions{Kind: iui.KindQuiet, OnClick: a.authChallengeCancel})
					iui.Button("Continue", iui.ButtonOptions{Kind: iui.KindPrimary, OnClick: a.authChallengeSubmit})
				})
			})
		})
	})
}

// ensure context import is used for askAuthChallenge cancellation semantics.
