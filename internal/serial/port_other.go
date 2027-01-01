//go:build !darwin && !linux

package serial

import (
	"errors"
	"io"

	"maidkit/internal/model"
)

var errUnsupported = errors.New("serial: serial devices are not supported on this platform")

func closeFD(fd int) error { return nil }

func (p *Port) Read(b []byte) (int, error)  { return 0, io.EOF }
func (p *Port) Write(b []byte) (int, error) { return 0, errUnsupported }

func openDevice(device string, config model.SerialConfig) (int, error) {
	return -1, errUnsupported
}

// ListDevices returns no devices on unsupported platforms.
func ListDevices() ([]string, error) { return nil, nil }

func baudConstant(rate int) (uint64, bool) { return 0, true }
