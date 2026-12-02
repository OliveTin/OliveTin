#!/usr/bin/env bash
# Post-release: sign and notarize the darwin binaries inside the unsigned
# OliveTin-darwin-*.tar.gz archives, repack them, check the designated
# requirement, then upload them (and their checksums) to the GitHub release.
#
# Runs in the sign-macos job after GoReleaser has already published the
# release, so an Apple-side problem (expired agreement, notary outage,
# revoked cert) leaves the release out but missing its macOS assets instead
# of failing it. Re-run the job once fixed.
#
# Usage: sign-and-publish.sh <release-tag> <unsigned-archive-dir>
set -euo pipefail

SCRIPT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
REPO_ROOT="$(cd "${SCRIPT_DIR}/../.." && pwd)"
QUILL_VERSION="${QUILL_VERSION:-v0.7.1}"
export QUILL_VERSION

TAG="${1:-}"
UNSIGNED_DIR="${2:-}"
if [[ -z "${TAG}" || -z "${UNSIGNED_DIR}" ]]; then
  echo "Usage: $(basename "$0") <release-tag> <unsigned-archive-dir>" >&2
  exit 1
fi

missing=0
for name in MACOS_SIGN_P12 MACOS_SIGN_PASSWORD MACOS_NOTARY_KEY MACOS_NOTARY_KEY_ID MACOS_NOTARY_ISSUER_ID; do
  if [[ -z "${!name:-}" ]]; then
    echo "Missing required macOS signing secret: ${name}" >&2
    missing=1
  fi
done
if [[ "${missing}" -ne 0 ]]; then
  echo "macOS signing secrets are required to upload signed macOS assets. See docs/modules/dev/pages/signing.adoc." >&2
  exit 1
fi

"${SCRIPT_DIR}/verify-macos-sign-p12.sh"

if ! command -v quill >/dev/null 2>&1; then
  echo "Installing quill ${QUILL_VERSION}..."
  go install "github.com/anchore/quill/cmd/quill@${QUILL_VERSION}"
  export PATH="$(go env GOPATH)/bin:${PATH}"
fi

shopt -s nullglob
archives=("${UNSIGNED_DIR}"/OliveTin-darwin-*.tar.gz)
if [[ "${#archives[@]}" -eq 0 ]]; then
  echo "No OliveTin-darwin-*.tar.gz archives found under ${UNSIGNED_DIR}." >&2
  exit 1
fi

workdir="$(mktemp -d)"
trap 'rm -rf "${workdir}"' EXIT
signed_dir="${workdir}/signed"
mkdir -p "${signed_dir}"

# Secrets can carry trailing newlines; quill wants clean base64 or a path.
p12_path="${workdir}/sign.p12"
key_path="${workdir}/notary.p8"
printf '%s' "${MACOS_SIGN_P12}" | tr -d '\n\r' | base64 -d >"${p12_path}"
printf '%s' "${MACOS_NOTARY_KEY}" | tr -d '\n\r' | base64 -d >"${key_path}"

for archive in "${archives[@]}"; do
  name="$(basename "${archive}" .tar.gz)"
  extract_dir="${workdir}/${name}"
  mkdir -p "${extract_dir}"
  tar -xzf "${archive}" -C "${extract_dir}"

  # GoReleaser wraps archives in a directory named after the archive.
  binary="${extract_dir}/${name}/OliveTin"
  if [[ ! -f "${binary}" ]] || ! file "${binary}" | grep -qi 'Mach-O'; then
    echo "Mach-O binary not found at ${name}/OliveTin inside ${archive}." >&2
    exit 1
  fi

  echo "Signing and notarizing ${name}/OliveTin..."
  QUILL_SIGN_PASSWORD="${MACOS_SIGN_PASSWORD}" \
    quill sign-and-notarize "${binary}" \
      --p12 "${p12_path}" \
      --notary-issuer "${MACOS_NOTARY_ISSUER_ID}" \
      --notary-key-id "${MACOS_NOTARY_KEY_ID}" \
      --notary-key "${key_path}"

  tar --sort=name --owner=0 --group=0 --numeric-owner \
    -czf "${signed_dir}/${name}.tar.gz" -C "${extract_dir}" "${name}"
done

"${SCRIPT_DIR}/verify-signed-darwin.sh" "${signed_dir}"

"${REPO_ROOT}/var/release/publish-signed-assets.sh" "${TAG}" "${signed_dir}"/OliveTin-darwin-*.tar.gz
