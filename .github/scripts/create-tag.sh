#!/usr/bin/env bash
# Creates the annotated release tag TAG on COMMIT through GitHub's API. Made
# with the release bot's token, the tag's push starts the publish workflow
# (a tag pushed with the workflow's own GITHUB_TOKEN would start nothing).
#
# usage: create-tag.sh <tag> <commit sha>
# needs: GH_TOKEN (the release bot's token), GITHUB_REPOSITORY
set -euo pipefail

tag=$1
commit=$2

object=$(gh api "repos/${GITHUB_REPOSITORY}/git/tags" \
	-f tag="$tag" -f message="$tag" -f object="$commit" -f type=commit --jq .sha)
gh api "repos/${GITHUB_REPOSITORY}/git/refs" -f ref="refs/tags/${tag}" -f sha="$object" >/dev/null
echo "tagged ${commit} as ${tag}"
