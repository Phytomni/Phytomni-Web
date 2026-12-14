#!/usr/bin/env bash
set -euo pipefail

# Allocate an empty, private run. Never reset a previous capture or its review.
for variable in PHYTOMNI_VISUAL_EVIDENCE_DIR PHYTOMNI_VISUAL_OUTPUT_DIR; do
    if [[ -v "$variable" ]]; then
        echo "Unset $variable: capture destinations are repository-owned." >&2
        exit 1
    fi
done
if [[ $# != 1 || ! $1 =~ ^[a-z0-9-]+(/[a-z0-9-]+)*$ ]]; then
    echo 'Expected a relative capture name (lowercase letters, digits, hyphens).' >&2
    exit 1
fi

umask 077
dir="$(cd "$(dirname "${BASH_SOURCE[0]}")/../../../.." && pwd -P)"
IFS=/ read -r -a parts <<<".codex/evidence/frontend-v2/$1"
for part in "${parts[@]}"; do
    dir="$dir/$part"
    if [[ -L "$dir" ]]; then
        echo "Refusing symlink in evidence path: $dir" >&2
        exit 1
    fi
    mkdir -p -- "$dir"
done
run="$(mktemp -d -- "$dir/run-XXXXXXXX")"
printf 'Evidence directory: %s\n' "$run" >&2
printf '%s\n' "$run"
