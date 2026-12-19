#!/bin/sh
# Builds dist/goheadache_<version>_arm64.deb for the CardputerZero AppStore.
# Needs go, git and dpkg-deb (macOS: brew install dpkg).
#
# Every file that goes into a directory shared with other packages is named
# after this one, and there are no maintainer scripts, services or config
# files, so installing or removing it leaves other apps alone.
set -eu
cd "$(dirname "$0")/.."

version=$(sed -n 's/^ *"version": *"\([^"]*\)".*/\1/p' app-builder.json)
root=$(mktemp -d)
trap 'rm -rf "$root"' EXIT

bin="$root/usr/bin"
launcher="$root/usr/share/APPLaunch"
doc="$root/usr/share/doc/goheadache"
mkdir -p "$bin" "$launcher/applications" "$launcher/share/images" "$doc" "$root/DEBIAN" dist

CGO_ENABLED=0 GOOS=linux GOARCH=arm64 go build -trimpath -ldflags='-s -w' -o "$bin/goHeadache" .
cp packaging/goheadache.desktop "$launcher/applications/"
cp packaging/icon.png "$launcher/share/images/goheadache.png"
cp LICENSE "$doc/copyright"

cat > "$root/DEBIAN/control" <<CONTROL
Package: goheadache
Version: $version
Architecture: arm64
Maintainer: arsk-dev <3354952+arsk-dev@users.noreply.github.com>
Installed-Size: $(du -sk "$root/usr" | cut -f1)
Depends: ca-certificates
Section: utils
Priority: optional
Homepage: https://github.com/arsk-dev/goHeadache
Description: Headache risk from falling air pressure
 Hourly weather and air pressure for places in Japan and worldwide, with a
 rough estimate of headache risk. Not medical advice.
CONTROL

find "$root" -type d -exec chmod 755 {} +
find "$root" -type f -exec chmod 644 {} +
chmod 755 "$bin/goHeadache"
SOURCE_DATE_EPOCH=$(git log -1 --format=%ct)
export SOURCE_DATE_EPOCH
dpkg-deb --root-owner-group -Zxz --build "$root" "dist/goheadache_${version}_arm64.deb"
