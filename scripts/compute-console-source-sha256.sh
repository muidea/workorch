#!/usr/bin/env bash
set -euo pipefail

repo_root="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
cd "$repo_root"

# Deterministic content hash over all Web console build inputs (no mtime dependence).
{
  find web/workorch-console/src -type f | LC_ALL=C sort
  for file in \
    web/workorch-console/index.html \
    web/workorch-console/package.json \
    web/workorch-console/package-lock.json \
    web/workorch-console/tsconfig.json \
    web/workorch-console/tsconfig.app.json \
    web/workorch-console/tsconfig.node.json \
    web/workorch-console/vite.config.ts \
    web/workorch-console/vite-env.d.ts; do
    [[ -f "$file" ]] && printf '%s\n' "$file"
  done
} | LC_ALL=C sort -u | while IFS= read -r path; do
  sha256sum "$path"
done | sha256sum | awk '{print $1}'
