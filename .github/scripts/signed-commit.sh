#!/usr/bin/env bash
# Commits files already changed in the working tree onto BRANCH through
# GitHub's API (createCommitOnBranch), so that GitHub signs the commit and it
# passes the "signed commits" rule of main. The commit's parent is the
# checked out HEAD, which must be the branch's current head: if main moved
# meanwhile, GitHub refuses the commit and the job fails (run it again).
#
# usage: signed-commit.sh <branch> <message> <file>...
# needs: GH_TOKEN (the release bot's token), GITHUB_REPOSITORY, jq
# prints: the new commit's SHA
set -euo pipefail

branch=$1
message=$2
shift 2

head=$(git rev-parse HEAD)
# The contents go through files, never the command line: a file of the
# commit (pkg/api's OpenAPI document) is past the 128 KiB a single argument
# may take.
tmp=$(mktemp -d)
trap 'rm -rf "$tmp"' EXIT
for f in "$@"; do
	base64 -w0 "$f" > "$tmp/contents"
	jq -n --arg path "$f" --rawfile contents "$tmp/contents" '{path: $path, contents: $contents}'
done | jq -s . > "$tmp/additions.json"

jq -n \
	--arg repo "$GITHUB_REPOSITORY" --arg branch "$branch" --arg message "$message" \
	--arg head "$head" --slurpfile additions "$tmp/additions.json" \
	'{
		query: "mutation($input: CreateCommitOnBranchInput!) { createCommitOnBranch(input: $input) { commit { oid } } }",
		variables: { input: {
			branch: { repositoryNameWithOwner: $repo, branchName: $branch },
			message: { headline: $message },
			expectedHeadOid: $head,
			fileChanges: { additions: $additions[0] }
		} }
	}' | gh api graphql --input - --jq '.data.createCommitOnBranch.commit.oid'
