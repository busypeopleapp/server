#!/usr/bin/env bash
# Deploys an image tag of the server, and one of the web app when given (the
# current one stays otherwise): pulls them, runs the migrations, then restarts
# the stack on them. Run from this directory: ./deploy.sh v1.2.3 v1.4.5
set -euo pipefail

tag="${1:?usage: deploy.sh <server tag> [<web tag>]}"
web_tag="${2:-}"
cd "$(dirname "$0")"

if [ ! -f .env ]; then
	echo ".env is missing: copy env.dist to .env and fill it in" >&2
	exit 1
fi

# Records a tag in .env, so a plain `docker compose up -d` keeps it.
record() {
	if grep -q "^$1=" .env; then
		sed -i "s|^$1=.*|$1=$2|" .env
	else
		echo "$1=$2" >> .env
	fi
}
if [ -z "$web_tag" ] && ! grep -E '^WEB_TAG=.' .env | grep -qv '=CHANGE$'; then
	echo "no web app deployed yet: give its tag too, ./deploy.sh <server tag> <web tag>" >&2
	exit 1
fi
record IMAGE_TAG "$tag"
if [ -n "$web_tag" ]; then
	record WEB_TAG "$web_tag"
fi

docker compose pull
docker compose run --rm migrate
docker compose up -d --remove-orphans
docker image prune -f >/dev/null
docker compose ps
