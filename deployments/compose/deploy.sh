#!/usr/bin/env bash
# Deploys an image tag of the server: pulls it, runs the migrations, then
# restarts the stack on it. Run from this directory: ./deploy.sh v1.2.3
set -euo pipefail

tag="${1:?usage: deploy.sh <image tag>}"
cd "$(dirname "$0")"

if [ ! -f .env ]; then
	echo ".env is missing: copy env.dist to .env and fill it in" >&2
	exit 1
fi

# Record the tag in .env, so a plain `docker compose up -d` keeps it.
if grep -q '^IMAGE_TAG=' .env; then
	sed -i "s|^IMAGE_TAG=.*|IMAGE_TAG=${tag}|" .env
else
	echo "IMAGE_TAG=${tag}" >> .env
fi

docker compose pull
docker compose run --rm migrate
docker compose up -d --remove-orphans
docker image prune -f >/dev/null
docker compose ps
