// Package serial opens a host serial device (RS-232/USB adapter) and exposes
// it as a raw byte stream for a terminal session.
package serial

import (
	"errors"
	"fmt"
	"strings"
	"sync"
	"sync/atomic"

	"maidkit/internal/model"
)

// Port is one open serial device. Read, Write and Close are safe to call from
// different goroutines while a terminal session is live.
type Port struct {
	fd        int
	device    string
	closed    atomic.Bool
	closeOnce sync.Once
	closeErr  error
}

// Open opens the configured serial device and applies the line settings
// (baud rate, data bits, parity, stop bits and flow control).
func Open(config model.SerialConfig) (*Port, error) {
	device := strings.TrimSpace(config.Device)
	if device == "" {
		return nil, errors.New("serial: device is required")
	}
	if config.BaudRate <= 0 {
		config.BaudRate = 115200
	}
	if config.DataBits == 0 {
		config.DataBits = 8
	}
	if config.StopBits == 0 {
		config.StopBits = 1
	}
	if config.Parity == "" {
		config.Parity = model.ParityNone
	}
	if config.FlowControl == "" {
		config.FlowControl = model.FlowNone
	}
	if err := validateConfig(config); err != nil {
		return nil, err
	}
	fd, err := openDevice(device, config)
	if err != nil {
		return nil, err
	}
	return &Port{fd: fd, device: device}, nil
}

func validateConfig(c model.SerialConfig) error {
	switch c.DataBits {
	case 5, 6, 7, 8:
	default:
		return fmt.Errorf("serial: unsupported data bits %d", c.DataBits)
	}
	switch c.Parity {
	case model.ParityNone, model.ParityEven, model.ParityOdd:
	default:
		return fmt.Errorf("serial: unsupported parity %q", c.Parity)
	}
	switch c.StopBits {
	case 1, 2:
	default:
		return fmt.Errorf("serial: unsupported stop bits %d", c.StopBits)
	}
	switch c.FlowControl {
	case model.FlowNone, model.FlowHardware, model.FlowSoftware:
	default:
		return fmt.Errorf("serial: unsupported flow control %q", c.FlowControl)
	}
	if _, ok := baudConstant(c.BaudRate); !ok {
		return fmt.Errorf("serial: unsupported baud rate %d", c.BaudRate)
	}
	return nil
}

// Device returns the opened device path.
func (p *Port) Device() string {
	if p == nil {
		return ""
	}
	return p.device
}

// Resize satisfies the terminal's optional resize interface: serial ports do
// not report a grid size.
func (p *Port) Resize(cols, rows int) error { return nil }

// Close releases the device. It is idempotent.
func (p *Port) Close() error {
	if p == nil {
		return nil
	}
	p.closeOnce.Do(func() {
		p.closed.Store(true)
		p.closeErr = closeFD(p.fd)
	})
	return p.closeErr
}

var _ = sync.Once{}
