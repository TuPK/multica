#!/bin/sh
# Git pre-push hook for an SDLC squad's repository (W5.a of harness-optimization-plan).
# Refuses any push that would change refs/heads/main (or delete it) unless SDLC_ROLE is set. The QA landing step
# (SDLC_ROLE=qa) may move main with any change. The DevOps release record (SDLC_ROLE=devops) may move it only when
# every file the push changes is a docs/sdlc/release-*.md. Installed by install-guard.sh. A developer's
# `git push --no-verify` skips this hook, so the remote must refuse the same push too (W5.b).
#
# git runs this with the remote name and URL as arguments and one line per ref on stdin:
#   <local ref> <local sha> <remote ref> <remote sha>

remote="$1"
zero=0000000000000000000000000000000000000000
while read -r local_ref local_sha remote_ref remote_sha; do
  [ "$remote_ref" = "refs/heads/main" ] || continue
  if [ "$SDLC_ROLE" = "qa" ]; then
    continue
  fi
  if [ "$SDLC_ROLE" = "devops" ] && [ "$local_sha" != "$zero" ] && [ "$remote_sha" != "$zero" ]; then
    outside=$(git diff --name-only "$remote_sha" "$local_sha" | grep -v -E '^docs/sdlc/release-[^/]+\.md$')
    if [ -z "$outside" ]; then
      continue
    fi
    echo "guard: SDLC_ROLE=devops may push to refs/heads/main only docs/sdlc/release-*.md. Outside it: $outside" >&2
    exit 1
  fi
  echo "guard: push to refs/heads/main refused for remote $remote. Only the QA landing step may move main (SDLC_ROLE=qa); the DevOps release record may too, for docs/sdlc/release-*.md (SDLC_ROLE=devops)." >&2
  echo "guard: push your branch instead: git push origin HEAD:<branch>" >&2
  exit 1
done
exit 0
