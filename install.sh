#!/bin/sh
# Installs the skill into Claude Code's skills folder and builds the whatnow program next to it
# (~/.claude/skills/whatnow/whatnow: the hook, the commands, the server and the desktop window in one file).
# Run it after you change anything in ./skill or ./app. Needs Go (https://go.dev/dl/).
set -e
HERE="$(cd "$(dirname "$0")" && pwd)"
DEST="$HOME/.claude/skills/whatnow"
SIGN_NAME="whatnow local signing"

# ./install.sh --sign-setup (macOS, once): makes a certificate for signing code, of your own, in your login
# keychain. ./install.sh --app then signs every build of the app with it. Nothing leaves this computer; to undo,
# delete "whatnow local signing" in Keychain Access.
if [ "$1" = "--sign-setup" ]; then
  if [ "$(uname)" != "Darwin" ]; then echo "--sign-setup is for macOS" >&2; exit 0; fi
  if security find-certificate -c "$SIGN_NAME" >/dev/null 2>&1; then
    echo "\"$SIGN_NAME\" is in the keychain already. Now: ./install.sh --app"; exit 0
  fi
  T="$(mktemp -d)"; trap 'rm -rf "$T"' EXIT
  cat > "$T/c.cnf" <<EOF
[req]
distinguished_name = dn
x509_extensions = ext
prompt = no
[dn]
CN = $SIGN_NAME
[ext]
basicConstraints = critical,CA:false
keyUsage = critical,digitalSignature
extendedKeyUsage = critical,codeSigning
EOF
  PW="$(/usr/bin/openssl rand -hex 12)"
  /usr/bin/openssl req -x509 -newkey rsa:2048 -nodes -days 3650 -config "$T/c.cnf" -keyout "$T/k.pem" -out "$T/c.pem" >/dev/null 2>&1
  /usr/bin/openssl pkcs12 -export -inkey "$T/k.pem" -in "$T/c.pem" -name "$SIGN_NAME" -out "$T/c.p12" -passout "pass:$PW" >/dev/null 2>&1
  security import "$T/c.p12" -k "$HOME/Library/Keychains/login.keychain-db" -P "$PW" -T /usr/bin/codesign >/dev/null
  echo "Made \"$SIGN_NAME\" in your login keychain. Now: ./install.sh --app"
  echo "(The first signing may ask to let codesign use the key: choose Always Allow.)"
  exit 0
fi
FORCE=""; for a in "$@"; do [ "$a" = "--force" ] && FORCE=1; done
# Never an older build over a newer one: the installed program knows the commit it was built from, and when this
# folder's commit is older (an earlier checkout that was not pulled), nothing is installed.
NEW="$(git -C "$HERE" rev-parse HEAD 2>/dev/null || true)"
OLD="$("$DEST/whatnow" version 2>/dev/null || true)"
if [ -z "$FORCE" ] && [ -n "$NEW" ] && [ -n "$OLD" ] && [ "$NEW" != "$OLD" ]; then
  if ! git -C "$HERE" cat-file -e "$OLD^{commit}" 2>/dev/null; then
    echo "The installed whatnow is built from $OLD, a commit this folder does not have (most likely a newer one)." >&2
    echo "Update this folder (git pull) and run again, or ./install.sh --force to install it anyway." >&2
    exit 1
  fi
  if git -C "$HERE" merge-base --is-ancestor "$NEW" "$OLD"; then
    echo "This folder ($(echo "$NEW" | cut -c1-7)) is older than the installed whatnow ($(echo "$OLD" | cut -c1-7)):" >&2
    echo "nothing installed. Update it (git pull) and run again, or ./install.sh --force to install it anyway." >&2
    exit 1
  fi
fi
LDX="-X main.built=$NEW"

mkdir -p "$DEST/examples"
find "$HERE/skill" -maxdepth 1 -type f -exec cp {} "$DEST"/ \;
rm -f "$DEST"/*.py; rm -rf "$DEST/__pycache__"   # the earlier Python version
find "$HERE/examples" -maxdepth 1 -type f -exec cp {} "$DEST/examples/" \;

if ! command -v go >/dev/null 2>&1; then
  echo "Go is not installed: the whatnow program was not built. Install Go and run ./install.sh again." >&2
  exit 1
fi
cd "$HERE"
EXE=whatnow
case "$(uname -s)" in MINGW*|MSYS*|CYGWIN*) EXE=whatnow.exe ;; esac
TMP="$DEST/.new-$EXE"
# With the window (Wails, system WebView). Where the WebView libraries are missing, build the commands only.
case "$(uname -s)" in
  Darwin)
    CGO_LDFLAGS="-framework UniformTypeIdentifiers -mmacosx-version-min=10.13" \
      go build -tags desktop,production -ldflags "-s -w $LDX" -o "$TMP" ./app 2>/dev/null \
      || go build -ldflags "-s -w $LDX" -o "$TMP" ./app ;;
  Linux)   # WebKitGTK 4.1 (Debian 12, Ubuntu 22.04 and newer), then 4.0, then no window
    go build -tags desktop,production,webkit2_41 -ldflags "-s -w $LDX" -o "$TMP" ./app 2>/dev/null \
      || go build -tags desktop,production -ldflags "-s -w $LDX" -o "$TMP" ./app 2>/dev/null \
      || { echo "WebKitGTK not found (libwebkit2gtk-4.1-dev): building without the window" >&2;
           go build -ldflags "-s -w $LDX" -o "$TMP" ./app; } ;;
  *)       # Windows (Git Bash): WebView2 needs no C compiler
    go build -tags desktop,production -ldflags "-s -w -H windowsgui $LDX" -o "$TMP" ./app ;;
esac
mv -f "$TMP" "$DEST/$EXE"   # a rename: hooks running right now keep the old file

# The autostarted server runs this program: restart it so it serves the new pages.
if [ "$(uname)" = "Darwin" ] && [ -f "$HOME/Library/LaunchAgents/whatnow.server.plist" ] \
   && grep -q "$DEST/whatnow" "$HOME/Library/LaunchAgents/whatnow.server.plist"; then
  launchctl kickstart -k "gui/$(id -u)/whatnow.server" >/dev/null 2>&1 || true
elif command -v systemctl >/dev/null 2>&1 && [ -f "$HOME/.config/systemd/user/whatnow.service" ]; then
  systemctl --user restart whatnow.service >/dev/null 2>&1 || true
fi
echo "Installed to $DEST"

# ./install.sh --app (macOS): also build the desktop app, put it into /Applications and open it. An app window that
# is open is closed first and opened again, so the window and the server are always of the same version; the
# sessions shown in its terminal keep running in the background.
case " $* " in *" --app "*) APPX=1 ;; esac
if [ -n "$APPX" ]; then
  if [ "$(uname)" != "Darwin" ]; then
    echo "--app installs the macOS app; on this system start the window with: $DEST/$EXE" >&2
    exit 0
  fi
  WAILS="$(command -v wails || echo "$(go env GOPATH)/bin/wails")"
  if [ ! -x "$WAILS" ]; then
    echo "wails is not installed: go install github.com/wailsapp/wails/v2/cmd/wails@v2.17.1" >&2
    exit 1
  fi
  (cd "$HERE/app" && "$WAILS" build -clean -ldflags "$LDX" >/dev/null)
  APP="/Applications/whatnow.app"
  pkill -f 'whatnow.*\.app/Contents/MacOS/whatnow' 2>/dev/null && sleep 1 || true
  rm -rf "$APP"
  cp -R "$HERE/app/build/bin/whatnow.app" "$APP"
  # Signed with the same identity every time (./install.sh --sign-setup makes one), macOS takes each new build for
  # the same app and keeps what it was allowed (the Documents folder, notifications, screen recording). Without
  # one the build is signed "ad hoc": to macOS every build is a new app, and it asks all of it again.
  SIGN="${WHATNOW_SIGN_ID:-$SIGN_NAME}"
  if security find-certificate -c "$SIGN" >/dev/null 2>&1; then
    codesign --force --deep -s "$SIGN" "$APP" >/dev/null 2>&1 && echo "Signed as \"$SIGN\"" \
      || echo "Could not sign as \"$SIGN\"; the app is installed with an ad hoc signature" >&2
  else
    echo "Not signed with an identity of yours: macOS will ask for its permissions again after every update. Once: ./install.sh --sign-setup"
  fi
  # Links whatnow://work/<id> open the app: macOS is told which copy answers to them (the installed one; the
  # copy the build left in app/build would claim them too, so it is removed).
  rm -rf "$HERE/app/build/bin/whatnow.app"
  LSREG="/System/Library/Frameworks/CoreServices.framework/Frameworks/LaunchServices.framework/Support/lsregister"
  [ -x "$LSREG" ] && "$LSREG" -f "$APP" >/dev/null 2>&1 || true
  open "$APP"
  echo "App installed and opened: $APP"
fi
