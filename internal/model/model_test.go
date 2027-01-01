package model

import (
	"encoding/json"
	"reflect"
	"testing"
)

func TestCredentialJSONMatchesDartShape(t *testing.T) {
	cred := NewPasswordCredential("hunter2")
	var got map[string]any
	if err := json.Unmarshal([]byte(cred.Encode()), &got); err != nil {
		t.Fatal(err)
	}
	want := map[string]any{
		"type":          "password",
		"password":      "hunter2",
		"privateKey":    nil,
		"keyPassphrase": nil,
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("credential JSON = %#v, want %#v", got, want)
	}
	round := DecodeCredential(cred.Encode())
	if round.Type != CredentialPassword || round.Password == nil || *round.Password != "hunter2" {
		t.Fatalf("round trip = %#v", round)
	}

	agent := AgentCredential("AAAA", "laptop")
	got = nil
	if err := json.Unmarshal([]byte(agent.Encode()), &got); err != nil {
		t.Fatal(err)
	}
	if got["type"] != "sshAgent" || got["agentPublicKey"] != "AAAA" || got["agentComment"] != "laptop" {
		t.Fatalf("agent JSON = %#v", got)
	}
	// Unknown types degrade to none rather than breaking the vault read.
	if c := DecodeCredential(`{"type":"futureFactor"}`); c.Type != CredentialNone {
		t.Fatalf("unknown credential type = %q", c.Type)
	}
	if c := DecodeCredential(`not json`); c.Type != CredentialNone {
		t.Fatalf("invalid credential JSON = %q", c.Type)
	}
}

func TestListAndEnvironmentCodecs(t *testing.T) {
	tags := EncodeStringList([]string{" prod ", "", "eu-west"})
	if tags == nil || *tags != `["prod","eu-west"]` {
		t.Fatalf("encoded tags = %v", tags)
	}
	if got := DecodeStringList(tags); !reflect.DeepEqual(got, []string{"prod", "eu-west"}) {
		t.Fatalf("decoded tags = %v", got)
	}
	if EncodeStringList(nil) != nil || DecodeStringList(nil) != nil {
		t.Fatal("empty list should encode to nil")
	}
	bad := "not json"
	if got := DecodeStringList(&bad); got != nil {
		t.Fatalf("bad JSON list = %v", got)
	}

	ids := EncodeIntList([]int64{2, 5})
	if ids == nil || *ids != `[2,5]` {
		t.Fatalf("encoded ids = %v", ids)
	}
	if got := DecodeIntList(ids); !reflect.DeepEqual(got, []int64{2, 5}) {
		t.Fatalf("decoded ids = %v", got)
	}

	env := EncodeEnvironment(map[string]string{"KUBECONFIG": "/etc/kube", "": "dropped"})
	if env == nil || *env != `{"KUBECONFIG":"/etc/kube"}` {
		t.Fatalf("encoded env = %v", env)
	}
	if got := DecodeEnvironment(env); !reflect.DeepEqual(got, map[string]string{"KUBECONFIG": "/etc/kube"}) {
		t.Fatalf("decoded env = %v", got)
	}
}

func TestSerialConfigDefaultsAndNormalization(t *testing.T) {
	raw := `{"device":"/dev/tty.usbserial","parity":"weird"}`
	c := DecodeSerialConfig(&raw)
	if c == nil || c.BaudRate != 115200 || c.DataBits != 8 || c.StopBits != 1 ||
		c.Parity != ParityNone || c.FlowControl != FlowNone {
		t.Fatalf("serial defaults = %+v", c)
	}
	if EncodeSerial(nil) != nil {
		t.Fatal("nil serial should encode to nil")
	}
}

func TestDraftNormalize(t *testing.T) {
	draft := ServerDraft{
		Name: "  prod  ", Host: " 10.0.0.1 ", Port: 0, Username: " root ",
		Credential: ptrCred(NewPasswordCredential("pw")),
		Proxy:      &ServerProxy{Type: ProxyHTTP, Host: " proxy.local ", Port: 0},
		Tags:       []string{" prod ", ""},
	}
	if err := draft.Normalize(); err != nil {
		t.Fatal(err)
	}
	if draft.Name != "prod" || draft.Host != "10.0.0.1" || draft.Port != 22 ||
		draft.Username != "root" || draft.Proxy.Port != 1080 ||
		draft.Proxy.Host != "proxy.local" || len(draft.Tags) != 1 {
		t.Fatalf("normalized draft = %+v", draft)
	}

	badPort := ServerDraft{Name: "x", Host: "h", Port: 70000, Username: "u"}
	if err := badPort.Normalize(); err == nil {
		t.Fatal("port 70000 should fail validation")
	}
	missingHost := ServerDraft{Name: "x", Username: "u"}
	if err := missingHost.Normalize(); err == nil {
		t.Fatal("missing host should fail validation")
	}
	serial := ServerDraft{Name: "router", ConnectionType: ConnectionSerial,
		Serial: &SerialConfig{Device: " /dev/tty0 "}}
	if err := serial.Normalize(); err != nil {
		t.Fatal(err)
	}
	if serial.Port != 0 {
		t.Fatalf("serial port should not default to 22, got %d", serial.Port)
	}
}

func ptrCred(c ServerCredential) *ServerCredential { return &c }
