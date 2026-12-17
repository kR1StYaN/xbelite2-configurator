#!/usr/bin/env bash
# Build the GUI as an AppImage inside a container:
#   packaging/build-appimage.sh [version]
# libusb is linked statically; GTK 3 and WebKitGTK 4.1 come from the host system.
set -euo pipefail
cd "$(dirname "$0")/.."
version=${1:-$(git describe --tags --always --dirty)}

podman build -q -t localhost/xbelite2-build - <packaging/Containerfile
podman run --rm --security-opt label=disable -e VERSION="$version" \
  -v "$PWD:/src" -v xbelite2-gocache:/go -w /src localhost/xbelite2-build bash -euo pipefail -c '
    mkdir -p /pc /app/usr/bin dist
    libdir=$(pkg-config --variable=libdir libusb-1.0)
    printf "Name: libusb-1.0\nDescription: static\nVersion: %s\nLibs: %s/libusb-1.0.a -ludev -pthread\nCflags: %s\n" \
      "$(pkg-config --modversion libusb-1.0)" "$libdir" "$(pkg-config --cflags libusb-1.0)" >/pc/libusb-1.0.pc
    PKG_CONFIG_PATH=/pc go build -buildvcs=false -trimpath -ldflags "-s -w -X main.version=$VERSION" -o /app/usr/bin/xbelite2-gui ./cmd/xbelite2-gui
    if ldd /app/usr/bin/xbelite2-gui | grep libusb; then echo "libusb is dynamically linked" >&2; exit 1; fi
    cp packaging/xbelite2-gui.desktop packaging/xbelite2-gui.svg LICENSE /app/
    ln -s usr/bin/xbelite2-gui /app/AppRun
    ln -s xbelite2-gui.svg /app/.DirIcon
    desktop-file-validate /app/xbelite2-gui.desktop
    ARCH=x86_64 /opt/appimagetool --appimage-extract-and-run --no-appstream --runtime-file /opt/runtime /app dist/.new.AppImage'
# Replace, never overwrite: a running copy still reads from the old file.
mv -f dist/.new.AppImage dist/Xbox-Elite-2-x86_64.AppImage
ls -l dist/*.AppImage
