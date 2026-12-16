#!/usr/bin/env bash
# Shared Go and Terraform environment hardening for monorepo worktrees and Darwin Seatbelt.
# Safe to source from Bash 3.2+ scripts and Makefile subshells.

export GOWORK="${GOWORK:-off}"
export CHECKPOINT_DISABLE="${CHECKPOINT_DISABLE:-1}"

_sc_is_writable_dir() {
  local dir="$1"
  [ -n "$dir" ] || return 1
  if [ ! -d "$dir" ]; then
    mkdir -p "$dir" 2>/dev/null || return 1
  fi
  local probe="${dir}/.sc-write-probe.$$"
  if (umask 077 && : > "$probe") 2>/dev/null; then
    rm -f "$probe" 2>/dev/null || true
    return 0
  fi
  return 1
}

_sc_configure_go_env() {
  local base_tmp="${TMPDIR:-/tmp}"
  base_tmp="${base_tmp%/}"
  local uid_suffix
  uid_suffix="$(id -u)"

  local current_gocache="${GOCACHE:-}"
  if [ -z "$current_gocache" ]; then
    current_gocache="$(go env GOCACHE 2>/dev/null || true)"
  fi
  if ! _sc_is_writable_dir "$current_gocache"; then
    local fallback_gocache="${base_tmp}/supercargo-tf-gocache-${uid_suffix}"
    mkdir -p "$fallback_gocache" 2>/dev/null || true
    chmod 0700 "$fallback_gocache" 2>/dev/null || true
    export GOCACHE="$fallback_gocache"
  else
    export GOCACHE="$current_gocache"
  fi

  local current_gotmpdir="${GOTMPDIR:-}"
  if [ -z "$current_gotmpdir" ]; then
    current_gotmpdir="$(go env GOTMPDIR 2>/dev/null || true)"
  fi
  if [ -z "$current_gotmpdir" ]; then
    current_gotmpdir="$base_tmp"
  fi
  if ! _sc_is_writable_dir "$current_gotmpdir"; then
    local fallback_gotmp="${base_tmp}/supercargo-tf-gotmp-${uid_suffix}"
    mkdir -p "$fallback_gotmp" 2>/dev/null || true
    chmod 0700 "$fallback_gotmp" 2>/dev/null || true
    export GOTMPDIR="$fallback_gotmp"
  else
    export GOTMPDIR="$current_gotmpdir"
  fi
}

redact_secrets() {
  if [ "$#" -gt 0 ]; then
    printf '%s\n' "$*" | sed -E \
      -e "s/[Bb][Ee][Aa][Rr][Ee][Rr][[:space:]]+[^[:space:]\"']+/Bearer [REDACTED]/g" \
      -e 's/ghp_[A-Za-z0-9_]+/[REDACTED]/g' \
      -e 's/github_pat_[A-Za-z0-9_]+/[REDACTED]/g'
  else
    sed -E \
      -e "s/[Bb][Ee][Aa][Rr][Ee][Rr][[:space:]]+[^[:space:]\"']+/Bearer [REDACTED]/g" \
      -e 's/ghp_[A-Za-z0-9_]+/[REDACTED]/g' \
      -e 's/github_pat_[A-Za-z0-9_]+/[REDACTED]/g'
  fi
}

_sc_configure_go_env
