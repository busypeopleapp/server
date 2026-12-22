#!/usr/bin/env bash
# Tells whether a public image of ghcr.io exists, without any login:
# exits 0 when it does, 1 when it doesn't, 2 when ghcr.io can't tell.
#
# usage: image-exists.sh <owner/name>:<tag>
set -euo pipefail

name=${1%:*}
tag=${1##*:}

token=$(curl -fsS --retry 3 "https://ghcr.io/token?scope=repository:${name}:pull" | jq -r .token) || {
	echo "ghcr.io refuses to read ${name}" >&2
	exit 2
}
code=$(curl -sS --retry 3 -o /dev/null -w '%{http_code}' -H "Authorization: Bearer ${token}" \
	-H 'Accept: application/vnd.oci.image.index.v1+json' \
	-H 'Accept: application/vnd.oci.image.manifest.v1+json' \
	-H 'Accept: application/vnd.docker.distribution.manifest.list.v2+json' \
	-H 'Accept: application/vnd.docker.distribution.manifest.v2+json' \
	"https://ghcr.io/v2/${name}/manifests/${tag}") || exit 2
case $code in
200) exit 0 ;;
404) exit 1 ;;
*)
	echo "ghcr.io answers ${code} for ${name}:${tag}" >&2
	exit 2
	;;
esac
