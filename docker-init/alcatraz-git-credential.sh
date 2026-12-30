#!/bin/bash
# git credential helper: hands git the repo token from the ENVIRONMENT at
# push/fetch time, so it is never written to ~/.gitconfig (a persisted
# volume) or into a remote URL (printed by `git remote -v`).
#
# Wired per host by alcatraz-init:
#   credential.https://github.com.helper        -> ALCATRAZ_GIT_TOKEN_GITHUB
#   credential.https://<ALCATRAZ_GITLAB_HOST>.helper -> ALCATRAZ_GIT_TOKEN_GITLAB
# Only answers `get`; `store`/`erase` are ignored (nothing is ever persisted).
[ "${1:-}" = "get" ] || exit 0

host=""
while IFS= read -r line && [ -n "$line" ]; do
    case "$line" in
        host=*) host="${line#host=}" ;;
    esac
done

gitlab="${ALCATRAZ_GITLAB_HOST:-gitlab.com}"
case "$host" in
    github.com)
        [ -n "${ALCATRAZ_GIT_TOKEN_GITHUB:-}" ] || exit 0
        printf 'username=x-access-token\npassword=%s\n' "$ALCATRAZ_GIT_TOKEN_GITHUB" ;;
    "$gitlab")
        [ -n "${ALCATRAZ_GIT_TOKEN_GITLAB:-}" ] || exit 0
        printf 'username=oauth2\npassword=%s\n' "$ALCATRAZ_GIT_TOKEN_GITLAB" ;;
esac
exit 0
