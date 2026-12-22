#!/usr/bin/env bash
# Chooses what the staging image workflow builds, and writes it to
# GITHUB_OUTPUT: the commit (COMMIT, or the tip of next when it's empty), its
# image tag (staging-<first 7 characters>), its version (git describe: the
# last release, the commits since, the commit) and whether every image of it
# exists already. Fails for a commit that isn't on next.
#
# usage: staging-commit.sh <image>...   (owner/name, on ghcr.io)
# needs: a checkout with the whole history and the tags
set -euo pipefail

commit=${COMMIT:-}
if [ -z "$commit" ]; then
	commit=$(git rev-parse origin/next)
elif ! [[ $commit =~ ^[0-9a-f]{7,40}$ ]]; then
	echo "commit must be a commit's SHA (7 to 40 hexadecimal characters)" >&2
	exit 1
elif ! commit=$(git rev-parse -q --verify "${commit}^{commit}"); then
	echo "commit ${COMMIT} doesn't exist" >&2
	exit 1
fi
if ! git merge-base --is-ancestor "$commit" origin/next; then
	echo "commit ${commit} is not on next" >&2
	exit 1
fi

tag=staging-${commit:0:7}
exists=true
for image in "$@"; do
	rc=0
	"$(dirname "$0")/image-exists.sh" "${image}:${tag}" || rc=$?
	case $rc in
	0) echo "ghcr.io/${image}:${tag} exists" ;;
	1)
		echo "ghcr.io/${image}:${tag} is missing"
		exists=false
		;;
	*) exit 1 ;;
	esac
done
{
	echo "commit=${commit}"
	echo "tag=${tag}"
	echo "version=$(git describe --tags --match 'v[0-9]*' "$commit")"
	echo "exists=${exists}"
} | tee -a "$GITHUB_OUTPUT"
