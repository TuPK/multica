#!/bin/sh
# Tests public/install.sh against a local HTTPS server that serves small fake release
# archives. Each case runs the installer with `env -i`, a temporary HOME and bin
# directory, and stubbed uname, sysctl and sudo commands, so the host's home
# directory, /usr/local/bin and real sudo are never touched.
#
# Needs: sh, curl, tar, openssl, python3. Run from apps/landing:
#   sh test/install-sh.test.sh
set -eu

LANDING_DIR="$(cd "$(dirname "$0")/.." && pwd)"
INSTALLER="$LANDING_DIR/public/install.sh"
WORK="$(mktemp -d)"
SERVER_PID=""

cleanup() {
  if [ -n "$SERVER_PID" ]; then
    kill "$SERVER_PID" 2>/dev/null || true
  fi
  rm -rf "$WORK"
}
trap cleanup EXIT

PASS=0
FAIL=0

# check DESCRIPTION COMMAND...: passes when COMMAND exits 0.
check() {
  desc="$1"
  shift
  if "$@"; then
    PASS=$((PASS + 1))
    printf 'ok - %s\n' "$desc"
  else
    FAIL=$((FAIL + 1))
    printf 'not ok - %s\n' "$desc"
  fi
}

# check_not DESCRIPTION COMMAND...: passes when COMMAND exits non-zero.
check_not() {
  desc="$1"
  shift
  if "$@"; then
    FAIL=$((FAIL + 1))
    printf 'not ok - %s\n' "$desc"
  else
    PASS=$((PASS + 1))
    printf 'ok - %s\n' "$desc"
  fi
}

sha256_of() {
  if command -v sha256sum >/dev/null 2>&1; then
    sha256sum "$1" | awk '{ print $1 }'
  else
    shasum -a 256 "$1" | awk '{ print $1 }'
  fi
}

# make_release DIR TARGET: writes delegora-cli-TARGET.tar.gz. The fake binary logs its
# arguments, the kind of stdin it received, and its target name, then exits with
# DELEGORA_TEST_SETUP_EXIT (default 0).
make_release() {
  name="delegora-cli-$2"
  mkdir -p "$1/$name"
  cat > "$1/$name/delegora" <<EOF
#!/bin/sh
{
  printf 'target=%s\n' "$2"
  printf 'args=%s\n' "\$*"
  if [ -p /dev/stdin ]; then printf 'stdin=pipe\n'; elif [ -t 0 ]; then printf 'stdin=tty\n'; else printf 'stdin=other\n'; fi
} >> "\$DELEGORA_TEST_LOG"
exit "\${DELEGORA_TEST_SETUP_EXIT:-0}"
EOF
  chmod +x "$1/$name/delegora"
  tar -czf "$1/$name.tar.gz" -C "$1" "$name"
  rm -rf "$1/$name"
}

# write_checksums DIR FILE...: writes checksums.txt in the "<sha256>  <name>" format.
write_checksums() {
  dir="$1"
  shift
  : > "$dir/checksums.txt"
  for f in "$@"; do
    printf '%s  %s\n' "$(sha256_of "$dir/$f")" "$f" >> "$dir/checksums.txt"
  done
}

# Stubs shared by every case.
SHIM="$WORK/shim"
mkdir -p "$SHIM"
cat > "$SHIM/uname" <<'EOF'
#!/bin/sh
case "$1" in
  -s) echo "$FAKE_UNAME_S" ;;
  -m) echo "$FAKE_UNAME_M" ;;
  *) exit 2 ;;
esac
EOF
cat > "$SHIM/sysctl" <<'EOF'
#!/bin/sh
echo "$SYSCTL_ARM64"
EOF
cat > "$SHIM/sudo" <<'EOF'
#!/bin/sh
echo "sudo was called" >> "$DELEGORA_TEST_LOG"
exit 1
EOF
chmod +x "$SHIM"/uname "$SHIM"/sysctl "$SHIM"/sudo

# Fixture sites: good (valid checksums), bad-sum (wrong linux checksum), no-entry
# (linux archive present, but checksums.txt lists only darwin).
SITE="$WORK/site"
mkdir -p "$SITE/good" "$SITE/bad-sum" "$SITE/no-entry"
for target in linux-amd64 darwin-amd64 darwin-arm64; do
  make_release "$SITE/good" "$target"
done
write_checksums "$SITE/good" delegora-cli-linux-amd64.tar.gz delegora-cli-darwin-amd64.tar.gz delegora-cli-darwin-arm64.tar.gz
cp "$SITE/good/delegora-cli-linux-amd64.tar.gz" "$SITE/bad-sum/"
printf '%064d  %s\n' 0 delegora-cli-linux-amd64.tar.gz > "$SITE/bad-sum/checksums.txt"
cp "$SITE/good/delegora-cli-linux-amd64.tar.gz" "$SITE/no-entry/"
cp "$SITE/good/delegora-cli-darwin-amd64.tar.gz" "$SITE/good/delegora-cli-darwin-arm64.tar.gz" "$SITE/no-entry/"
write_checksums "$SITE/no-entry" delegora-cli-darwin-amd64.tar.gz delegora-cli-darwin-arm64.tar.gz

# Self-signed certificate for localhost and 127.0.0.1. curl trusts it through CURL_CA_BUNDLE.
CA="$WORK/cert.pem"
KEY="$WORK/key.pem"
openssl req -x509 -newkey rsa:2048 -nodes -keyout "$KEY" -out "$CA" -days 2 \
  -subj "/CN=localhost" -addext "subjectAltName=DNS:localhost,IP:127.0.0.1" >/dev/null 2>&1

cat > "$WORK/serve.py" <<'EOF'
import functools
import http.server
import ssl
import sys

site, cert, key, port_file = sys.argv[1:5]
handler = functools.partial(http.server.SimpleHTTPRequestHandler, directory=site)
httpd = http.server.ThreadingHTTPServer(("127.0.0.1", 0), handler)
context = ssl.SSLContext(ssl.PROTOCOL_TLS_SERVER)
context.load_cert_chain(cert, key)
httpd.socket = context.wrap_socket(httpd.socket, server_side=True)
with open(port_file, "w") as f:
    f.write(str(httpd.server_address[1]))
httpd.serve_forever()
EOF

python3 "$WORK/serve.py" "$SITE" "$CA" "$KEY" "$WORK/port" >"$WORK/server.log" 2>&1 &
SERVER_PID=$!
waited=0
while [ ! -s "$WORK/port" ]; do
  waited=$((waited + 1))
  if [ "$waited" -gt 50 ]; then
    echo "test server did not start" >&2
    cat "$WORK/server.log" >&2
    exit 1
  fi
  sleep 0.1
done
HOST="https://127.0.0.1:$(cat "$WORK/port")"

# new_case NAME: a fresh sandbox with the default settings. Override the globals after the call.
new_case() {
  CASE="$WORK/case-$1"
  mkdir -p "$CASE/home"
  : > "$CASE/log"
  UNAME_S=Linux
  UNAME_M=x86_64
  SYSCTL_ARM64=0
  SETUP_EXIT=0
  STDIN_MODE=null
  BIN_OVERRIDE=1
  BASE="$HOST/good"
}

# run_env COMMAND...: runs COMMAND with only the environment the installer should see.
run_env() {
  if [ "$BIN_OVERRIDE" = 1 ]; then
    env -i HOME="$CASE/home" PATH="$SHIM:$PATH" CURL_CA_BUNDLE="$CA" \
      FAKE_UNAME_S="$UNAME_S" FAKE_UNAME_M="$UNAME_M" SYSCTL_ARM64="$SYSCTL_ARM64" \
      DELEGORA_TEST_LOG="$CASE/log" DELEGORA_DOWNLOAD_BASE_URL="$BASE" \
      DELEGORA_TEST_SETUP_EXIT="$SETUP_EXIT" DELEGORA_BIN_DIR="$CASE/bin" \
      "$@"
  else
    env -i HOME="$CASE/home" PATH="$SHIM:$PATH" CURL_CA_BUNDLE="$CA" \
      FAKE_UNAME_S="$UNAME_S" FAKE_UNAME_M="$UNAME_M" SYSCTL_ARM64="$SYSCTL_ARM64" \
      DELEGORA_TEST_LOG="$CASE/log" DELEGORA_DOWNLOAD_BASE_URL="$BASE" \
      DELEGORA_TEST_SETUP_EXIT="$SETUP_EXIT" \
      "$@"
  fi
}

# run_install: runs the installer. Sets RC and writes combined output to $CASE/out.
run_install() {
  set +e
  if [ "$STDIN_MODE" = pipe ]; then
    # Same shape as `curl ... | sh`: the script itself arrives on stdin.
    cat "$INSTALLER" | run_env sh >"$CASE/out" 2>&1
  else
    run_env sh "$INSTALLER" </dev/null >"$CASE/out" 2>&1
  fi
  RC=$?
  set -e
}

out_has() {
  grep -q -F "$1" "$CASE/out"
}

log_has() {
  grep -q -F "$1" "$CASE/log"
}

# Linux amd64 through a pipe: the normal `curl | sh` path.
new_case linux-pipe
UNAME_S=Linux
UNAME_M=x86_64
STDIN_MODE=pipe
run_install
check "linux install exits 0" test "$RC" -eq 0
check "binary is installed and executable" test -x "$CASE/bin/delegora"
check "installed binary comes from the linux-amd64 archive" log_has "target=linux-amd64"
check "setup runs with the installed binary" log_has "args=setup"
check_not "setup does not read the piped script from stdin" log_has "stdin=pipe"
check "checksum is verified before install" out_has "Checksum verified"
check_not "sudo is never called" log_has "sudo was called"

# Apple silicon Mac.
new_case darwin-arm64
UNAME_S=Darwin
UNAME_M=arm64
run_install
check "darwin arm64 install exits 0" test "$RC" -eq 0
check "darwin arm64 uses the darwin-arm64 archive" log_has "target=darwin-arm64"
check "PATH hint is printed when the bin directory is not on PATH" out_has 'export PATH="'"$CASE/bin"':$PATH"'

# Intel Mac, which is not running under Rosetta.
new_case darwin-amd64
UNAME_S=Darwin
UNAME_M=x86_64
SYSCTL_ARM64=0
run_install
check "intel Mac install exits 0" test "$RC" -eq 0
check "intel Mac uses the darwin-amd64 archive" log_has "target=darwin-amd64"

# Intel-reporting uname on Apple silicon (Rosetta 2): the native archive is chosen.
new_case rosetta
UNAME_S=Darwin
UNAME_M=x86_64
SYSCTL_ARM64=1
run_install
check "Rosetta install exits 0" test "$RC" -eq 0
check "Rosetta install uses the native darwin-arm64 archive" log_has "target=darwin-arm64"

# Checksum mismatch: nothing may be installed.
new_case bad-sum
BASE="$HOST/bad-sum"
run_install
check_not "checksum mismatch exits non-zero" test "$RC" -eq 0
check "checksum mismatch reports the mismatch" out_has "checksum mismatch"
check "checksum mismatch installs no binary" test ! -e "$CASE/bin/delegora"
check_not "checksum mismatch never runs setup" log_has "args=setup"

# checksums.txt does not list the archive: nothing may be installed.
new_case no-entry
BASE="$HOST/no-entry"
run_install
check_not "missing checksum entry exits non-zero" test "$RC" -eq 0
check "missing checksum entry is reported" out_has "does not list exactly one entry"
check "missing checksum entry installs no binary" test ! -e "$CASE/bin/delegora"

# Unsupported platforms fail with a clear message before any download.
new_case unsupported-os
UNAME_S=FreeBSD
UNAME_M=x86_64
run_install
check_not "unsupported OS exits non-zero" test "$RC" -eq 0
check "unsupported OS is named in the error" out_has "unsupported operating system: FreeBSD"

new_case windows-shell
UNAME_S=MINGW64_NT-10.0
UNAME_M=x86_64
run_install
check_not "Git Bash on Windows exits non-zero" test "$RC" -eq 0
check "Git Bash is pointed to install.ps1" out_has "install.ps1"

new_case unsupported-arch
UNAME_S=Linux
UNAME_M=i686
run_install
check_not "unsupported CPU exits non-zero" test "$RC" -eq 0
check "unsupported CPU is named in the error" out_has "unsupported CPU architecture: i686"

# The base URL must be https, so a downgrade is refused before any request.
new_case plain-http
BASE="http://127.0.0.1:1/good"
run_install
check_not "plain http base URL exits non-zero" test "$RC" -eq 0
check "plain http base URL is refused" out_has "must be an https:// URL"

# A failing setup keeps the installed binary and reports the failure.
new_case setup-fails
SETUP_EXIT=3
run_install
check_not "failing setup exits non-zero" test "$RC" -eq 0
check "failing setup status is reported" out_has "delegora setup exited with status 3"
check "binary stays installed when setup fails" test -x "$CASE/bin/delegora"

# Without DELEGORA_BIN_DIR the binary goes to ~/.local/bin unless /usr/local/bin is writable.
# Skipped when it is writable, so the test never installs into the real system directory.
new_case default-bin
BIN_OVERRIDE=0
if [ -w /usr/local/bin ]; then
  printf 'skip - default bin directory (/usr/local/bin is writable on this machine)\n'
else
  run_install
  check "default install exits 0" test "$RC" -eq 0
  check "default install goes to ~/.local/bin" test -x "$CASE/home/.local/bin/delegora"
fi

printf '\n%d passed, %d failed\n' "$PASS" "$FAIL"
[ "$FAIL" -eq 0 ]
