#!/usr/bin/env bash
set -euo pipefail

REPO="${WORKORCH_REPO:-muidea/workorch}"
INSTALL_DIR="${WORKORCH_INSTALL_DIR:-${HOME}/.local/bin}"
TARGET_VERSION="${WORKORCH_VERSION:-}"
FROM_DIR=""
CHECK_ONLY=0
FORCE=0
UNINSTALL=0

usage() {
  cat <<'EOF'
WorkOrch one-click installer and upgrader.

Usage:
  install.sh [options]

Options:
  --version <ver>       Install or upgrade/downgrade to a specific release (e.g. v0.1.0)
  --install-dir <dir>   Target installation directory (default: ~/.local/bin)
  --from-dir <dir>      Install/upgrade from a local release directory containing
                        workorch_<ver>_<os>_<arch>.tar.gz and SHA256SUMS
  --check               Check installed version against latest/target version without installing
  --force               Reinstall even if the target version is already installed
  --uninstall           Remove workorch from the target installation directory
  -h, --help            Show this help message

Environment variables:
  WORKORCH_REPO         GitHub repo owner/name (default: muidea/workorch)
  WORKORCH_INSTALL_DIR  Default installation directory (default: ~/.local/bin)
  WORKORCH_VERSION      Default target version tag
  GITHUB_TOKEN          Optional token for GitHub API requests
  HTTP_PROXY / HTTPS_PROXY / NO_PROXY
                        Standard proxy variables honored by curl/wget
EOF
}

log() {
  printf '[workorch] %s\n' "$*"
}

die() {
  printf '[workorch] error: %s\n' "$*" >&2
  exit 1
}

normalize_tag() {
  local v="$1"
  v="${v#refs/tags/}"
  if [[ -n "$v" && "$v" != v* ]]; then
    v="v${v}"
  fi
  printf '%s' "$v"
}

strip_v() {
  local v="$1"
  printf '%s' "${v#v}"
}

detect_platform() {
  local raw_os raw_arch
  raw_os="$(uname -s)"
  raw_arch="$(uname -m)"

  EXT="tar.gz"
  BIN_NAME="workorch"
  case "$raw_os" in
    Linux)                 OS="linux" ;;
    Darwin)                OS="darwin" ;;
    MINGW*|MSYS*|CYGWIN*)  OS="windows"; EXT="zip"; BIN_NAME="workorch.exe" ;;
    *)                     die "unsupported operating system: ${raw_os} (supported: Linux, Darwin, Windows)" ;;
  esac

  case "$raw_arch" in
    x86_64|amd64)  ARCH="amd64" ;;
    arm64|aarch64) ARCH="arm64" ;;
    *)             die "unsupported architecture: ${raw_arch} (supported: amd64, arm64)" ;;
  esac
}

download() {
  local url="$1"
  local dest="$2"
  local auth_header=()
  if [[ -n "${GITHUB_TOKEN:-}" && "$url" == https://api.github.com/* ]]; then
    auth_header=(-H "Authorization: Bearer ${GITHUB_TOKEN}")
  fi

  if command -v curl >/dev/null 2>&1; then
    curl -fsSL --retry 3 --connect-timeout 15 "${auth_header[@]}" -o "$dest" "$url"
  elif command -v wget >/dev/null 2>&1; then
    if [[ -n "${GITHUB_TOKEN:-}" && "$url" == https://api.github.com/* ]]; then
      wget -q --timeout=30 --header="Authorization: Bearer ${GITHUB_TOKEN}" -O "$dest" "$url"
    else
      wget -q --timeout=30 -O "$dest" "$url"
    fi
  else
    die "neither curl nor wget is installed"
  fi
}

fetch_text() {
  local url="$1"
  local tmp
  tmp="$(mktemp)"
  if ! download "$url" "$tmp"; then
    rm -f "$tmp"
    return 1
  fi
  cat "$tmp"
  rm -f "$tmp"
}

resolve_latest_version() {
  if [[ -n "$FROM_DIR" ]]; then
    local sums="${FROM_DIR}/SHA256SUMS"
    [[ -f "$sums" ]] || die "SHA256SUMS not found in ${FROM_DIR}"
    local found
    found="$(awk -v suffix="_${OS}_${ARCH}.${EXT}" '
      $2 ~ /^workorch_.*$/ && substr($2, length($2)-length(suffix)+1) == suffix {
        name = $2
        sub(/^workorch_/, "", name)
        sub(suffix "$", "", name)
        print name
      }' "$sums" | sort -V | tail -n 1)"
    [[ -n "$found" ]] || die "no archive for ${OS}/${ARCH} found in ${sums}"
    printf '%s' "$found"
    return 0
  fi

  local api_url="https://api.github.com/repos/${REPO}/releases/latest"
  local body tag=""
  if body="$(fetch_text "$api_url" 2>/dev/null)"; then
    tag="$(printf '%s' "$body" | sed -nE 's/.*"tag_name"[[:space:]]*:[[:space:]]*"([^"]+)".*/\1/p' | head -n 1)"
  fi

  if [[ -z "$tag" ]] && command -v curl >/dev/null 2>&1; then
    local effective
    effective="$(curl -fsSLI -o /dev/null -w '%{url_effective}' --connect-timeout 15 "https://github.com/${REPO}/releases/latest" 2>/dev/null || true)"
    if [[ "$effective" == */releases/tag/* ]]; then
      tag="${effective##*/releases/tag/}"
    fi
  fi

  if [[ -z "$tag" ]] && command -v wget >/dev/null 2>&1; then
    local effective
    effective="$(wget --server-response --spider -q "https://github.com/${REPO}/releases/latest" 2>&1 | sed -nE 's/.*Location:[[:space:]]*([^[:space:]\r]+).*/\1/p' | tail -n 1 || true)"
    if [[ "$effective" == */releases/tag/* ]]; then
      tag="${effective##*/releases/tag/}"
    fi
  fi

  [[ -n "$tag" ]] || die "failed to resolve latest release tag for ${REPO}; pass --version <vX.Y.Z> explicitly"
  normalize_tag "$tag"
}

detect_installed_version() {
  local bin="$1"
  if [[ ! -x "$bin" ]]; then
    return 0
  fi
  local out
  out="$("$bin" --version 2>/dev/null || true)"
  if [[ -n "$out" ]]; then
    printf '%s' "$out" | awk '{print $2}'
  fi
}

compute_sha256() {
  local file="$1"
  if command -v sha256sum >/dev/null 2>&1; then
    sha256sum "$file" | awk '{print $1}'
  elif command -v shasum >/dev/null 2>&1; then
    shasum -a 256 "$file" | awk '{print $1}'
  else
    die "neither sha256sum nor shasum is installed (required for checksum verification)"
  fi
}

ensure_in_path_hint() {
  local dir="$1"
  case ":${PATH}:" in
    *":${dir}:"*) ;;
    *)
      log "note: ${dir} is not in your PATH."
      log "add it with: export PATH=\"${dir}:\$PATH\""
      ;;
  esac
}

while [[ $# -gt 0 ]]; do
  case "$1" in
    --version)
      [[ $# -ge 2 ]] || die "--version requires an argument"
      TARGET_VERSION="$2"
      shift 2
      ;;
    --install-dir)
      [[ $# -ge 2 ]] || die "--install-dir requires an argument"
      INSTALL_DIR="$2"
      shift 2
      ;;
    --from-dir)
      [[ $# -ge 2 ]] || die "--from-dir requires an argument"
      FROM_DIR="$2"
      shift 2
      ;;
    --check)
      CHECK_ONLY=1
      shift
      ;;
    --force)
      FORCE=1
      shift
      ;;
    --uninstall)
      UNINSTALL=1
      shift
      ;;
    -h|--help)
      usage
      exit 0
      ;;
    *)
      die "unknown option: $1 (use --help for usage)"
      ;;
  esac
done

detect_platform
TARGET_BIN="${INSTALL_DIR}/${BIN_NAME}"

if [[ "$UNINSTALL" -eq 1 ]]; then
  if [[ -f "$TARGET_BIN" ]]; then
    rm -f "$TARGET_BIN"
    log "removed ${TARGET_BIN}"
  else
    log "nothing to remove (${TARGET_BIN} not found)"
  fi
  exit 0
fi

if [[ -n "$TARGET_VERSION" ]]; then
  TARGET_VERSION="$(normalize_tag "$TARGET_VERSION")"
else
  TARGET_VERSION="$(resolve_latest_version)"
fi

INSTALLED_BIN="$TARGET_BIN"
if [[ "$CHECK_ONLY" -eq 1 && ! -x "$INSTALLED_BIN" ]]; then
  if command -v workorch >/dev/null 2>&1; then
    INSTALLED_BIN="$(command -v workorch)"
  fi
fi

INSTALLED_RAW="$(detect_installed_version "$INSTALLED_BIN")"
TARGET_NORM="$(strip_v "$TARGET_VERSION")"
INSTALLED_NORM="$(strip_v "$INSTALLED_RAW")"

if [[ "$CHECK_ONLY" -eq 1 ]]; then
  if [[ -z "$INSTALLED_RAW" ]]; then
    log "workorch is not installed (latest/target: ${TARGET_VERSION})."
    log "install with: curl -fsSL https://raw.githubusercontent.com/${REPO}/master/scripts/install.sh | bash"
    exit 0
  fi
  if [[ "$INSTALLED_NORM" == "$TARGET_NORM" ]]; then
    log "workorch ${INSTALLED_RAW} at ${INSTALLED_BIN} is up to date."
    exit 0
  fi
  log "update available: ${INSTALLED_RAW} -> ${TARGET_VERSION} (at ${INSTALLED_BIN})"
  log "upgrade with: curl -fsSL https://raw.githubusercontent.com/${REPO}/master/scripts/install.sh | bash -s -- --version ${TARGET_VERSION}"
  exit 0
fi

if [[ -n "$INSTALLED_RAW" && "$INSTALLED_NORM" == "$TARGET_NORM" && "$FORCE" -eq 0 ]]; then
  log "workorch ${TARGET_VERSION} is already installed at ${TARGET_BIN} (up to date)."
  exit 0
fi

if [[ -n "$INSTALLED_RAW" && "$INSTALLED_NORM" == "$TARGET_NORM" ]]; then
  log "reinstalling workorch ${TARGET_VERSION} for ${OS}/${ARCH}..."
elif [[ -n "$INSTALLED_RAW" ]]; then
  log "upgrading workorch (${INSTALLED_RAW} -> ${TARGET_VERSION}) for ${OS}/${ARCH}..."
else
  log "installing workorch ${TARGET_VERSION} for ${OS}/${ARCH}..."
fi

ARCHIVE="workorch_${TARGET_VERSION}_${OS}_${ARCH}.${EXT}"
TMP_DIR="$(mktemp -d)"
trap 'rm -rf "$TMP_DIR"' EXIT

if [[ -n "$FROM_DIR" ]]; then
  [[ -f "${FROM_DIR}/${ARCHIVE}" ]] || die "archive not found: ${FROM_DIR}/${ARCHIVE}"
  [[ -f "${FROM_DIR}/SHA256SUMS" ]] || die "checksum file not found: ${FROM_DIR}/SHA256SUMS"
  cp "${FROM_DIR}/${ARCHIVE}" "${TMP_DIR}/${ARCHIVE}"
  cp "${FROM_DIR}/SHA256SUMS" "${TMP_DIR}/SHA256SUMS"
else
  BASE_URL="https://github.com/${REPO}/releases/download/${TARGET_VERSION}"
  download "${BASE_URL}/${ARCHIVE}" "${TMP_DIR}/${ARCHIVE}"
  download "${BASE_URL}/SHA256SUMS" "${TMP_DIR}/SHA256SUMS"
fi

EXPECTED_SUM="$(awk -v f="$ARCHIVE" '$2 == f || $2 == "*"f {print $1; exit}' "${TMP_DIR}/SHA256SUMS")"
[[ -n "$EXPECTED_SUM" ]] || die "no checksum entry found for ${ARCHIVE} in SHA256SUMS"
ACTUAL_SUM="$(compute_sha256 "${TMP_DIR}/${ARCHIVE}")"
if [[ "$EXPECTED_SUM" != "$ACTUAL_SUM" ]]; then
  die "SHA-256 mismatch for ${ARCHIVE}: expected ${EXPECTED_SUM}, got ${ACTUAL_SUM}"
fi
log "verified SHA-256 checksum for ${ARCHIVE}"

if [[ "$EXT" == "zip" ]]; then
  if command -v unzip >/dev/null 2>&1; then
    unzip -q -o "${TMP_DIR}/${ARCHIVE}" "$BIN_NAME" -d "${TMP_DIR}"
  elif command -v powershell.exe >/dev/null 2>&1; then
    zip_path="${TMP_DIR}/${ARCHIVE}"
    dest_path="${TMP_DIR}"
    if command -v cygpath >/dev/null 2>&1; then
      zip_path="$(cygpath -w "$zip_path")"
      dest_path="$(cygpath -w "$dest_path")"
    fi
    powershell.exe -NoProfile -Command "Expand-Archive -LiteralPath '${zip_path}' -DestinationPath '${dest_path}' -Force"
  else
    die "unzip or powershell.exe is required to extract ${ARCHIVE}"
  fi
else
  tar -xzf "${TMP_DIR}/${ARCHIVE}" -C "${TMP_DIR}" "$BIN_NAME"
fi
[[ -f "${TMP_DIR}/${BIN_NAME}" ]] || die "extracted archive does not contain '${BIN_NAME}' binary"

if ! mkdir -p "$INSTALL_DIR" 2>/dev/null; then
  die "cannot create install directory ${INSTALL_DIR} (try --install-dir ~/.local/bin or run with sudo)"
fi
if [[ ! -w "$INSTALL_DIR" ]]; then
  die "install directory ${INSTALL_DIR} is not writable (try --install-dir ~/.local/bin or run with sudo)"
fi

STAGED="${INSTALL_DIR}/.${BIN_NAME}.tmp.$$"
cp "${TMP_DIR}/${BIN_NAME}" "$STAGED"
chmod 0755 "$STAGED"
mv -f "$STAGED" "$TARGET_BIN"

VERIFY_OUT="$("$TARGET_BIN" --version 2>/dev/null || true)"
[[ -n "$VERIFY_OUT" ]] || die "installed binary failed to execute: ${TARGET_BIN} --version"

log "installed: ${VERIFY_OUT} -> ${TARGET_BIN}"
ensure_in_path_hint "$INSTALL_DIR"
