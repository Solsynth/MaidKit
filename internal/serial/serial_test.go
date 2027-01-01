package serial

import (
	"testing"

	"maidkit/internal/model"
)

func TestSerialConfigValidation(t *testing.T) {
	base := model.DefaultSerialConfig()
	base.Device = "/dev/tty.test"
	if err := validateConfig(base); err != nil {
		t.Fatalf("default config invalid: %v", err)
	}
	cases := []struct {
		name string
		edit func(*model.SerialConfig)
	}{
		{"data bits", func(c *model.SerialConfig) { c.DataBits = 9 }},
		{"parity", func(c *model.SerialConfig) { c.Parity = "mark" }},
		{"stop bits", func(c *model.SerialConfig) { c.StopBits = 3 }},
		{"flow control", func(c *model.SerialConfig) { c.FlowControl = "xon" }},
		{"baud rate", func(c *model.SerialConfig) { c.BaudRate = 123456 }},
	}
	for _, tc := range cases {
		cfg := base
		tc.edit(&cfg)
		if err := validateConfig(cfg); err == nil {
			t.Errorf("%s: expected validation error", tc.name)
		}
	}
}

func TestOpenRejectsInvalidAndMissingDevices(t *testing.T) {
	if _, err := Open(model.SerialConfig{}); err == nil {
		t.Fatal("empty device should fail")
	}
	cfg := model.DefaultSerialConfig()
	cfg.Device = "/dev/maidkit-no-such-serial-device"
	if _, err := Open(cfg); err == nil {
		t.Fatal("missing device should fail")
	}
}

func TestBaudConstantsAndListDevices(t *testing.T) {
	for _, rate := range []int{9600, 115200, 230400} {
		if _, ok := baudConstant(rate); !ok {
			t.Errorf("baud %d missing", rate)
		}
	}
	if _, err := ListDevices(); err != nil {
		t.Fatalf("ListDevices: %v", err)
	}
}
