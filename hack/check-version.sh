#!/usr/bin/env bash
set -eu

# SemVer without build metadata (+ is invalid in Docker tags).
number='(0|[1-9][0-9]*)'
identifier="($number|[0-9A-Za-z-]*[A-Za-z-][0-9A-Za-z-]*)"
pattern="^$number[.]$number[.]$number(-$identifier([.]$identifier)*)?$"
if [[ ! ${1:-} =~ $pattern || ${#1} -gt 128 ]]; then
  echo 'Expected a version like 0.8.0 or 0.8.0-rc.1' >&2
  exit 1
fi
