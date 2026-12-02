#!/usr/bin/env bash
# Upload signed assets to an already-published GitHub release and add/replace
# their lines in the release's checksums.txt.
#
# Used by the post-release signing jobs (sign-windows, sign-macos). Those jobs
# share a concurrency group so two of them never read-modify-write
# checksums.txt at the same time.
set -euo pipefail

SCRIPT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
REPO_ROOT="$(cd "${SCRIPT_DIR}/../.." && pwd)"
DIST_DIR="${DIST_DIR:-${REPO_ROOT}/dist}"
CHECKSUMS_NAME="checksums.txt"

usage() {
  echo "Usage: $(basename "$0") <release-tag> <signed-file> [<signed-file>...]" >&2
  echo "Each file is uploaded under its basename." >&2
  exit 1
}

TAG="${1:-}"
[[ -n "${TAG}" && "$#" -ge 2 ]] || usage
shift

if ! command -v gh >/dev/null; then
  echo "gh is required to update the GitHub release" >&2
  exit 1
fi

mkdir -p "${DIST_DIR}"

names=()
for src in "$@"; do
  if [[ ! -f "${src}" ]]; then
    echo "Signed file not found: ${src}" >&2
    exit 1
  fi
  name="$(basename "${src}")"
  if [[ "$(realpath "${src}")" != "$(realpath -m "${DIST_DIR}/${name}")" ]]; then
    cp -f "${src}" "${DIST_DIR}/${name}"
  fi
  names+=("${name}")
done

checksums_path="${DIST_DIR}/${CHECKSUMS_NAME}"
checksums_backup="${DIST_DIR}/${CHECKSUMS_NAME}.orig"
if ! gh release download "${TAG}" --pattern "${CHECKSUMS_NAME}" --dir "${DIST_DIR}" --clobber; then
  echo "Failed to download ${CHECKSUMS_NAME} from release ${TAG}" >&2
  exit 1
fi
if [[ ! -f "${checksums_path}" ]]; then
  echo "${CHECKSUMS_NAME} not found after download from release ${TAG}" >&2
  exit 1
fi
cp -f "${checksums_path}" "${checksums_backup}"

update_checksum() {
  local file_name="${1}"
  local new_checksum
  new_checksum="$(cd "${DIST_DIR}" && sha256sum "${file_name}")"

  local tmp
  tmp="$(mktemp)"
  grep -vF " ${file_name}" "${checksums_path}" > "${tmp}" || true
  printf '%s\n' "${new_checksum}" >> "${tmp}"
  mv "${tmp}" "${checksums_path}"
}

upload_paths=()
for name in "${names[@]}"; do
  update_checksum "${name}"
  upload_paths+=("${DIST_DIR}/${name}")
done

# Upload binaries first so a failed checksums upload can restore the previous file.
# --clobber overwrites same-named assets (needed if the sign job is re-run).
gh release upload "${TAG}" "${upload_paths[@]}" --clobber

if ! gh release upload "${TAG}" "${checksums_path}" --clobber; then
  echo "Failed to upload updated ${CHECKSUMS_NAME}; restoring previous asset" >&2
  restore_dir="$(mktemp -d)"
  cp -f "${checksums_backup}" "${restore_dir}/${CHECKSUMS_NAME}"
  gh release upload "${TAG}" "${restore_dir}/${CHECKSUMS_NAME}" --clobber
  rm -rf "${restore_dir}"
  exit 1
fi

echo "Uploaded signed ${names[*]} to release ${TAG}"
