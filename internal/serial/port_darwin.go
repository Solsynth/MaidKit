//go:build darwin

package serial

import (
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"syscall"

	"golang.org/x/sys/unix"

	"maidkit/internal/model"
)

func closeFD(fd int) error { return unix.Close(fd) }

func (p *Port) Read(b []byte) (int, error) {
	if len(b) == 0 {
		return 0, nil
	}
	for {
		if p.closed.Load() {
			return 0, io.EOF
		}
		fds := []unix.PollFd{{Fd: int32(p.fd), Events: unix.POLLIN}}
		n, err := unix.Poll(fds, 200)
		if err != nil {
			if errors.Is(err, unix.EINTR) {
				continue
			}
			return 0, err
		}
		if p.closed.Load() {
			return 0, io.EOF
		}
		if n == 0 {
			continue
		}
		if fds[0].Revents&(unix.POLLHUP|unix.POLLERR|unix.POLLNVAL) != 0 && fds[0].Revents&unix.POLLIN == 0 {
			return 0, io.EOF
		}
		got, err := unix.Read(p.fd, b)
		if err != nil {
			if errors.Is(err, unix.EINTR) || errors.Is(err, unix.EAGAIN) || errors.Is(err, unix.EWOULDBLOCK) {
				continue
			}
			return 0, err
		}
		if got == 0 {
			return 0, io.EOF
		}
		return got, nil
	}
}

func (p *Port) Write(b []byte) (int, error) {
	if p.closed.Load() {
		return 0, io.ErrClosedPipe
	}
	written := 0
	for written < len(b) {
		n, err := unix.Write(p.fd, b[written:])
		if err != nil {
			if errors.Is(err, unix.EINTR) {
				continue
			}
			if errors.Is(err, unix.EAGAIN) || errors.Is(err, unix.EWOULDBLOCK) {
				fds := []unix.PollFd{{Fd: int32(p.fd), Events: unix.POLLOUT}}
				_, perr := unix.Poll(fds, 200)
				if perr != nil && !errors.Is(perr, unix.EINTR) {
					return written, perr
				}
				continue
			}
			return written, err
		}
		written += n
	}
	return written, nil
}

func openDevice(device string, config model.SerialConfig) (int, error) {
	fd, err := unix.Open(device, unix.O_RDWR|unix.O_NOCTTY|unix.O_NONBLOCK, 0)
	if err != nil {
		return -1, fmt.Errorf("serial: open %s: %w", device, err)
	}
	if err := configure(fd, config); err != nil {
		_ = unix.Close(fd)
		return -1, err
	}
	return fd, nil
}

// ListDevices returns candidate serial devices in a stable order.
func ListDevices() ([]string, error) {
	matches, _ := filepath.Glob("/dev/cu.*")
	matches = append(matches, cuUSBDevices()...)
	seen := map[string]bool{}
	out := make([]string, 0, len(matches))
	for _, m := range matches {
		if m == "" || seen[m] || strings.Contains(m, "Bluetooth") {
			continue
		}
		seen[m] = true
		out = append(out, m)
	}
	sort.Strings(out)
	return out, nil
}

func cuUSBDevices() []string {
	entries, err := os.ReadDir("/dev")
	if err != nil {
		return nil
	}
	var out []string
	for _, e := range entries {
		name := e.Name()
		if strings.HasPrefix(name, "cu.") || strings.HasPrefix(name, "tty.") {
			if strings.HasPrefix(name, "cu.") {
				out = append(out, "/dev/"+name)
			}
		}
	}
	return out
}

func configure(fd int, config model.SerialConfig) error {
	term, err := unix.IoctlGetTermios(fd, unix.TIOCGETA)
	if err != nil {
		return fmt.Errorf("serial: read terminal settings: %w", err)
	}
	// Raw mode, matching cfmakeraw(3): no echo, signals, canonical mode or
	// byte translation.
	term.Iflag &^= unix.IGNBRK | unix.BRKINT | unix.PARMRK | unix.ISTRIP |
		unix.INLCR | unix.IGNCR | unix.ICRNL | unix.IXON | unix.IXOFF
	term.Oflag &^= unix.OPOST
	term.Lflag &^= unix.ECHO | unix.ECHONL | unix.ICANON | unix.ISIG | unix.IEXTEN
	term.Cflag &^= unix.CSIZE | unix.PARENB | unix.PARODD | unix.CSTOPB | unix.CRTSCTS
	term.Cflag |= unix.CLOCAL | unix.CREAD

	switch config.DataBits {
	case 5:
		term.Cflag |= unix.CS5
	case 6:
		term.Cflag |= unix.CS6
	case 7:
		term.Cflag |= unix.CS7
	default:
		term.Cflag |= unix.CS8
	}
	if config.Parity == model.ParityEven || config.Parity == model.ParityOdd {
		term.Cflag |= unix.PARENB
		if config.Parity == model.ParityOdd {
			term.Cflag |= unix.PARODD
		}
	}
	if config.StopBits == 2 {
		term.Cflag |= unix.CSTOPB
	}
	switch config.FlowControl {
	case model.FlowHardware:
		term.Cflag |= unix.CRTSCTS
	case model.FlowSoftware:
		term.Iflag |= unix.IXON | unix.IXOFF
	}
	baud, _ := baudConstant(config.BaudRate)
	term.Ispeed = baud
	term.Ospeed = baud
	term.Cc[unix.VMIN] = 1
	term.Cc[unix.VTIME] = 0
	if err := unix.IoctlSetTermios(fd, unix.TIOCSETA, term); err != nil {
		return fmt.Errorf("serial: apply terminal settings: %w", err)
	}
	_, _ = unix.Seek(fd, 0, io.SeekStart)
	_ = syscall.SetNonblock(fd, true)
	return nil
}

func baudConstant(rate int) (uint64, bool) {
	switch rate {
	case 50:
		return unix.B50, true
	case 75:
		return unix.B75, true
	case 110:
		return unix.B110, true
	case 134:
		return unix.B134, true
	case 150:
		return unix.B150, true
	case 200:
		return unix.B200, true
	case 300:
		return unix.B300, true
	case 600:
		return unix.B600, true
	case 1200:
		return unix.B1200, true
	case 1800:
		return unix.B1800, true
	case 2400:
		return unix.B2400, true
	case 4800:
		return unix.B4800, true
	case 9600:
		return unix.B9600, true
	case 19200:
		return unix.B19200, true
	case 38400:
		return unix.B38400, true
	case 57600:
		return unix.B57600, true
	case 115200:
		return unix.B115200, true
	case 230400:
		return unix.B230400, true
	default:
		return 0, false
	}
}
