#!/bin/bash
# Resolve the whole ARM64 dependency graph against an empty target.
set -euo pipefail
out=${1:?missing package directory}
mkdir -p "$out/partial"
: >"$out/status"
opts=(-o APT::Architecture=arm64 -o APT::Architectures::=arm64
      -o "Dir::State::status=$out/status" -o "Dir::Cache::archives=$out"
      -o Acquire::Retries=3 -o Acquire::Languages=none)
apt-get "${opts[@]}" update --error-on=any
mapfile -t packages <image/packages
apt-get "${opts[@]}" --download-only --no-install-recommends -y install "${packages[@]}"
