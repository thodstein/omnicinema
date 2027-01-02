#!/usr/bin/env bash
# Packages the Flutter Web/PWA build for Samsung Tizen (.wgt) and LG webOS (.ipk).
#
# Usage: scripts/package_tv_pwa.sh <web-build-dir> <version> <out-dir>
#
# Both packages are unsigned developer packages (Tizen: install via Tizen Studio /
# `tizen install` in developer mode; webOS: enable Developer Mode on the TV and
# install with `ares-install`, or sign with the vendor certificate for store mode).
# See docs/13_TV_PWA_TIZEN_WEBOS.md.
set -euo pipefail

WEB_DIR="${1:?укажите каталог web-сборки (apps/client/build/web)}"
VERSION="${2:?укажите версию приложения}"
OUT_DIR="${3:?укажите каталог результатов (apps/client/dist)}"

if [ ! -f "$WEB_DIR/index.html" ]; then
  echo "Не найден $WEB_DIR/index.html — сначала выполните flutter build web" >&2
  exit 1
fi
if [ ! -f "$WEB_DIR/icons/Icon-192.png" ]; then
  echo "Не найден $WEB_DIR/icons/Icon-192.png (иконка PWA)" >&2
  exit 1
fi

mkdir -p "$OUT_DIR"
OUT_DIR="$(cd "$OUT_DIR" && pwd)"

WORK_DIR="$(mktemp -d)"
cleanup() { rm -rf "$WORK_DIR"; }
trap cleanup EXIT

# ---------------------------------------------------------------- Tizen .wgt
TIZEN_DIR="$WORK_DIR/tizen"
cp -r "$WEB_DIR" "$TIZEN_DIR"
cat > "$TIZEN_DIR/config.xml" <<EOF
<?xml version="1.0" encoding="UTF-8"?>
<widget xmlns="http://www.w3.org/ns/widgets" xmlns:tizen="http://tizen.org/ns/widgets" id="http://omnicinema.local/OmniCinema" version="${VERSION}" viewmodes="maximized">
  <name>OmniCinema</name>
  <description>Персональный онлайн-кинотеатр OmniCinema (PWA-оболочка для Tizen TV)</description>
  <author href="https://github.com/thodstein/omnicinema" email="thodstein@users.noreply.github.com">OmniCinema</author>
  <icon src="icons/Icon-192.png"/>
  <content src="index.html"/>
  <tizen:application id="omnicinema.omnicinema" package="omnicinema" required_version="2.3"/>
  <tizen:profile name="tv-samsung"/>
  <tizen:privilege name="http://tizen.org/privilege/internet"/>
  <tizen:privilege name="http://tizen.org/privilege/network.get"/>
  <tizen:allow-navigation>*</tizen:allow-navigation>
  <tizen:setting screen-orientation="landscape" context-menu="disable" background-support="disable" encryption="disable" install-location="auto" hwkey-event="enable"/>
</widget>
EOF
TIZEN_OUT="$OUT_DIR/OmniCinema-tizen-${VERSION}.wgt"
rm -f "$TIZEN_OUT"
(cd "$TIZEN_DIR" && zip -qr "$TIZEN_OUT" .)
echo "Tizen widget: $TIZEN_OUT"

# ---------------------------------------------------------------- webOS .ipk
WEBOS_DIR="$WORK_DIR/webos"
APP_DIR="$WEBOS_DIR/usr/palm/applications/com.thodstein.omnicinema"
mkdir -p "$APP_DIR"
cp -r "$WEB_DIR/." "$APP_DIR/"
cp "$WEB_DIR/icons/Icon-192.png" "$APP_DIR/icon.png"
cat > "$APP_DIR/appinfo.json" <<EOF
{
  "id": "com.thodstein.omnicinema",
  "version": "${VERSION}",
  "vendor": "OmniCinema",
  "type": "web",
  "main": "index.html",
  "title": "OmniCinema",
  "icon": "icon.png",
  "largeIcon": "icon.png",
  "iconColor": "#08090E",
  "bgColor": "#08090E",
  "disableBackHistoryAPI": true
}
EOF

CONTROL_DIR="$WORK_DIR/control"
mkdir -p "$CONTROL_DIR"
cat > "$CONTROL_DIR/control" <<EOF
Package: com.thodstein.omnicinema
Version: ${VERSION}
Architecture: all
Maintainer: OmniCinema <thodstein@users.noreply.github.com>
Section: webos
Description: OmniCinema — персональный онлайн-кинотеатр (PWA-оболочка для webOS)
webOS-Package-Format-Version: 3
webOS-Compress-Type: gzip
EOF

tar -C "$CONTROL_DIR" --owner=0 --group=0 --numeric-owner -czf "$WORK_DIR/control.tar.gz" control
tar -C "$WEBOS_DIR" --owner=0 --group=0 --numeric-owner -czf "$WORK_DIR/data.tar.gz" usr
printf '2.0\n' > "$WORK_DIR/debian-binary"
WEBOS_OUT="$OUT_DIR/OmniCinema-webos-${VERSION}.ipk"
rm -f "$WEBOS_OUT"
(cd "$WORK_DIR" && ar rD "$WEBOS_OUT" debian-binary control.tar.gz data.tar.gz)
echo "webOS package: $WEBOS_OUT"
ls -lh "$TIZEN_OUT" "$WEBOS_OUT"
