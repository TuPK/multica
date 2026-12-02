#!/bin/sh
# Delegora CLI installer for macOS and Linux. It installs the `delegora` binary,
# then runs `delegora setup` to sign in and start the daemon.
#
#   curl -fsSL https://delegora.io.vn/install.sh | sh
#
# The archive and checksums.txt come from the same host over HTTPS. The binary is
# installed only after the archive's SHA-256 matches its checksums.txt entry. The
# script never runs sudo.
#
# Environment variables:
#   DELEGORA_DOWNLOAD_BASE_URL  https:// URL that serves the archives and checksums.txt
#                               (default: https://delegora.io.vn/downloads)
#   DELEGORA_BIN_DIR            Directory for the binary
#                               (default: /usr/local/bin if writable, otherwise ~/.local/bin)
set -eu

die() {
  printf 'install.sh: error: %s\n' "$1" >&2
  exit 1
}

warn() {
  printf 'install.sh: warning: %s\n' "$1" >&2
}

say() {
  printf '==> %s\n' "$1"
}

need_cmd() {
  command -v "$1" >/dev/null 2>&1 || die "$1 is required but was not found in PATH"
}

sha256_of() {
  if command -v sha256sum >/dev/null 2>&1; then
    sha256sum "$1" | awk '{ print $1 }'
  else
    shasum -a 256 "$1" | awk '{ print $1 }'
  fi
}

# Sets OS and ARCH to the names used in the archive file names.
detect_platform() {
  case "$(uname -s)" in
    Darwin) OS=darwin ;;
    Linux) OS=linux ;;
    MINGW* | MSYS* | CYGWIN*)
      die "this is a Windows shell. Run install.ps1 in PowerShell instead: irm https://delegora.io.vn/install.ps1 | iex" ;;
    *) die "unsupported operating system: $(uname -s). This script supports macOS and Linux." ;;
  esac

  case "$(uname -m)" in
    x86_64 | amd64) ARCH=amd64 ;;
    arm64 | aarch64) ARCH=arm64 ;;
    *) die "unsupported CPU architecture: $(uname -m). Supported: x86_64 and arm64." ;;
  esac

  # Under Rosetta 2, uname reports x86_64 on an Apple silicon Mac. Use the native build.
  if [ "$OS" = darwin ] && [ "$ARCH" = amd64 ] && [ "$(sysctl -n hw.optional.arm64 2>/dev/null || echo 0)" = 1 ]; then
    ARCH=arm64
  fi
}

# Sets BIN_DIR. Root-owned /usr/local/bin is used only when this user can already write to it.
choose_bin_dir() {
  if [ -n "${DELEGORA_BIN_DIR:-}" ]; then
    BIN_DIR="$DELEGORA_BIN_DIR"
  elif [ -d /usr/local/bin ] && [ -w /usr/local/bin ]; then
    BIN_DIR=/usr/local/bin
  else
    BIN_DIR="$HOME/.local/bin"
  fi
}

download() {
  # --proto keeps every request, including redirects, on HTTPS.
  curl --proto '=https' --tlsv1.2 -fsSL -o "$2" "$1" || die "could not download $1"
}

run_setup() {
  setup_status=0
  if [ -t 0 ]; then
    "$BIN_DIR/delegora" setup || setup_status=$?
  elif (: </dev/tty) 2>/dev/null; then
    # The script itself arrived on stdin (curl | sh). Give setup the terminal so its prompts work.
    "$BIN_DIR/delegora" setup </dev/tty || setup_status=$?
  else
    warn "no terminal is attached. If setup asks a question, run \"$BIN_DIR/delegora setup\" in a terminal."
    "$BIN_DIR/delegora" setup </dev/null || setup_status=$?
  fi
  [ "$setup_status" -eq 0 ] || die "delegora setup exited with status $setup_status. Run \"$BIN_DIR/delegora setup\" to try again."
}

main() {
  BASE_URL="${DELEGORA_DOWNLOAD_BASE_URL:-https://delegora.io.vn/downloads}"
  BASE_URL="${BASE_URL%/}"
  case "$BASE_URL" in
    https://?*) ;;
    *) die "DELEGORA_DOWNLOAD_BASE_URL must be an https:// URL, got: $BASE_URL" ;;
  esac

  need_cmd curl
  need_cmd tar
  need_cmd awk
  if ! command -v sha256sum >/dev/null 2>&1 && ! command -v shasum >/dev/null 2>&1; then
    die "sha256sum or shasum is required but neither was found in PATH"
  fi

  detect_platform
  NAME="delegora-cli-$OS-$ARCH"
  ARCHIVE="$NAME.tar.gz"

  TMP_DIR="$(mktemp -d)"
  trap 'rm -rf "$TMP_DIR"' EXIT
  trap 'exit 1' HUP INT TERM

  say "Downloading $ARCHIVE"
  download "$BASE_URL/checksums.txt" "$TMP_DIR/checksums.txt"
  download "$BASE_URL/$ARCHIVE" "$TMP_DIR/$ARCHIVE"

  # Each checksums.txt line is "<sha256>  <file name>". Exactly one line must name this archive.
  expected="$(awk -v name="$ARCHIVE" '$2 == name { print $1; found++ } END { if (found != 1) exit 1 }' "$TMP_DIR/checksums.txt")" \
    || die "checksums.txt does not list exactly one entry for $ARCHIVE"
  actual="$(sha256_of "$TMP_DIR/$ARCHIVE")"
  if [ "$actual" != "$expected" ]; then
    die "checksum mismatch for $ARCHIVE: expected $expected, got $actual. Nothing was installed."
  fi
  say "Checksum verified"

  tar -xzf "$TMP_DIR/$ARCHIVE" -C "$TMP_DIR"
  [ -f "$TMP_DIR/$NAME/delegora" ] || die "$ARCHIVE does not contain $NAME/delegora"

  choose_bin_dir
  mkdir -p "$BIN_DIR" || die "cannot create $BIN_DIR"
  install -m 0755 "$TMP_DIR/$NAME/delegora" "$BIN_DIR/delegora"
  say "Installed $BIN_DIR/delegora"

  case ":$PATH:" in
    *":$BIN_DIR:"*) ;;
    *)
      say "$BIN_DIR is not in your PATH. Add this line to your shell profile, then open a new terminal:"
      printf '    export PATH="%s:$PATH"\n' "$BIN_DIR"
      ;;
  esac

  say "Running delegora setup"
  run_setup
  say "Done."
}

main "$@"
