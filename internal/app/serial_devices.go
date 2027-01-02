package app

import (
	"errors"
	"os"
	"runtime"
	"sort"
	"strings"
)

// serialDeviceLister discovers local serial ports. Tests replace it.
var serialDeviceLister = listSerialDevices

// listSerialDevices returns the serial device nodes this machine exposes,
// matching the platform bridge the Flutter editor uses:
//   - macOS lists /dev/cu.* (call-out nodes), skipping Bluetooth incoming.
//   - Linux lists /dev/ttyUSB*, /dev/ttyACM* and /dev/ttyS*.
func listSerialDevices() ([]string, error) {
	var prefixes []string
	switch runtime.GOOS {
	case "darwin":
		prefixes = []string{"cu."}
	case "linux":
		prefixes = []string{"ttyUSB", "ttyACM", "ttyS"}
	default:
		return nil, errors.New("serial ports are not supported on " + runtime.GOOS)
	}
	entries, err := os.ReadDir("/dev")
	if err != nil {
		return nil, err
	}
	devices := make([]string, 0, len(entries))
	for _, entry := range entries {
		name := entry.Name()
		if entry.IsDir() {
			continue
		}
		if strings.Contains(name, "Bluetooth-Incoming") {
			continue
		}
		matched := false
		for _, prefix := range prefixes {
			if strings.HasPrefix(name, prefix) {
				matched = true
				break
			}
		}
		if !matched {
			continue
		}
		devices = append(devices, "/dev/"+name)
	}
	sort.Strings(devices)
	return devices, nil
}

// scanSerialDevices discovers serial devices for the server form and fills
// the device selector. When the field is blank the first device is selected.
func (a *App) scanSerialDevices(form *serverForm) {
	if form == nil || form.serialScanBusy.Peek() {
		return
	}
	form.serialScanBusy.Set(true)
	form.serialScanError.Set("")
	go func() {
		devices, err := serialDeviceLister()
		a.post(func() {
			form.serialScanBusy.Set(false)
			if err != nil {
				form.serialDevices.Set(nil)
				form.serialScanError.Set("Could not scan serial devices: " + err.Error())
				return
			}
			form.serialDevices.Set(devices)
			if strings.TrimSpace(form.serialDevice.Peek()) == "" && len(devices) > 0 {
				form.serialDevice.Set(devices[0])
			}
		})
	}()
}
