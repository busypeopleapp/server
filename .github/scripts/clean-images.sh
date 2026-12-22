#!/usr/bin/env bash
# Deletes the old images of next (staging-<first 7 characters of a commit>,
# made by the Staging image workflow) from GitHub's registry: in each package,
# all but the KEEP newest. By default it only lists them: DELETE=true deletes.
#
# Never touched: a version with any other tag (v1.2.3, latest, a commit) and
# one without a tag. Everything is listed before the first deletion. A deleted
# version can be restored for 30 days (the package's settings), and the
# Staging image workflow can build it again.
#
# usage: clean-images.sh <package>...
# needs: gh, jq; GH_TOKEN, which may delete versions of the packages
set -euo pipefail

owner=busypeopleapp
keep=${KEEP:-20}
[[ $keep =~ ^[1-9][0-9]*$ ]] || {
	echo "KEEP must be a number from 1, not \"$keep\"" >&2
	exit 1
}

plan=''
for package in "$@"; do
	versions=$(gh api --paginate "orgs/${owner}/packages/container/${package//\//%2F}/versions?per_page=100" --jq '.[]' | jq -s .) || {
		echo "${package}: its versions can't be listed" >&2
		exit 1
	}
	# Only versions whose every tag is an image of next, newest first.
	images=$(jq -r '
		[.[] | {id, created_at, tags: .metadata.container.tags}
		 | select((.tags | length) > 0 and all(.tags[]; test("^staging-[0-9a-f]{7}$")))]
		| sort_by(.created_at) | reverse[]
		| "\(.id) \(.tags | join(",")) \(.created_at)"' <<<"$versions")
	old=$(tail -n "+$((keep + 1))" <<<"$images")
	echo "${package}: $(grep -c . <<<"$images" || true) images of next, $(grep -c . <<<"$old" || true) to delete"
	while read -r id tags created; do
		[ -n "$id" ] || continue
		echo "  ${tags} (${created})"
		plan+="${package} ${id} ${tags}"$'\n'
	done <<<"$old"
done

if [ "${DELETE:-false}" != true ]; then
	echo "Only listed: nothing was deleted"
	exit 0
fi
failed=0
while read -r package id tags; do
	[ -n "$id" ] || continue
	if gh api -X DELETE "orgs/${owner}/packages/container/${package//\//%2F}/versions/${id}" >/dev/null; then
		echo "deleted ${package}:${tags}"
	else
		echo "${package}:${tags} could not be deleted" >&2
		failed=1
	fi
done <<<"$plan"
exit "$failed"
