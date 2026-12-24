# Docker

Image: `ofsm/ofsm` on Docker Hub (`latest` = last release, `develop` = development builds, plus one tag per version).
The container downloads Factorio on its first start, then starts the manager. The compose files and `.env` example are in
[`docker/`](../docker/); the image-specific notes are also in [docker/README.md](../docker/README.md).

## Quick start

```
docker run -d --name ofsm -p 80:80 -p 34197:34197/udp \
  -v fsm-data:/opt/fsm-data \
  -v factorio-saves:/opt/factorio/saves \
  -v factorio-mods:/opt/factorio/mods \
  -v factorio-config:/opt/factorio/config \
  ofsm/ofsm:latest
docker logs ofsm        # first start: shows the generated admin password
```

With compose copy `docker/docker-compose.simple.yaml` (plain HTTP, game port published directly) or
`docker/docker-compose.yaml` (Traefik with Let's Encrypt; set `DOMAIN_NAME` and `EMAIL_ADDRESS` in `.env`).
Wait a few seconds on the first start: the Factorio headless server is downloaded before the manager starts.

## Volumes (important)

| Path in container | Contents |
|---|---|
| `/opt/fsm-data` | `conf.json`, `sqlite.db` (admin login and users), logs, `factorio.auth` (mod portal token), `mod_packs/` |
| `/opt/factorio/saves`, `/opt/factorio/mods`, `/opt/factorio/config` | saves, mods, Factorio configuration |

Map all four. Without explicit mappings Docker creates anonymous volumes which are easy to lose. If `/opt/fsm-data` is
not an explicit mapping the entrypoint prints a `WARNING` at startup: your admin password and settings are lost when
the container or its anonymous volume is removed. (Typical for NAS/Unraid templates that don't map the path.)

If you bind mount a *file* such as `conf.json`, create it first; Docker creates a directory otherwise
([FAQ](faq.md#error-opening-config-file--is-a-directory)).

## Environment variables

| Variable | Default | Purpose |
|---|---|---|
| `FACTORIO_VERSION` | `stable` | `stable`, `latest` (newest beta) or an exact version. |
| `FACTORIO_ALLOW_MAJOR_UPDATE` | `false` | With `stable`/`latest`, also update to a new major release (e.g. 2.0 to 2.1). |
| `RCON_PASS` | empty | RCON password; random if empty (stored in `conf.json`). |
| `TZ` | UTC | Time zone of log timestamps, e.g. `America/Toronto`. |
| `PUID`, `PGID` | unset (root) | Run the manager and Factorio as this user; `PGID` defaults to `PUID`. |
| `FSM_*` | - | Any [manager setting](configuration.md), e.g. `FSM_AUTOSTART=true`, `FSM_AUTH_MODE=proxy`. |

Arguments after the image name are passed to the manager: `docker run ... ofsm/ofsm --autostart true`.
The entrypoint fixes `--conf /opt/fsm-data/conf.json --dir /opt/factorio`.

### Stopping

On `docker stop` the manager stops Factorio, which saves the map, and waits up to 50 seconds for it to exit.
Docker kills a container 10 seconds after `docker stop` by default, which can be too short for a large map: the
compose files set `stop_grace_period: 60s`; with `docker run` add `--stop-timeout 60`.

### Health check

The container is `healthy` once the web UI answers. The manager writes the URL it listens on to a file in the container
(`FSM_LISTEN_URL_FILE`, set by the image), so the check uses the same scheme, address and port as the manager, whether
they come from `conf.json`, `FSM_*` variables or arguments after the image name such as `--port 8080` or `--conf`.
Publish the port you chose (`-p 8080:8080`).

### PUID / PGID

By default the container runs as root. With `PUID` set, the entrypoint changes the owner of `/opt/fsm-data`,
`/opt/factorio/saves|mods|config` (recursively, only when the top directory is owned by somebody else) and once of
`/opt/factorio`, then drops privileges. It needs the default capabilities (`SETPCAP`, `NET_BIND_SERVICE` for port 80;
don't `cap_drop: ALL`). Host directories must be writable by that user, and certificate files for built-in HTTPS must be
readable by it.

### Built-in HTTPS

```
docker run ... -v ./certs:/opt/certs:ro -e FSM_TLS_CERT=/opt/certs/cert.pem -e FSM_TLS_KEY=/opt/certs/key.pem ofsm/ofsm
```

Both variables are required; the container refuses to start with only one. See [Authentication](authentication.md).

### Behind an authenticating proxy

```yaml
environment:
  - "FSM_AUTH_MODE=proxy"
  - "FSM_PROXY_AUTH_HEADER=Remote-User"
  - "FSM_PROXY_TRUSTED_CIDRS=172.18.0.0/16"   # docker network of the proxy: docker network inspect <network>
```

Do not publish the manager's port directly in this mode.

## Upgrading

1. Make sure all four volumes are mapped (see above) and the server is saved and stopped.
2. `docker pull ofsm/ofsm:latest`, then recreate the container (`docker compose pull && docker compose up -d`).
3. Factorio is only re-downloaded when the installed version differs from `FACTORIO_VERSION`; edits in
   `/opt/factorio` are kept otherwise. To change the Factorio version, change `FACTORIO_VERSION` and restart.
   Downloads are checked against the checksums published by factorio.com and unpacked first; the installed version
   is only replaced when both worked. If replacing the game files fails part-way, or the container is killed while
   it runs, the previous files are put back (on the next start in that case). With `stable` or `latest` the container does not move to a
   new major release (e.g. from 2.0 to 2.1) by itself, because saves and mods may not survive it: it logs a `WARNING`
   and keeps the installed version. Back up your saves, then set `FACTORIO_ALLOW_MAJOR_UPDATE=true` or the exact version.

Upgrade notes:

* `factorio.auth` and `mod_packs` used to live in `/opt/fsm`. They are now in `/opt/fsm-data`; existing files are copied once
  on start and never overwritten, so an old `./mod_packs:/opt/fsm/mod_packs` mount can be dropped. Values already in
  `conf.json` are kept.
* New in 0.11: the `WARNING` for an unmapped `/opt/fsm-data`, `TZ`, `PUID`/`PGID`, `FSM_*` variables for all settings.
* The upload limit is now enforced (1024 MB by default); see [configuration](configuration.md).

## Game traffic through proxies

Factorio sees the source IP of each UDP packet. Through a UDP proxy such as Traefik (or Docker's userland proxy/NAT)
**every player appears with the proxy's IP**, so banning one player bans all and per-IP limits apply to everybody.
Traefik does not forward the client address for UDP and Factorio does not understand PROXY protocol. Publish the game
port directly (`"34197:34197/udp"`, as in `docker-compose.simple.yaml`), put only the web UI behind Traefik, or use host
networking.

## Building the image locally

`docker/build.sh` builds `factorio-server-manager:dev` from the working tree. Use
`--build-arg BASE_IMAGE=mirror.gcr.io/library/ubuntu` to avoid Docker Hub rate limits. Release bundles:
see [Building from source](building.md).
