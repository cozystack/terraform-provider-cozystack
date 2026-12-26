#!/usr/bin/env bash
# Download the ApplicationDefinition of every Kind that has an override file,
# at the Cozystack tag of the API module go.mod requires.
set -euo pipefail

cd "$(dirname "$0")/.."

version="$(go list -m -f '{{.Version}}' github.com/cozystack/cozystack/api/apps/v1alpha1)"
dir="tools/schemagen/definitions/${version}"

mkdir -p "${dir}"

for overrides in tools/schemagen/overrides/*.yaml; do
  definition="$(sed -n 's/^definition: *//p' "${overrides}")"
  # The cozyplane variant of a Kind is in the same package as the default one.
  name="${definition%.yaml}"
  name="${name%-cozyplane}"

  url="https://raw.githubusercontent.com/cozystack/cozystack/${version}/packages/system/${name}-rd/cozyrds/${definition}"

  curl --fail --silent --show-error --location --output "${dir}/${definition}" "${url}" || {
    echo "${overrides}: cannot download ${url}" >&2
    exit 1
  }
done

echo "definitions for ${version} in ${dir}"
