#!/usr/bin/env bash
# Checks how this repository depends on BusyPeople's other repositories: only
# through published versions, that anyone can install again. The same file is
# in each of them.
#
#   check-dependencies.sh next      a pull request into next (or a feature
#                                   branch): releases, and versions of an
#                                   unreleased commit of next:
#                                     Go    v1.2.4-0.20261222075735-e94dc9257bb7
#                                     npm   1.2.4-staging.ge94dc92
#   check-dependencies.sh release   main and releases: releases only (v1.2.3
#                                   in Go, 1.2.3 with npm); the server's
#                                   pkg/saasclient, never tagged, stays at
#                                   a commit
#
# Always refused, for our packages: ranges, tags like latest, and file:,
# link:, git and URL dependencies. In go.mod and go.work, also a replace of
# one of our modules by something else, and of any module by a folder outside
# the repository. A package or module of this repository itself is used from
# its folder: workspace: (required, with npm) or a replace.
#
# With CHECK_COMMITS=true (it reads GitHub's API: GH_TOKEN), a Go version of a
# commit must also be on the next branch of the server.
#
# needs: git, jq; reads the tracked files only
set -euo pipefail

mode=${1:-}
case $mode in
next | release) ;;
*)
	echo "usage: check-dependencies.sh next|release" >&2
	exit 2
	;;
esac
cd "$(git rev-parse --show-toplevel)"
root=$(pwd -P)

bad=0
refuse() {
	echo "$1" >&2
	bad=1
}
matches() { [[ $1 =~ ^($2)$ ]]; }

n='(0|[1-9][0-9]*)'
release="$n\\.$n\\.$n"
# Go's three forms of a version made from a commit.
pseudo="v0\\.0\\.0-[0-9]{14}-[0-9a-f]{12}|v$release-0\\.[0-9]{14}-[0-9a-f]{12}|v$release-[0-9A-Za-z.-]+\\.0\\.[0-9]{14}-[0-9a-f]{12}"

# --- Go: our modules are busypeople.tech/... and github.com/busypeopleapp/...

mods=$(git ls-files -- 'go.mod' '**/go.mod')
own=$(for f in $mods; do awk '$1 == "module" { print $2; exit }' "$f"; done)

untagged=busypeople.tech/server/pkg/saasclient

is_ours() { case $1 in busypeople.tech/* | github.com/busypeopleapp/*) ;; *) return 1 ;; esac }
is_own() { [[ $'\n'$own$'\n' == *$'\n'"$1"$'\n'* ]]; }

# Prints the require and replace directives of a file, one a line, without
# their comments: "require <module> <version>" and
# "replace <module> <target> <version or ->".
directives() {
	awk '
		{ sub(/\r$/, ""); sub(/[ \t]*\/\/.*/, ""); gsub(/"/, "") }
		/^[ \t]*\)/ { block = ""; next }
		$2 == "(" { block = $1; next }
		NF == 0 { next }
		{
			if (block != "") { kind = block; first = 1 } else { kind = $1; first = 2 }
			if (kind == "require") print kind, $first, $(first + 1)
			if (kind == "replace") {
				for (i = first; i <= NF; i++) if ($i == "=>") break
				print kind, $first, $(i + 1), (i + 2 <= NF ? $(i + 2) : "-")
			}
		}' "$1"
}

on_next() {
	local commit=$1 status
	status=$(gh api "repos/busypeopleapp/server/compare/next...$commit" --jq .status) || return 1
	matches "$status" 'behind|identical'
}

for f in $mods $(git ls-files -- 'go.work' '**/go.work'); do
	while read -r kind module a _; do
		case $kind in
		require)
			is_ours "$module" || continue
			# Its version doesn't count: a replace of this repository gives it.
			! is_own "$module" || continue
			if matches "$a" "v$release"; then
				continue
			elif ! matches "$a" "$pseudo"; then
				refuse "$f: $module $a is not a release (v1.2.3)"
			elif [ "$mode" = release ] && [ "$module" != "$untagged" ]; then
				refuse "$f: $module $a is an unreleased commit: main and releases need a release (v1.2.3)"
			elif [ "${CHECK_COMMITS:-}" = true ]; then
				case $module in
				busypeople.tech/server | busypeople.tech/server/*)
					on_next "${a##*-}" || refuse "$f: $module $a is not a commit of the server's next branch (or GitHub didn't answer)"
					;;
				esac
			fi
			;;
		replace)
			case $a in
			. | .. | ./* | ../* | /*)
				target=$(cd "$(dirname "$f")" && cd "$a" 2>/dev/null && pwd -P) || target=''
				case $target in
				"$root" | "$root"/*)
					! is_ours "$module" || is_own "$module" ||
						refuse "$f: replaces $module by the folder $a: use a published version"
					;;
				*) refuse "$f: replaces $module by $a, outside this repository" ;;
				esac
				;;
			*) ! is_ours "$module" || refuse "$f: replaces $module by $a: use a published version" ;;
			esac
			;;
		esac
	done < <(directives "$f")
done

# --- npm: our packages are @busypeople/...

manifests=$(git ls-files -- 'package.json' '**/package.json')
own=$(for f in $manifests; do jq -r '.name // empty' "$f"; done)

npm_version() {
	local where=$1 name=$2 version=$3
	if is_own "$name"; then
		matches "$version" 'workspace:.+' || refuse "$where: $name is in this repository: use workspace:*, not $version"
	elif matches "$version" "$release"; then
		:
	elif matches "$version" "$release-staging\\.g[0-9a-f]{7}"; then
		[ "$mode" = next ] ||
			refuse "$where: $name $version is an unreleased commit: main and releases need a release (1.2.3)"
	else
		refuse "$where: $name $version is not an exact published version (1.2.3)"
	fi
}

for f in $manifests; do
	while IFS=$'\t' read -r name version; do
		npm_version "$f" "$name" "$version"
	done < <(jq -r '
		# An alias to one of our packages counts as that package.
		def ours: if (.value | type) != "string" then empty
			elif (.value | test("^npm:@busypeople/[^@]+@")) then
				(.value | capture("^npm:(?<key>@busypeople/[^@]+)@(?<value>.*)$"))
			elif (.key | startswith("@busypeople/")) then .
			else empty end;
		# Peer dependencies are ranges by nature: they install nothing here.
		[.dependencies, .devDependencies, .optionalDependencies,
			.overrides, .resolutions, .pnpm.overrides]
		| .[] | objects | to_entries[] | ours | [.key, .value] | @tsv' "$f")
done

# Overrides and catalogs of pnpm: any of our packages with a version there.
for f in $(git ls-files -- 'pnpm-workspace.yaml' '**/pnpm-workspace.yaml'); do
	while IFS=$'\t' read -r name version; do
		npm_version "$f" "$name" "$version"
	done < <(sed -nE "s/^[[:space:]]+[\"']?(@busypeople\\/[a-z0-9-]+)[\"']?:[[:space:]]*[\"']?([^\"'#[:space:]]+).*/\\1	\\2/p" "$f")
done

if [ "$bad" != 0 ]; then
	echo "Dependencies on our other repositories must be published versions (.github/scripts/check-dependencies.sh)." >&2
	exit 1
fi
echo "dependencies on our other repositories: fine for $mode"
