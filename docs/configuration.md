# Configuration reference

Every setting can come from four sources. Later sources override earlier ones:

**defaults < `conf.json` < environment variables (`FSM_*`) < command line flags**

* `conf.json` is created from `conf.json.example` in the release bundle. The manager adds generated secrets
  (`cookie_encryption_key`, `rcon_pass`) on first start and rewrites the file when that happens.
* A `conf.json` that is not valid JSON, an unreadable file or a directory in its place **stops the manager with an error**;
  it is never overwritten. See [FAQ](faq.md#error-opening-config-file--is-a-directory).
* The location of `conf.json` is set with `--conf` / `FSM_CONF` (default `./conf.json`), relative to the working directory.
* Booleans accept `true`/`false`/`1`/`0` (also `yes`/`no`/`on`/`off` as flags and env vars). In `conf.json` they may be JSON
  booleans, numbers or strings.
* In Docker, extra arguments after the image name are flags: `docker run ... ofsm/ofsm --autostart true`.
  See [Docker](docker.md).

This page is checked by CI against `src/bootstrap/config.go`: a new setting without an entry here fails the build.

## Flags and environment variables

These settings can be set with a flag and with an environment variable. The `conf.json` column shows the key of the same
setting (`-` = not stored in `conf.json`).

| Flag | Environment variable | `conf.json` key | Default | Description |
|---|---|---|---|---|
| `--conf` | `FSM_CONF` | - | `./conf.json` | Path of the manager's config file. |
| `--dir` | `FSM_DIR` | `factorio_dir` | `./` | Factorio installation directory. Saves, mods and config directories are derived from it. |
| `--host` | `FSM_SERVER_IP` | `server_ip` | `0.0.0.0` | IP address the web UI listens on. |
| `--port` | `FSM_PORT` | `server_port` | `80` | Port the web UI listens on (TCP). |
| `--game-bind-address` | `FSM_FACTORIO_IP` | `factorio_ip` | `0.0.0.0` | Default bind address of the game server; remembered from the last start. |
| `--game-port` | `FSM_FACTORIO_PORT` | `factorio_port` | `34197` | Default UDP port of the game server (1024-65535); remembered from the last start. |
| `--game-port-lock` | `FSM_FACTORIO_PORT_LOCK` | `factorio_port_lock` | `false` | Always use the configured game port; the UI cannot change it. |
| `--config` | `FSM_FACTORIO_CONFIG_FILE` | `config_file` | `config/config.ini` | Factorio `config.ini`, relative to `--dir`. |
| `--max-upload` | `FSM_MAX_UPLOAD` | `max_upload_size` | `1024` | Maximum size of an uploaded file in **MB** (flag/env). `conf.json` stores **bytes**. Applies to saves, mods, mod packs, `mod-settings.dat` and `mod-list.json`. |
| `--bin` | `FSM_BINARY` | `factorio_binary` | `bin/x64/factorio` | Factorio server binary, relative to `--dir` (absolute paths are kept). |
| `--rcon-port` | `FSM_RCON_PORT` | `rcon_port` | random 40000-45000 | Port of the RCON console used by the manager. |
| `--autostart` | `FSM_AUTOSTART` | `autostart` | `false` | Start the game with the latest save when the manager starts. |
| `--auto-restart` | `FSM_AUTO_RESTART` | `auto_restart` | `false` | Restart the game with backoff after a crash. |
| `--mod-pack-dir` | `FSM_MODPACK_DIR` | `mod_pack_dir` | `./mod_packs` | Directory for mod packs. |
| `--tls-cert` | `FSM_TLS_CERT` | `tls_cert` | empty (plain HTTP) | PEM certificate for built-in HTTPS. Needs `--tls-key`. |
| `--tls-key` | `FSM_TLS_KEY` | `tls_key` | empty (plain HTTP) | PEM private key for `--tls-cert`. |
| `--auth-mode` | `FSM_AUTH_MODE` | `auth_mode` | `local` | `local`, `proxy` or `none`. See [Authentication](authentication.md). |
| `--proxy-auth-header` | `FSM_PROXY_AUTH_HEADER` | `proxy_auth_header` | `Remote-User` | Header with the user name in `proxy` mode. |
| `--proxy-trusted-cidrs` | `FSM_PROXY_TRUSTED_CIDRS` | `proxy_trusted_cidrs` | none | Comma separated IPs/CIDRs of trusted proxies. **Required** in `proxy` mode. A JSON list in `conf.json`; the flag may be repeated. |
| `--glibc-custom` | `FSM_GLIBC_CUSTOM` | - | `false` | Run Factorio through a custom glibc loader (old distributions). |
| `--glibc-loc` | `FSM_GLIBC_LOCATION` | - | `/opt/glibc-2.18/lib/ld-2.18.so` | Path of the glibc `ld.so`. |
| `--glibc-lib-loc` | `FSM_GLIBC_LIB` | - | `/opt/glibc-2.18/lib` | Path of the glibc lib directory. |

`FSM_PORT` is the web UI port (not the game port, which is `FSM_FACTORIO_PORT`). `--help` prints the same list.

Notes:

* `factorio_dir` from `conf.json` is used to derive the default paths (`saves`, `mods`, `config`, `data/base`); the
  flag/env value wins over it.
* Relative `--config` and `--bin` values are joined with `--dir`.
* Game ports outside 1024-65535 are rejected, see [Server control](server-control.md).

## Keys that exist only in `conf.json`

| Key | Default | Description |
|---|---|---|
| `saves_dir` | `<factorio_dir>/saves` | Saves directory. |
| `basemod_dir` | `<factorio_dir>/data/base` | Factorio's base mod (used to read the game version). |
| `mods_dir` | `<factorio_dir>/mods` | Mods directory. The game is started with `--mod-directory` pointing here. |
| `config_directory` | `<factorio_dir>/config` | Factorio's config directory (`server-settings.json`, admin list). |
| `logfile` | `<factorio_dir>/factorio-current.log` (Windows: `%APPDATA%\Factorio\factorio-current.log`) | The game's own log file. |
| `rcon_pass` | generated | RCON password. An empty or well-known password is replaced by a random one on start. |
| `factorio_credentials_file` | `./factorio.auth` | Where the mod portal login (user name and token) is stored. |
| `factorio_admin_file` | `server-adminlist.json` | Factorio admin list, relative to `config_directory`. |
| `database_file` | - | Legacy LevelDB file; if set it is migrated to SQLite and cleared. |
| `sq_lite_database_file` | `sqlite.db` | SQLite database holding the users. Relative to the working directory. |
| `cookie_encryption_key` | generated | Base64 key (32 bytes) that signs session cookies. Empty/invalid/public keys are replaced. |
| `settings_file` | `server-settings.json` | Server settings file, relative to `config_directory`. |
| `log_file` | - | Log file of the manager itself. |
| `console_cache_size` | `25` | Number of game output lines kept for the console page. |
| `console_log_file` | `<factorio_dir>/factorio-server-console.log` | File the game console output is written to. |
| `chat_log_file` | empty | Write chat (including join/leave) to a separate file. |
| `auto_restart_max_attempts` | `5` | Restarts in a row before auto-restart gives up. |
| `secure` | `false` | Mark the session cookie `Secure`. Enable when you serve HTTPS (behind a proxy). Always on when built-in TLS is used. |

Example (`conf.json`):

```json
{
	"factorio_dir": "/opt/factorio",
	"server_port": "8080",
	"autostart": true,
	"auto_restart": true,
	"max_upload_size": 1073741824,
	"secure": false
}
```

Remember that `server_port` is a string and `factorio_port` a number in `conf.json`.

## Examples

```
# flags
./factorio-server-manager --dir /opt/factorio --port 8080 --autostart true

# environment
FSM_DIR=/opt/factorio FSM_PORT=8080 FSM_AUTOSTART=1 ./factorio-server-manager

# the flag wins: this serves on 9090
FSM_PORT=8080 ./factorio-server-manager --port 9090
```
