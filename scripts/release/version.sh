#!/usr/bin/env bash
# Print the Delegora release version of a git commit: 1.YYMMDD.M.
#
# YYMMDD is the UTC date of the commit and M is the number of minutes since
# midnight UTC (no leading zeros). The version has three numeric parts, the
# form the daemon's auto-update parser requires, and it increases with each
# commit. The CLI, the desktop app and downloads/version.json all use it.
#
# Usage:
#   scripts/release/version.sh [ref]    (default: HEAD)
set -euo pipefail

ref="${1:-HEAD}"

# format-local with TZ=UTC gives the committer's wall clock in UTC as yymmddHHMM.
stamp="$(TZ=UTC git log -1 --format=%cd --date=format-local:%y%m%d%H%M "$ref")"
day="${stamp:0:6}"
hour="${stamp:6:2}"
minute="${stamp:8:2}"

echo "1.${day}.$(( 10#$hour * 60 + 10#$minute ))"
