# Factorio Server Manager Docker Image

## Prerequisites
You need to have [Docker](https://www.digitalocean.com/community/tutorials/how-to-install-and-use-docker-on-ubuntu-20-04)
and [Docker Compose](https://docs.docker.com/compose/install/) installed.

## Getting started?

Copy `docker-compose.yaml` and `.env` files from this repository to somewhere on your server.

Edit values in the `.env` file:
* `RCON_PASS` (default empty string): Password for Factorio RCON (FSM uses it to communicate with the Factorio server). \
  If left empty, a random password will be generated and saved on the first start of the server. You can see the password in `fsm-data/conf.json` file.
* `DOMAIN_NAME` (must be set manually): The domain name where your FSM UI will be available. Must be set,
  so [Let's Encrypt](https://letsencrypt.org/) service can issue a valid HTTPS certificate for this domain.
* `EMAIL_ADDRESS` (must be set manually): Your email address. Used only by Let's Encrypt service.

Alternatively you can ignore `.env` file and edit this values directly in `environment` section of `docker-compose.yaml`.
But remember that if `.env` file is present, values set there take precedence over values set in `docker-compose.yaml`.

Now you can start the container by running:

```
docker-compose up -d
```

### Simple configuration without HTTPS

If you don't care about HTTPS and want to run just the Factorio Server Manager, or want to run it on a local machine you can use `docker-compose.simple.yaml`.

Ignore `DOMAIN_NAME` and `EMAIL_ADDREESS` variables in `.env` file and run
```
docker-compose -f docker-compose.simple.yaml up -d
```

### Autostart and other settings

All settings can be set with `FSM_*` environment variables (e.g. `FSM_AUTOSTART=true`, accepts `true`/`false`/`1`/`0`),
in `fsm-data/conf.json` (`"autostart": true`) or as arguments after the image name
(`docker run ... IMAGE --autostart true`). Precedence: defaults < conf.json < environment < arguments.
See [docs/configuration.md](../docs/configuration.md) for the full list. More Docker documentation: [docs/docker.md](../docs/docker.md).

### Persistent data (important)

The image declares these paths as `VOLUME`s. Without an explicit mapping Docker creates *anonymous* volumes (kept by `docker compose` on recreate, but easily lost, and hard to find), so map them yourself (the compose files already do):

| Path in container | Contents |
|---|---|
| `/opt/fsm-data` | `conf.json`, `sqlite.db` (admin login and users), logs, `factorio.auth` (mod portal login) and `mod_packs/` |
| `/opt/factorio/saves`, `/opt/factorio/mods`, `/opt/factorio/config` | saves, mods, Factorio configuration |

If `/opt/fsm-data` is not an explicit mapping the entrypoint prints a `WARNING` at startup (it detects both a plain container
layer and an anonymous volume), because everything stored there (including your admin password) is lost when the container is
removed, or when the anonymous volume is discarded. This is typical for NAS/Unraid
templates that don't map the path. Map it, e.g. `-v fsm-data:/opt/fsm-data`.

**Upgrading:** `factorio.auth` and `mod_packs` used to live inside the container in `/opt/fsm`. They are now stored in
`/opt/fsm-data` (`factorio_credentials_file` / `mod_pack_dir` in `conf.json`). On start, existing files are copied over once
(they are never overwritten), so you can drop an old `./factorio-data/mod_packs:/opt/fsm/mod_packs` mount after the first start.
Values you already set in `conf.json` are kept.

### Time zone

`tzdata` is installed, so set `TZ` (e.g. `TZ=America/Toronto`) to get log timestamps in your time zone.

### Running as a non-root user (PUID / PGID)

By default the container runs as root, as before. Set `PUID` (and optionally `PGID`, default = `PUID`) to run the
manager and Factorio as that user, e.g. `-e PUID=1000 -e PGID=1000`. On start the entrypoint changes the owner of
`/opt/fsm-data`, `/opt/factorio/saves|mods|config` (recursively, only if the top directory is owned by someone else) and
`/opt/factorio` (the game files too, once, if they were installed by root), then drops privileges. Startup fails if the chown is not possible.
Requires the `SETPCAP`/`NET_BIND_SERVICE` defaults (don't `cap_drop: ALL`) for port 80. Mounted host directories must be writable for that user.
The default port 80 still works (the `NET_BIND_SERVICE` capability is kept); you can also use `FSM_PORT`. Certificate files for built-in HTTPS (`FSM_TLS_CERT`/`FSM_TLS_KEY`) must be readable by that user.

### Built-in HTTPS

Instead of (or in addition to) a reverse proxy, the manager can serve HTTPS itself. Mount the certificate and set
`FSM_TLS_CERT` and `FSM_TLS_KEY` (both are required together; the container refuses to start with only one):

```
docker run ... -v ./certs:/opt/certs:ro -e FSM_TLS_CERT=/opt/certs/cert.pem -e FSM_TLS_KEY=/opt/certs/key.pem IMAGE
```

### Authentication behind a reverse proxy

With Authelia, Authentik or similar forward-auth setups you can let the proxy do the login. Set
`FSM_AUTH_MODE=proxy`, `FSM_PROXY_AUTH_HEADER=Remote-User` (default) and `FSM_PROXY_TRUSTED_CIDRS` to the address range of the
docker network the proxy lives in (required; the header is ignored from every other address). Find it with
`docker network inspect <network>`.

```yaml
services:
  factorio-server-manager:
    environment:
      - "FSM_AUTH_MODE=proxy"
      - "FSM_PROXY_AUTH_HEADER=Remote-User"
      - "FSM_PROXY_TRUSTED_CIDRS=172.18.0.0/16"
    labels:
      - "traefik.http.routers.fsm.middlewares=authelia@docker"
      # on the authelia container:
      # - "traefik.http.middlewares.authelia.forwardauth.address=http://authelia:9091/api/authz/forward-auth"
      # - "traefik.http.middlewares.authelia.forwardauth.trustForwardHeader=true"
      # - "traefik.http.middlewares.authelia.forwardauth.authResponseHeaders=Remote-User,Remote-Groups,Remote-Email"
```

Do not publish the manager's port directly in this mode. `FSM_AUTH_MODE=none` disables authentication completely and is
only meant for a trusted LAN. See [docs/authentication.md](../docs/authentication.md) for details.

### Factorio version

By default container will download the latest version of factorio. If you want to use specific version, you can change
the value of `FACTORIO_VERSION=latest` variable in the `docker-compose.yaml` file.
Any version can be used. Using `latest` will download the newest beta version. Using `stable` will download the newest stable version.

Factorio is only downloaded when the installed version differs from the wanted one: for an explicit version it is compared
directly, for `stable`/`latest` the current version is looked up on factorio.com. Restarting the container therefore keeps
the installed game (and any edits you made to files in `/opt/factorio`) untouched. If factorio.com can't be reached the
installed version is kept.

## Accessing the application

Go to the domain specified in your `.env` file in your web browser. If running on localhost access the application at http://localhost

### First start

When container starts on an empty `/opt/factorio` it begins to download Factorio headless server archive, and only after that Factorio Server Manager server starts.
So when docker-compose writes
```
Creating factorio-server-manager ... done
```
you have to wait several seconds before FSM UI becomes available.

It may take some time for Let's Encrypt to issue the certificate, so for the first couple of minutes after starting the container you may see
"Your connection is not private" error when you open your Factorio Server Manager address in your browser. This error should disappear within
a couple of minutes, if configuration parameters are set correctly.

## Updating Credentials, adding and deleting users.

An admin user is created initially using the credentials defined in the factorio-server-manager config file. When you haven't specified one, a random password will be logged in the container output (`docker logs factorio-server-manager`).

Users can be added and deleted on the settings page.

## Updating Factorio

For now, you can't update/downgrade the Factorio version from the UI.

You can however do this using docker images while sustaining your security settings and map/modfiles.

If you want to update Factorio to the latest version:
1. Save your game and stop Factorio server in FSM UI.
2. Run `docker-compose restart` (or `docker-compose -f docker-compose.simple.yaml restart` if you are using simple configuration).

After container starts, the newest version matching `FACTORIO_VERSION` will be downloaded and installed if it differs from the installed one.

## Reverse proxies, Traefik and player IPs

Factorio sees the source IP of each UDP packet. When game traffic is passed through a proxy (e.g. the Traefik UDP router in
`docker-compose.yaml`) or Docker's userland proxy/NAT, **all players appear with the proxy's IP address**. Consequences:
banning one player (or an IP-based ban after a kick) bans everybody, and per-IP limits apply to all players together.
Traefik does not forward the client address for UDP, and Factorio does not understand PROXY protocol, so enabling
ProxyProtocol does not fix this (it would break the connection). To keep real player IPs publish the game port directly
(`"34197:34197/udp"`, as in `docker-compose.simple.yaml`) and only put the web UI (port 80) behind Traefik, or use host networking.

## Security

Authentication is supported in the application, but it is recommended to ensure access to the Factorio manager UI is accessible via VPN or internal network.

## Development
For development purposes it also has the ability to create the docker image from local sourcecode. This is done by running `build.sh` in the `docker` directory. This will delete all old executables and the node_modules directory (runs `make build`). The created docker image will have the tag `factorio-server-manager:dev`.

### Tests
* `bash docker/tests/entrypoint_test.sh` unit-tests `entrypoint.sh` (version skip, migration, PUID/PGID, volume warning) and the image definition; needs only bash and jq.
* `docker/tests/smoke.sh IMAGE` runs a built image (persistence across recreate, `TZ`, `PUID`/`PGID`, warning); set `CONTAINER_CLI=podman` to use podman.

### Creating release bundles
The local image takes its base image from the `BASE_IMAGE` build argument (default `ubuntu`), e.g. to avoid Docker Hub rate limits:
`docker build --build-arg BASE_IMAGE=mirror.gcr.io/library/ubuntu -f Dockerfile-local -t factorio-server-manager:dev .`

A Dockerfile-build file is included for creating the release bundles. Use Docker version 20 in order to use the BUILDKIT environment, some issues have been encountered with Docker version 19.

To create the bundle build the Dockerfile-build file with the following command. The release bundles are output to the ./dist directory.

Run this command from the root factorio-server-manager directory.
```
DOCKER_BUILDKIT=1 docker build --no-cache -f docker/Dockerfile-build -t ofsm-build --target=build -o dist .
```

## For everyone who actually read this thing to the end

And now go and build some nice factories!
