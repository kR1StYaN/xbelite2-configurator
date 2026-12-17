# Graphical interface: design

**Why:** set up Elite 2 profiles with the mouse, without booting Windows and without a terminal.

**Goals:** AppImage with its own window; start, plug in, configure. Mappings (normal and shift),
color, vibration, live view, automatic backups, demo mode. German interface.

**Non-goals:** firmware updates and calibration (most harm if they go wrong), Bluetooth
configuration, publishing to GitHub for now.

**Constraints:** the wired controller's USB node is root-only on Bazzite, so the first start
needs one password prompt (pkexec) to install a udev rule. The program itself never runs as root.

**Approaches**
- Chosen: Go program with an embedded page in a WebKitGTK window. Reuses the USB code as is.
- Pure website over WebUSB: Chromium will not detach the kernel's Xbox driver, so it would need a
  udev rule that stops the controller from working as a wired gamepad.
- GTK in Python or Qt/Kirigami: a second language next to the USB code, or much more work.

**Safety:** read the profile fresh before each write, back it up first (no backup, no write),
change only bytes the user changed, let WriteProfile read back and verify. The API listens on
127.0.0.1 only and needs a random token.
