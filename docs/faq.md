# FAQ and troubleshooting

## I lost the admin password

There is no e-mail reset. Users are stored in the SQLite database (`sq_lite_database_file`, default `sqlite.db` in the
manager's working directory; `/opt/fsm-data/sqlite.db` in Docker). To get a new admin:

1. Stop the manager (or container).
2. Move the database away: `mv sqlite.db sqlite.db.bak` (Docker: `docker run --rm -v fsm-data:/d busybox mv /d/sqlite.db /d/sqlite.db.bak`).
   **All users are lost**; other settings (`conf.json`, saves, mods) are not touched.
3. Start the manager. With no users it creates `admin` with a random password and prints it in the log
   (`docker logs <container>`, or the console / journal).
4. Log in, change the password. Recreate other users on the *User management* page.

To keep the other users, an admin who is still logged in can reset passwords by removing and re-adding a user.
With `auth_mode` `proxy`/`none` there are no local passwords; fix the proxy instead.

## Where are the credentials stored?

| What | Where |
|---|---|
| Manager users (bcrypt hashes) | `sqlite.db` |
| Session signing key, RCON password | `conf.json` (`cookie_encryption_key`, `rcon_pass`) |
| factorio.com mod portal token | `factorio.auth` (`factorio_credentials_file`) |
| Game server admins | `config/server-adminlist.json` |

Keep these files private (the manager's directory should not be world readable) and back them up.

## How do I start the manager at boot (systemd)?

```ini
# /etc/systemd/system/factorio-server-manager.service
[Unit]
Description=Factorio Server Manager
After=network.target

[Service]
Type=simple
User=factorio
Group=factorio
WorkingDirectory=/opt/factorio-server-manager
ExecStart=/opt/factorio-server-manager/factorio-server-manager --dir /opt/factorio --port 8080 --autostart true
Restart=on-failure
RestartSec=5
# only needed to bind port 80 as a normal user
#AmbientCapabilities=CAP_NET_BIND_SERVICE

[Install]
WantedBy=multi-user.target
```

```
sudo systemctl daemon-reload
sudo systemctl enable --now factorio-server-manager
journalctl -u factorio-server-manager -f      # logs, first admin password
```

`--autostart true` also starts the game with the latest save when the manager (and so the machine) boots. The service user
must own the manager and Factorio directories. See [Server control](server-control.md).

## Does the game start by itself?

Only with `autostart` ([Server control](server-control.md)). In Docker use `FSM_AUTOSTART=true`.

## Error: `opening config file ...: is a directory`

The path given as `--conf` / `FSM_CONF` is a directory, not a file. Typical in Docker: you bind mounted `./conf.json:/...`
and the file did not exist on the host, so Docker created a directory of that name. Remove the directory, create a file
(`echo '{}' > conf.json`; an empty file is fine and gets regenerated) and start again. The Docker image already
uses `/opt/fsm-data/conf.json` inside the `fsm-data` volume, so you rarely need to mount it. For `FSM_CONF` the relative path
is relative to the working directory.

## The manager refuses to start with `config file ... is not valid JSON`

Since 0.11 an invalid `conf.json` is fatal and never overwritten. Fix the syntax (trailing commas, missing quotes) or move
the file away to regenerate it. Other fatal config errors name the setting: invalid game port, only one of
`tls_cert`/`tls_key`, `proxy` mode without `proxy_trusted_cidrs`, invalid boolean (use `true/false/1/0`).

## Everyone is banned after I banned one player (Traefik / proxy)

The game sees the proxy's IP for all players. See [Docker](docker.md#game-traffic-through-proxies): publish the UDP game port directly.

## Players cannot connect

* Forward/open the **UDP** game port (34197 default) in router and firewall; the web UI port is TCP and separate.
* The game port must be 1024-65535, and in Docker the container port must match the published one.
* Mods must match between server and client.

## Uploads fail with HTTP 413

The file is larger than `max_upload_size` (default 1024 MB). Raise `--max-upload` / `FSM_MAX_UPLOAD` (MB). Reverse proxies
have their own limit as well (nginx: `client_max_body_size`).

## Login works but I'm logged out / the cookie is not kept

Behind an HTTPS proxy set `"secure": true`; with plain HTTP leave it `false` (a `Secure` cookie is dropped by browsers on
HTTP). The web socket (console) needs `Upgrade` headers forwarded by the proxy.

## Port 80: permission denied

Use `--port 8080`, run as root, or grant `CAP_NET_BIND_SERVICE` (see the systemd example).

## Unraid

Use the Docker image `ofsm/ofsm` and map **all** paths, especially `/opt/fsm-data` (e.g. to
`/mnt/user/appdata/ofsm/fsm-data`), `/opt/factorio/saves`, `/opt/factorio/mods` and `/opt/factorio/config`, plus
UDP `34197` and TCP `80`. Templates that skip `/opt/fsm-data` lose the admin login on every update (the startup log shows
a `WARNING`). Set `PUID=99` and `PGID=100` so files belong to `nobody:users`. Set `FACTORIO_VERSION` and `TZ` as variables.

## The mods page is greyed out

Mods can't be changed while the game runs. Stop the server first.

## Mod portal says e-mail verification is required

Enter the code factorio.com mailed you in the code field of the login dialog, see [Mods](mods.md#mod-portal-login).

## Other questions

Open an [issue](https://github.com/OpenFactorioServerManager/factorio-server-manager/issues) or ask on
[Discord](https://discord.gg/SB647WmSbU).
