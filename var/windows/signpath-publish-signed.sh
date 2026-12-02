#!/usr/bin/env bash
set -euo pipefail

SCRIPT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
REPO_ROOT="$(cd "${SCRIPT_DIR}/../.." && pwd)"
DIST_DIR="${DIST_DIR:-${REPO_ROOT}/dist}"
ARCH="${ARCH:-amd64}"
ZIP_NAME="OliveTin-windows-${ARCH}.zip"
MSI_NAME="OliveTin-windows-${ARCH}.msi"

usage() {
  echo "Usage: $(basename "$0") <release-tag> <signed-zip-path> <signed-msi-path>" >&2
  exit 1
}

TAG="${1:-}"
SIGNED_ZIP="${2:-}"
SIGNED_MSI="${3:-}"

if [[ -z "${TAG}" || -z "${SIGNED_ZIP}" || -z "${SIGNED_MSI}" ]]; then
  usage
fi

for f in "${SIGNED_ZIP}" "${SIGNED_MSI}"; do
  if [[ ! -f "${f}" ]]; then
    echo "Signed file not found: ${f}" >&2
    exit 1
  fi
done

# SignPath output names are not guaranteed; publish under the canonical names.
mkdir -p "${DIST_DIR}"
cp -f "${SIGNED_ZIP}" "${DIST_DIR}/${ZIP_NAME}"
cp -f "${SIGNED_MSI}" "${DIST_DIR}/${MSI_NAME}"

DIST_DIR="${DIST_DIR}" "${REPO_ROOT}/var/release/publish-signed-assets.sh" "${TAG}" \
  "${DIST_DIR}/${ZIP_NAME}" \
  "${DIST_DIR}/${MSI_NAME}"
