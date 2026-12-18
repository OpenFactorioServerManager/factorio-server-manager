[![.github/workflows/test-workflow.yml](https://github.com/OpenFactorioServerManager/factorio-server-manager/workflows/.github/workflows/test-workflow.yml/badge.svg)](https://github.com/OpenFactorioServerManager/factorio-server-manager/actions)
[![Discord](https://img.shields.io/discord/779512040934342687?label=Discord)](https://discord.gg/SB647WmSbU)

# Factorio Server Manager

### A tool for managing Factorio servers.
This tool runs on a Factorio server and allows management of the Factorio server, saves, mods and many other features.

## Features
* Allows control of the Factorio Server, starting and stopping the Factorio binary.
* Allows the management of save files, upload, download and delete saves.
* Manage installed mods, upload new ones and more
* Manage modpacks, so it is easier to play with different configurations
* Allow viewing of the server logs and current configuration.
* Authentication for protecting against unauthorized users
* Available as a Docker container

#### Manage Factorio Server
![Factorio Server Manager Screenshot](screenshots/Screenshot_Controls.png)

#### Manage save files
![Factorio Server Manager Screenshot](screenshots/Screenshot_Saves.png)

#### Manage mods
![Factorio Server Manager Screenshot](screenshots/Screenshot_Mods.png)

## Configuration

Every setting can be given in `conf.json`, as an environment variable (`FSM_*`) or as a CLI flag.
Precedence, lowest to highest: **defaults < `conf.json` < environment variables < CLI flags**.
A malformed `conf.json` stops the manager with an error; it is never overwritten.

| CLI flag | Environment variable | `conf.json` key | Default |
|---|---|---|---|
| `--conf` | `FSM_CONF` | - | `./conf.json` |
| `--dir` | `FSM_DIR` | `factorio_dir` | `./` |
| `--host` | `FSM_SERVER_IP` | `server_ip` | `0.0.0.0` |
| `--port` | `FSM_PORT` | `server_port` | `80` |
| `--game-bind-address` | `FSM_FACTORIO_IP` | `factorio_ip` | `0.0.0.0` |
| `--game-port` | `FSM_FACTORIO_PORT` | `factorio_port` | `34197` |
| `--game-port-lock` | `FSM_FACTORIO_PORT_LOCK` | `factorio_port_lock` | `false` |
| `--config` | `FSM_FACTORIO_CONFIG_FILE` | `config_file` | `config/config.ini` |
| `--max-upload` (MB) | `FSM_MAX_UPLOAD` | `max_upload_size` (x100000, bytes) | `20` |
| `--bin` | `FSM_BINARY` | `factorio_binary` | `bin/x64/factorio` |
| `--rcon-port` | `FSM_RCON_PORT` | `rcon_port` | random 40000-45000 |
| `--autostart` | `FSM_AUTOSTART` | `autostart` | `false` |
| `--auto-restart` | `FSM_AUTO_RESTART` | `auto_restart` | `false` |
| - | - | `auto_restart_max_attempts` | `5` |
| `--mod-pack-dir` | `FSM_MODPACK_DIR` | `mod_pack_dir` | `./mod_packs` |
| `--tls-cert` | `FSM_TLS_CERT` | `tls_cert` | empty (plain HTTP) |
| `--tls-key` | `FSM_TLS_KEY` | `tls_key` | empty (plain HTTP) |
| `--auth-mode` | `FSM_AUTH_MODE` | `auth_mode` | `local` |
| `--proxy-auth-header` | `FSM_PROXY_AUTH_HEADER` | `proxy_auth_header` | `Remote-User` |
| `--proxy-trusted-cidrs` | `FSM_PROXY_TRUSTED_CIDRS` | `proxy_trusted_cidrs` (list) | none, required for `proxy` |
| `--glibc-custom` | `FSM_GLIBC_CUSTOM` | - | `false` |
| `--glibc-loc` | `FSM_GLIBC_LOCATION` | - | `/opt/glibc-2.18/lib/ld-2.18.so` |
| `--glibc-lib-loc` | `FSM_GLIBC_LIB` | - | `/opt/glibc-2.18/lib` |

Boolean values (`autostart`) accept `true`/`false`/`1`/`0`. With `autostart` enabled, the Factorio server
is started with the latest save when the manager boots. In Docker, extra arguments after the image name
are passed to the manager, e.g. `docker run ... IMAGE --autostart true`.
The game bind address and port are remembered: whatever the server was last started with is written to
`factorio_ip` / `factorio_port` in `conf.json` and prefilled in the Controls form. With `--game-port-lock`
the game always uses `factorio_port` and the port cannot be changed in the UI.
Game ports must be between 1024 and 65535 (lower ports are privileged): start requests with other ports are rejected, an invalid `factorio_port` in `conf.json` is ignored with a warning (default 34197), an invalid `--game-port` / `FSM_FACTORIO_PORT` stops the manager with an error.
With `auto_restart` a Factorio server that crashes (exits with an error without being stopped by a user) is
restarted with the latest save. The delay doubles with every crash in a row (5s, 10s, 20s, ... at most 5 minutes);
after `auto_restart_max_attempts` restarts in a row it gives up. A run of 10 minutes or more resets the counter.
Stopping or killing the server in the UI never triggers a restart, and a scheduled restart can be cancelled there.
The game is started with `--mod-directory` set to the mods directory the manager uses (`mods_dir` in `conf.json`).
`secure` (`conf.json` only, default `false`) marks session cookies as Secure; enable it only when serving over HTTPS.
See `conf.json.example` for the remaining `conf.json`-only keys.

### HTTPS

Set both `tls_cert` and `tls_key` (PEM files) to let the manager serve HTTPS itself. Setting only one of them,
or pointing at unreadable/mismatching files, stops the manager with an error. Without them it serves plain HTTP
as before. With TLS enabled the session cookie always gets the `Secure` flag and the web socket
automatically uses `wss://`. A quick self-signed certificate for testing:

```
openssl req -x509 -newkey rsa:2048 -nodes -days 365 -subj "/CN=localhost" -keyout key.pem -out cert.pem
./factorio-server-manager --tls-cert cert.pem --tls-key key.pem --port 8443
```

### Authentication modes

`auth_mode` selects how users are authenticated. The session cookie and `secure` setting only matter for `local`.

| Mode | Behaviour |
|---|---|
| `local` (default) | Login form with the users stored by the manager. |
| `proxy` | A reverse proxy authenticates the user (e.g. Authelia or Authentik forward-auth) and passes the username in the header `proxy_auth_header` (default `Remote-User`). |
| `none` | No authentication at all. Everybody who can reach the manager has full control. Only for a trusted LAN; a warning is logged at startup. |

**Proxy mode details**
* `proxy_trusted_cidrs` is **required** (no default), a list of IPs/CIDRs of your reverse proxies, e.g.
  `["172.18.0.0/16"]` or `FSM_PROXY_TRUSTED_CIDRS=10.0.0.5,172.18.0.0/16`. The header is only honored when the
  direct peer address (`RemoteAddr`) of the connection is in that list; `X-Forwarded-For` is never consulted. Requests
  from anywhere else are rejected with 401, so the header cannot be spoofed by clients that bypass the proxy.
  Make sure the manager is not reachable directly from untrusted networks anyway, and that your proxy overwrites
  (not appends to) the header.
* Your proxy must strip/overwrite any client-supplied copy of the header, and `proxy_trusted_cidrs` should be as
  narrow as possible (a whole Docker bridge network lets every container on it impersonate any user).
* Browser requests marked `Sec-Fetch-Site: cross-site` that change state (POST etc.) are rejected in `proxy` and `none` mode.
* Users are mapped by name (case-sensitive): the first time a username is seen, a user with the role `admin` is created automatically
  (everybody the proxy lets through may manage the server). The users are created with an unusable random password.
* Admin checks use the same role helper as local mode (`User.IsAdmin`): proxy users and the `none`-mode `anonymous` user are admins.
* Local login, password change and the user list/creation/removal endpoints are disabled (HTTP 403), and the UI hides them.
  A request without the header gets 401.

Switching back to `local` later creates a new `admin` login (password printed in the log) if no user has a password.

In `none` mode the same endpoints are disabled and `/api/user/status` reports a synthetic `anonymous` administrator.
The WebSocket and the API are protected by the same middleware in every mode.

Example `conf.json` for Authelia/Authentik behind a proxy on `172.18.0.0/16`:

```json
{ "auth_mode": "proxy", "proxy_auth_header": "Remote-User", "proxy_trusted_cidrs": ["172.18.0.0/16"] }
```

Traefik + Authelia forward-auth example (Authentik: use its forward-auth outpost and
`authResponseHeaders=X-authentik-username` with `proxy_auth_header` set to `X-authentik-username`):

```yaml
# traefik dynamic config / labels
http:
  middlewares:
    authelia:
      forwardAuth:
        address: "http://authelia:9091/api/authz/forward-auth"
        trustForwardHeader: true
        authResponseHeaders: ["Remote-User", "Remote-Groups", "Remote-Email"]
  routers:
    fsm:
      rule: Host(`fsm.example.com`)
      middlewares: [authelia]
      service: fsm
```

nginx (`auth_request`) works the same way: copy the auth response header with
`auth_request_set $user $upstream_http_remote_user; proxy_set_header Remote-User $user;`.

## [Installation and Usage](https://github.com/OpenFactorioServerManager/factorio-server-manager/wiki/Installation-and-Usage)

## [Development](https://github.com/OpenFactorioServerManager/factorio-server-manager/wiki/Development)

## Translations
The web UI is translated with [i18next](https://www.i18next.com/). The language is
picked from the browser on the first visit and can be changed with the *Language*
button; the choice is stored in the browser (`localStorage`).

To add a language, copy `ui/App/locales/en.json` to `ui/App/locales/<code>.json`,
translate the values (keep the `{{placeholders}}` as they are) and register the
file in `ui/App/i18n.js`. `npm run test:i18n` (also run by CI) fails if a language
file misses a key of `en.json`, has extra or empty keys, or if the source uses a
key that does not exist in `en.json`. Texts that are not translated yet should
keep the English text so nothing is shown empty.

## Contributing
1. Fork it!
2. Checkout the develop branch, only use that as a base: `git checkout develop`
2. Create your feature branch: `git checkout -b my-new-feature`
3. Commit your changes: `git commit -am 'Add some feature'`
4. Add your changes a in human readable way into CHANGELOG.md
4. Push to the branch: `git push origin my-new-feature`
5. Submit a pull request, with `develop` as base :D

## Authors

* **Mitch Roote** - [roote.ca](https://roote.ca)
* **[knoxfighter](https://github.com/knoxfighter)**
* **[Jannaahs](https://github.com/jannaahs)**

## Special Thanks
- **[All Contributions](https://github.com/OpenFactorioServerManager/factorio-server-manager/graphs/contributors)**
- **mickael9** for reverseengineering the factorio-save-file: https://forums.factorio.com/viewtopic.php?f=5&t=8568#

## License

This project is licensed under the MIT License - see the [LICENSE.md](LICENSE.md) file for details
