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
See the "Configuration" section of the main README for the full list.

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
only meant for a trusted LAN. See the main README for details.

### Factorio version

By default container will download the latest version of factorio. If you want to use specific version, you can change
the value of `FACTORIO_VERSION=latest` variable in the `docker-compose.yaml` file.
Any version can be used. Using `latest` will download the newest beta version. Using `stable` will download the newest stable version.

## Accessing the application

Go to the domain specified in your `.env` file in your web browser. If running on localhost access the application at http://localhost

### First start

When container starts it begins to download Factorio headless server archive, and only after that Factorio Server Manager server starts.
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

After container starts, latest Factorio version will be downloaded and installed.

## Security

Authentication is supported in the application, but it is recommended to ensure access to the Factorio manager UI is accessible via VPN or internal network.

## Development
For development purposes it also has the ability to create the docker image from local sourcecode. This is done by running `build.sh` in the `docker` directory. This will delete all old executables and the node_modules directory (runs `make build`). The created docker image will have the tag `factorio-server-manager:dev`.

### Creating release bundles
A Dockerfile-build file is included for creating the release bundles. Use Docker version 20 in order to use the BUILDKIT environment, some issues have been encountered with Docker version 19.

To create the bundle build the Dockerfile-build file with the following command. The release bundles are output to the ./dist directory.

Run this command from the root factorio-server-manager directory.
```
DOCKER_BUILDKIT=1 docker build --no-cache -f docker/Dockerfile-build -t ofsm-build --target=build -o dist .
```

## For everyone who actually read this thing to the end

And now go and build some nice factories!
