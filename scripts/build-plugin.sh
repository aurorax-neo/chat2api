#!/usr/bin/env bash
set -euo pipefail

ROOT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
PLUGIN_NAME="${1:-openai-compat}"
PLUGIN_SRC="${ROOT_DIR}/plugins/${PLUGIN_NAME}"
MANIFEST_FILE="${PLUGIN_SRC}/plugin.json"

if [[ ! -f "${MANIFEST_FILE}" ]]; then
  echo "error: manifest not found at ${MANIFEST_FILE}" >&2
  exit 1
fi

TARGET_GOOS="${GOOS:-$(go env GOOS)}"
TARGET_GOARCH="${GOARCH:-$(go env GOARCH)}"
OUT_DIR="${OUT_DIR:-${ROOT_DIR}/dist/plugins}"

PLUGIN_ID="$(python3 -c 'import json,sys; print(json.load(open(sys.argv[1]))["id"])' "${MANIFEST_FILE}")"
PLUGIN_VER="$(python3 -c 'import json,sys; print(json.load(open(sys.argv[1]))["version"])' "${MANIFEST_FILE}")"
ENTRYPOINT="$(python3 -c 'import json,sys; print(json.load(open(sys.argv[1])).get("entrypoint") or sys.argv[2])' "${MANIFEST_FILE}" "${PLUGIN_ID}")"

BIN_NAME="${ENTRYPOINT}"
if [[ "${TARGET_GOOS}" == "windows" && "${BIN_NAME}" != *.exe ]]; then
  BIN_NAME="${BIN_NAME}.exe"
fi

STAGE_DIR="$(mktemp -d)"
trap 'rm -rf "${STAGE_DIR}"' EXIT

mkdir -p "${OUT_DIR}"
mkdir -p "$(dirname "${STAGE_DIR}/${BIN_NAME}")"

echo "==> Building plugin ${PLUGIN_ID} v${PLUGIN_VER} for ${TARGET_GOOS}/${TARGET_GOARCH}..."
(
  cd "${ROOT_DIR}"
  CGO_ENABLED=0 GOOS="${TARGET_GOOS}" GOARCH="${TARGET_GOARCH}" \
    go build -trimpath -ldflags="-s -w" -o "${STAGE_DIR}/${BIN_NAME}" "./plugins/${PLUGIN_NAME}"
)
chmod 0755 "${STAGE_DIR}/${BIN_NAME}"
cp "${MANIFEST_FILE}" "${STAGE_DIR}/plugin.json"

ZIP_NAME="${PLUGIN_ID}_${PLUGIN_VER}_${TARGET_GOOS}_${TARGET_GOARCH}.zip"
ZIP_PATH="${OUT_DIR}/${ZIP_NAME}"
rm -f "${ZIP_PATH}"

(
  cd "${STAGE_DIR}"
  zip -qr "${ZIP_PATH}" plugin.json "${BIN_NAME}"
)

if command -v shasum >/dev/null 2>&1; then
  SHA_HEX="$(shasum -a 256 "${ZIP_PATH}" | awk '{print $1}')"
else
  SHA_HEX="$(sha256sum "${ZIP_PATH}" | awk '{print $1}')"
fi

CHECKSUM_FILE="${OUT_DIR}/checksums.txt"
touch "${CHECKSUM_FILE}"
grep -v "  ${ZIP_NAME}$" "${CHECKSUM_FILE}" > "${CHECKSUM_FILE}.tmp" || true
printf "%s  %s\n" "${SHA_HEX}" "${ZIP_NAME}" >> "${CHECKSUM_FILE}.tmp"
mv "${CHECKSUM_FILE}.tmp" "${CHECKSUM_FILE}"

echo "==> Packaged: ${ZIP_PATH}"
echo "==> SHA256:   ${SHA_HEX}"
