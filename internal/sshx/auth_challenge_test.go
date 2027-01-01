package sshx

import (
	"errors"
	"testing"

	"maidkit/internal/model"
)

func TestAnswerKeyboardChallenge(t *testing.T) {
	pw := model.NewPasswordCredential("hunter2")
	// Password prompts are answered silently without a UI challenge.
	answers, err := answerKeyboardChallenge(pw, "prod", nil, "", "", []string{"Password:"}, []bool{false})
	if err != nil || len(answers) != 1 || answers[0] != "hunter2" {
		t.Fatalf("password prompt = %v err=%v", answers, err)
	}
	// Second-factor prompts go to the challenge callback.
	called := 0
	challenge := func(c AuthChallenge) ([]string, error) {
		called++
		if c.ServerName != "prod" || len(c.Prompts) != 2 || c.Prompts[0].InitialValue != "hunter2" || c.Prompts[1].Obscure != true {
			t.Fatalf("challenge = %+v", c)
		}
		return []string{"hunter2", " 123456 "}, nil
	}
	answers, err = answerKeyboardChallenge(pw, "prod", challenge, "auth", "2FA", []string{"Password:", "Verification code:"}, []bool{false, false})
	if err != nil || called != 1 || answers[0] != "hunter2" || answers[1] != "123456" {
		t.Fatalf("challenge answers = %v err=%v", answers, err)
	}
	// Without an approver, password connections fall back to the stored password.
	answers, err = answerKeyboardChallenge(pw, "prod", nil, "", "", []string{"Verification code:"}, []bool{false})
	if err != nil || len(answers) != 1 || answers[0] != "hunter2" {
		t.Fatalf("fallback = %v err=%v", answers, err)
	}
	// Key connections without an approver cannot answer interactive prompts.
	keyCred := model.NewKeyCredential("dummy", "")
	if _, err := answerKeyboardChallenge(keyCred, "prod", nil, "", "", []string{"Verification code:"}, []bool{false}); err == nil {
		t.Fatal("expected error without approver for key auth")
	}
	if _, err := answerKeyboardChallenge(keyCred, "prod", func(AuthChallenge) ([]string, error) {
		return nil, errors.New("user canceled")
	}, "", "", []string{"Code:"}, []bool{false}); err == nil {
		t.Fatal("expected cancel error")
	}
}
