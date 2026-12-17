package gui

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"

	"golang.org/x/sys/unix"
)

// FindUSB looks for a wired Elite Series 2 in sysfs, which needs no access to
// the device itself.
func FindUSB() (id string, writable bool) { return findUSB("/sys/bus/usb/devices", "/dev/bus/usb") }

func findUSB(sys, dev string) (id string, writable bool) {
	matches, _ := filepath.Glob(filepath.Join(sys, "*", "idVendor"))
	for _, m := range matches {
		dir := filepath.Dir(m)
		read := func(name string) string {
			b, _ := os.ReadFile(filepath.Join(dir, name))
			return strings.TrimSpace(string(b))
		}
		if pid := read("idProduct"); read("idVendor") != "045e" || (pid != "0b00" && pid != "0b22") {
			continue
		}
		bus, err1 := strconv.Atoi(read("busnum"))
		num, err2 := strconv.Atoi(read("devnum"))
		if err1 != nil || err2 != nil {
			continue
		}
		node := filepath.Join(dev, fmt.Sprintf("%03d", bus), fmt.Sprintf("%03d", num))
		return node, unix.Access(node, unix.R_OK|unix.W_OK) == nil
	}
	return "", false
}

// RulePath must sort before systemd's 73-seat-late.rules, which acts on uaccess.
const RulePath = "/etc/udev/rules.d/70-xbox-elite2.rules"

// setupScript runs as root. It is a constant: nothing from the page or the
// environment gets into it.
const setupScript = `set -e
mkdir -p /etc/udev/rules.d
cat > ` + RulePath + ` <<'EOF'
# Xbox Elite Series 2 per USB-Kabel: Zugriff fuer den angemeldeten Benutzer.
# Angelegt von xbelite2-gui; kann jederzeit geloescht werden.
SUBSYSTEM=="usb", ENV{DEVTYPE}=="usb_device", ATTR{idVendor}=="045e", ATTR{idProduct}=="0b00", MODE="0660", TAG+="uaccess"
SUBSYSTEM=="usb", ENV{DEVTYPE}=="usb_device", ATTR{idVendor}=="045e", ATTR{idProduct}=="0b22", MODE="0660", TAG+="uaccess"
EOF
chmod 644 ` + RulePath + `
udevadm control --reload
udevadm trigger --settle --subsystem-match=usb --attr-match=idVendor=045e
`

// InstallRule asks for the password in the desktop's own dialog and installs
// the udev rule.
func InstallRule() error {
	out, err := exec.Command("pkexec", "/bin/sh", "-c", setupScript).CombinedOutput()
	if err == nil {
		return nil
	}
	var exit *exec.ExitError
	if errors.As(err, &exit) && (exit.ExitCode() == 126 || exit.ExitCode() == 127) {
		return errors.New("Die Passwortabfrage wurde abgebrochen.")
	}
	return fmt.Errorf("Einrichten fehlgeschlagen: %w %s", err, strings.TrimSpace(string(out)))
}
