# Docker Compose deployment

An example of running BusyPeople, the server and the web app, on one Linux host with Docker Compose, from the images the release pipelines build. Adapt it to your infrastructure.

| Piece       | Where                                                                                         |
|-------------|-----------------------------------------------------------------------------------------------|
| API server  | `server` container, from the release image, with the SFU of calls embedded                    |
| Web app     | `web` container, from its own release image                                                    |
| HTTPS       | `caddy` container, alone on ports 80 and 443: Let's Encrypt, proxying to both                 |
| PostgreSQL  | Installed on the host (apt), reached at `host.docker.internal`                                |
| Cache       | `valkey` container                                                                            |
| Broker      | `rabbitmq` container                                                                          |
| File bytes  | `rustfs` container ([RustFS](https://rustfs.com), S3), private: the server proxies every file |
| PDF exports | `gotenberg` container, private                                                                |
| Migrations  | `migrate`, a one-shot container of the same image (goose), run by each deploy                 |

The image has mermaid-cli, so document exports draw their Mermaid diagrams. Calls end when the server restarts (the SFU is embedded), and without a TURN server ([`cmd/turn`](../../cmd/turn/README.md), not in this stack), devices behind strict firewalls may not connect to calls.

```
browser ──https──▶ caddy ──▶ server :8000   api.example.com
                         └──▶ web :8080      example.com, admin.example.com, <workspace>.example.com
```

Caddy makes a certificate for each address the first time someone opens it, after asking the server whether the workspace exists. For many workspaces, or when port 80 is closed, use one wildcard certificate instead: it needs a Caddy built with your DNS provider's module (see [the web app's guide](https://github.com/busypeopleapp/web/blob/main/apps/web/DEPLOYMENT.md#the-front-proxy)).

## Files

| File            | Role                                                                                                                          |
|-----------------|-------------------------------------------------------------------------------------------------------------------------------|
| `compose.yaml`  | The stack                                                                                                                     |
| `Caddyfile`     | TLS and reverse proxy                                                                                                         |
| `env.dist`      | Template of the `.env` holding the configuration and secrets, only on the host                                                |
| `deploy.sh`     | Pulls the image tags, runs the migrations, restarts the stack                                                                 |
| `../Dockerfile` | The images, on Debian slim, as a non-root user: the server's (with goose and the migrations), the SFU's and the TURN server's |

## The images

A pushed release tag (`v1.2.3`) runs the `Publish` workflow (see [`.github/workflows/publish.yml`](../../.github/workflows/publish.yml)). It publishes three public images on GitHub's container registry, for amd64 and arm64 (Docker pulls the host's), all built from [`deployments/Dockerfile`](../Dockerfile), one target each:

| Image                               | Target             | Holds                                                                                                |
|-------------------------------------|--------------------|------------------------------------------------------------------------------------------------------|
| `ghcr.io/busypeopleapp/server`      | `server` (default) | The API server, goose and the migrations. This stack runs it, with the SFU embedded                  |
| `ghcr.io/busypeopleapp/server/sfu`  | `sfu`              | The standalone SFU of calls ([`cmd/sfu`](../../cmd/sfu/README.md#standalone-production-and-scaling)) |
| `ghcr.io/busypeopleapp/server/turn` | `turn`             | The STUN/TURN server of calls ([`cmd/turn`](../../cmd/turn/README.md))                               |

| Job              | Does                                                                                                                                          |
|------------------|-----------------------------------------------------------------------------------------------------------------------------------------------|
| `tag-on-main`    | Refuses a tag that isn't on `main`                                                                                                            |
| `generate`       | Generates the code (sqlc, enums, inputs, mocks)                                                                                               |
| `image-binaries` | Compiles the static server, SFU, TURN server and goose for amd64 and arm64 (`make image-binaries`)                                            |
| `image`          | For each image and platform, on a runner of that platform: builds it from those binaries, runs it (its user, and a binary that stops on its missing configuration, plus the migrations and goose for the server), then pushes it as `<commit>-amd64` or `<commit>-arm64` |
| `tag`            | Once every image is checked: joins the two platforms of each under `v1.2.3`, `latest` and the commit                                           |
| `binaries`       | One job per platform but the Linux ones, whose binaries come from the images (`make darwin/arm64`, ...)                                        |
| `release`        | Once every image is published: makes the tag's GitHub release, with the binaries and the release notes (`make release-notes`)                |

A pull request changing `deployments/Dockerfile`, `deployments/licenses/`, `.dockerignore` or the image workflows builds every image for both platforms without pushing, to catch a broken image before a release. To build them yourself for your machine's platform, from the repository root (`make image-binaries IMAGE_ARCHS=arm64` compiles for one platform only):

```sh
make generate image-binaries VERSION=v1.2.3
docker build -f deployments/Dockerfile --build-arg VERSION=v1.2.3 -t busypeople-server:v1.2.3 .
docker build -f deployments/Dockerfile --build-arg VERSION=v1.2.3 --target sfu -t busypeople-sfu:v1.2.3 .
docker build -f deployments/Dockerfile --build-arg VERSION=v1.2.3 --target turn -t busypeople-turn:v1.2.3 .
```

The images only take `dist/image/` (the binaries and [their licence texts](../licenses/README.md)), `deployments/licenses/` and `db/migrations/` from the context (see `.dockerignore`). On a fork, the workflow publishes to your own `ghcr.io/<owner>/server` images, with the workflow's own token.

## Setup

### 1. The host

1. **DNS.** `A` (and `AAAA`) records of `DOMAIN` and `*.DOMAIN` (`example.com` and `*.example.com`) pointing to the host.
2. **Docker.** Docker Engine and its Compose plugin (`apt install docker.io docker-compose-v2` on Ubuntu, or Docker's own repository).
3. **User.** `adduser --disabled-password deploy && usermod -aG docker deploy`, then `mkdir /opt/busypeople && chown deploy: /opt/busypeople`.
4. **Firewall.** Allow `22/tcp`, `80/tcp`, `443/tcp`, `443/udp` and the calls' UDP range (`SFU_UDP_PORT_MIN` to `SFU_UDP_PORT_MAX`, `50000:50099/udp` by default). Ports Docker publishes skip ufw: the stack only publishes those, and RustFS's console on `127.0.0.1`.

### 2. PostgreSQL on the host

```sh
sudo apt install postgresql
sudo -u postgres createuser --pwprompt busypeople
sudo -u postgres createdb --owner busypeople busypeople
```

PostgreSQL 18 or later. The database owner creates the extensions the migrations need (`unaccent`, `hstore`, `pg_trgm`, all in the package). Let the containers in:

- In `postgresql.conf`: `listen_addresses = 'localhost,172.17.0.1'` (the Docker host gateway; `ip addr show docker0` confirms it).
- In `pg_hba.conf`: `host  busypeople  busypeople  172.30.0.0/24  scram-sha-256` (the stack's network, fixed in `compose.yaml`).
- Restart PostgreSQL.

Keep port 5432 closed in the firewall, and back the database up, for example daily with `pg_dump -Fc busypeople > /var/backups/busypeople/$(date +\%F).dump` in a crontab.

### 3. Configuration

As `deploy`, in `/opt/busypeople`: copy the files of this directory, then `cp env.dist .env && chmod 600 .env` and fill in every `CHANGE`. Generate the secrets with `openssl rand -base64 32` (`SETTINGS_KEY`) and `openssl rand -hex 24` (passwords). `SETTINGS_KEY` encrypts the sensitive instance settings: never change it afterwards.

Keep `REST_TRUSTED_PROXIES=172.30.0.0/24`, the stack's network: the server then reads the client address from the `X-Forwarded-For` Caddy sends, and ignores it from anyone else. If you change the network's subnet, change the variable too, or every client gets Caddy's address and they all share one rate limit bucket (see [remoteaddr](../../internal/pkg/rest/middlewares/remoteaddr/README.md)).

### 4. First deploy and initialization

1. `./deploy.sh <server tag> <web tag>`, with the last release of the [server](https://github.com/busypeopleapp/server/releases) and of the [web app](https://github.com/busypeopleapp/web/releases), such as `./deploy.sh v1.2.3 v1.4.5`: pulls the images, runs the migrations (they create the schema), starts the stack.
2. Create the instance administrator, the first workspace and the required settings, interactively: `docker compose run --rm server init`. Answer `N` to insecure mode, and give `DOMAIN` as the application domain. To run it without prompts, set `INIT_SETTINGS`, `INIT_STORAGE` and `INIT_ADMIN_EMAIL` (and `INIT_CALLS_NODES` for separate SFU and TURN servers) instead (see the [initialization package](../../internal/pkg/initialization/README.md#unattended)).
3. Sign in to `https://admin.<DOMAIN>` as that administrator, then set the instance settings:
   - `gotenberg.url`: `http://gotenberg:3000`, for PDF exports.
   - Emails, with an SMTP provider: `mailing.smtp.address`, `mailing.smtp.port` (587 with STARTTLS, or 465 with `mailing.smtp.ssl` `true`), `mailing.smtp.user`, `mailing.smtp.password`, `mailing.from.address` (an address of a domain the provider authenticates, with its SPF and DKIM records) and `mailing.from.name`, then `mailing.enabled` `true`. See the [mailing package](../../internal/pkg/mailing/README.md).
4. **File storage.** Open RustFS's console through a tunnel (`ssh -L 9001:127.0.0.1:9001 deploy@<host>`, then `http://localhost:9001`, signing in with `RUSTFS_ACCESS_KEY` and `RUSTFS_SECRET_KEY`), create a bucket (`busypeople`) and an access key for the server. Then, in the admin pages, create an S3 storage with the endpoint `http://rustfs:9000`, path-style URLs, the bucket, any region and the access key, and make it the default. The API does the same: `POST /storages/s3`, then `PUT /storages/{id}/default` (see the [storages resource](../../internal/pkg/rest/resources/storages/README.md)).

## Operating

| Task                | Command (in `/opt/busypeople`)                        |
|---------------------|-------------------------------------------------------|
| Deploy or roll back | `./deploy.sh <server tag> [<web tag>]` (a rollback keeps the migrations; without a web tag, the web app stays as it is) |
| Status              | `docker compose ps`                                   |
| Server logs         | `docker compose logs -f server`                       |
| Restart             | `docker compose restart server`                       |
| Migrations          | `docker compose run --rm migrate` (deploys run them)  |
| Readiness           | `curl -fsS https://api.<DOMAIN>/monitoring/readiness` |
