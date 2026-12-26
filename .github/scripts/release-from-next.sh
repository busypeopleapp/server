#!/usr/bin/env bash
# Builds the image of a release for one platform, <image>:<COMMIT>, from the one the Staging
# image workflow built of the same code, when there is one: only the version
# is set, everything else is what was tried. Exits 3, having built nothing,
# when there is none: the caller then builds the image as usual.
#
# The same code: an image of the released commit, or of an earlier one when
# all the commits since only changed the files the release workflow writes
# (release_files below): none of them ends up in an image, as no command
# imports pkg/api or pkg/e2ee.
#
# Image tags prove nothing: anyone who may push images can move one. The image
# is taken by its digest, from the artifact (image-<name>-<commit>) of the run
# that built it, and that run must be a successful one of this repository's
# Staging image workflow, started by hand on next, at a commit that is part of
# the release. That workflow only builds commits of next.
#
# usage: release-from-next.sh <image> <name>   (ghcr.io/owner/name, server, sfu or turn)
# needs: ARCH (amd64 or arm64), COMMIT, VERSION, GITHUB_REPOSITORY; a checkout of COMMIT with its
# whole history; gh with GH_TOKEN (actions: read); jq; docker
set -euo pipefail

image=$1
name=$2
: "${ARCH:?}" "${COMMIT:?}" "${VERSION:?}" "${GITHUB_REPOSITORY:?}"
release_files=(CHANGELOG.md pkg/api/version.go pkg/api/openapi.yaml pkg/api/openapi.json pkg/e2ee/version.go)

# Prints the digest of the image built from commit $1, if a run to trust did.
built_digest() {
	local runs run head dir digest
	runs=$(gh api "repos/${GITHUB_REPOSITORY}/actions/artifacts?name=image-${name}-$1&per_page=100" \
		--jq '.artifacts[] | select(.expired | not) | .workflow_run.id') || return 0
	for run in $runs; do
		head=$(gh api "repos/${GITHUB_REPOSITORY}/actions/runs/${run}" | jq -r --arg repo "$GITHUB_REPOSITORY" '
			select(.path == ".github/workflows/staging.yml" and .event == "workflow_dispatch"
				and .head_branch == "next" and .conclusion == "success"
				and .head_repository.full_name == $repo) | .head_sha') || continue
		# head_branch may also be the name of a tag: the commit tells.
		if [ -z "$head" ] || ! git merge-base --is-ancestor "$head" "$COMMIT" 2>/dev/null; then
			echo "run ${run} isn't one to trust: not used" >&2
			continue
		fi
		dir=$(mktemp -d)
		gh run download "$run" --repo "$GITHUB_REPOSITORY" --name "image-${name}-$1" --dir "$dir" >&2 || continue
		digest=$(cat "$dir/digest") || continue
		if [[ $digest =~ ^sha256:[0-9a-f]{64}$ ]]; then
			echo "built by run ${run}" >&2
			echo "$digest"
			return 0
		fi
	done
}

from=''
for commit in $(git rev-list --first-parent --max-count=20 "$COMMIT"); do
	changed=$(git diff --name-only --no-renames "$commit" "$COMMIT")
	for file in "${release_files[@]}"; do
		changed=$(grep -vxF -- "$file" <<<"$changed" || true)
	done
	[ -z "$changed" ] || break
	digest=$(built_digest "$commit")
	# An image of next may lack this platform (built before arm64 was).
	if [ -n "$digest" ] && docker pull --quiet --platform "linux/${ARCH}" "${image}@${digest}" >/dev/null &&
		[ "$(docker image inspect --format '{{.Architecture}}' "${image}@${digest}")" = "$ARCH" ]; then
		from=${image}@${digest}
		break
	fi
done
if [ -z "$from" ]; then
	echo "no image of next has the code of ${COMMIT} for ${ARCH}: building it"
	exit 3
fi
echo "using ${from}, built from ${commit}"

docker build --platform "linux/${ARCH}" --provenance=false --tag "${image}:${COMMIT}" \
	--build-arg FROM="$from" --build-arg VERSION="$VERSION" --build-arg REVISION="$COMMIT" - <deployments/Dockerfile.release
