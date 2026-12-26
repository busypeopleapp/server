#!/usr/bin/env bash
# Deletes the old images of next (staging-<first 7 characters of a commit>,
# made by the Staging image workflow) from GitHub's registry: in each package,
# all but the KEEP newest, with the image of each platform (the same tag, then
# -amd64 or -arm64). By default it only lists them: DELETE=true deletes.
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
	# Only versions whose every tag is an image of next, or one platform of it.
	# Grouped by commit, the newest first: "<rank> <id> <tags> <created>".
	images=$(jq -r '
		[.[] | {id, created_at, tags: .metadata.container.tags}
		 | select((.tags | length) > 0 and all(.tags[]; test("^staging-[0-9a-f]{7}(-(amd64|arm64))?$")))
		 | .commit = .tags[0][0:15]]
		| group_by(.commit) | sort_by(map(.created_at) | max) | reverse
		| to_entries[] | .key as $rank | .value | sort_by(.tags[0])[]
		| "\($rank) \(.id) \(.tags | join(",")) \(.created_at)"' <<<"$versions")
	old=$(awk -v keep="$keep" '$1 != "" && $1 >= keep' <<<"$images" | cut -d' ' -f2-)
	echo "${package}: $(cut -d' ' -f1 <<<"$images" | sort -u | grep -c . || true) images of next, $(cut -d' ' -f2 <<<"$old" | cut -c1-15 | sort -u | grep -c . || true) to delete"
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
