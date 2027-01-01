package app

import (
	"testing"
	"time"

	"maidkit/internal/sshx"
)

func waitAuthPrompt(t *testing.T, tt interface{ Frame() }, application *App) {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		tt.Frame()
		if application.authChallenge.open.Peek() && application.authChallenge.current.Peek() != nil {
			return
		}
		time.Sleep(5 * time.Millisecond)
	}
	t.Fatal("timed out waiting for authentication challenge dialog")
}

func TestAuthChallengeAnswersAndCancel(t *testing.T) {
	application, tt := unlockedApp(t)
	challenge := sshx.AuthChallenge{
		ServerName:  "prod-bastion",
		Name:        "OTP",
		Instruction: "Enter the one-time code from your authenticator.",
		Prompts: []sshx.AuthPrompt{
			{Text: "Verification code", Obscure: false},
			{Text: "PIN", Obscure: true, InitialValue: "12"},
		},
	}
	type result struct {
		answers []string
		err     error
	}
	ch := make(chan result, 1)
	go func() {
		answers, err := application.askAuthChallenge(challenge)
		ch <- result{answers: answers, err: err}
	}()
	waitAuthPrompt(t, tt, application)
	tt.Frame()
	if !tt.HasText("Verify your identity") || !tt.HasText("prod-bastion · OTP") || !tt.HasText("Verification code") {
		t.Fatalf("dialog texts = %q", tt.Texts())
	}
	if len(application.authChallenge.inputs) != 2 {
		t.Fatalf("inputs = %d", len(application.authChallenge.inputs))
	}
	if got := application.authChallenge.inputs[1].Peek(); got != "12" {
		t.Fatalf("initial value = %q", got)
	}
	application.authChallenge.inputs[0].Set("123456")
	application.authChallenge.inputs[1].Set("9876")
	tt.Frame()
	if err := tt.Click("Continue"); err != nil {
		t.Fatal(err)
	}
	select {
	case res := <-ch:
		if res.err != nil {
			t.Fatalf("unexpected error: %v", res.err)
		}
		if len(res.answers) != 2 || res.answers[0] != "123456" || res.answers[1] != "9876" {
			t.Fatalf("answers = %v", res.answers)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("challenge did not resolve")
	}
	tt.Frame()
	if application.authChallenge.open.Peek() {
		t.Fatal("dialog should close after Continue")
	}

	// Cancelling resolves with an error and closes the dialog.
	go func() {
		answers, err := application.askAuthChallenge(sshx.AuthChallenge{
			ServerName: "srv",
			Prompts:    []sshx.AuthPrompt{{Text: "Token", Obscure: true}},
		})
		ch <- result{answers: answers, err: err}
	}()
	waitAuthPrompt(t, tt, application)
	tt.Frame()
	if err := tt.Click("Cancel"); err != nil {
		t.Fatal(err)
	}
	select {
	case res := <-ch:
		if res.err == nil || res.answers != nil {
			t.Fatalf("cancel result = %+v", res)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("cancel did not resolve")
	}
	tt.Frame()
	if application.authChallenge.open.Peek() {
		t.Fatal("dialog should close after Cancel")
	}
}
