# Changelog
All notable changes to this project will be documented in this file.

The format is based on [Keep a Changelog](https://keepachangelog.com/en/1.0.0/).

## [0.11.1] - 2026-12-24

### Upgrade notes / behaviour changes
What an existing install will notice:
- **Stopping takes longer:** stopping the manager (`docker stop`, `systemctl stop`, Ctrl+C) now waits for Factorio to save and exit, up to 50 seconds. Give it that time: your own compose file needs `stop_grace_period: 60s`, `docker run` needs `--stop-timeout 60`, and a service manager with a shorter stop timeout needs a longer one.
- **No automatic major Factorio update in Docker:** with `FACTORIO_VERSION=stable` or `latest` an installed game stays on its `major.minor` release. To move on (e.g. 2.0 to 2.1) back up your saves, then set `FACTORIO_ALLOW_MAJOR_UPDATE=true` or the exact version.
- **Docker health status:** the image now has a `HEALTHCHECK`, so the container shows `starting`, `healthy` or `unhealthy`. Tools that act on it (e.g. Traefik does not route to a container that is not healthy) now do. The check uses the address, port and scheme the manager listens on.
- **Start API:** `POST /api/server/start` answers `409` when another start is already in progress (a running server is still refused with `423`), and `202` instead of `500` when the Factorio process is not up after 4 seconds.
- **Docker updates need more disk space:** the new Factorio version is downloaded and unpacked next to the installed one before it replaces it.
- **Traefik compose example:** it now uses Traefik v3. If you update your copy from v2, check your own Traefik settings against the Traefik migration guide.

### Fixed
- **The map is saved on shutdown:** on SIGTERM (`docker stop`, systemd), Ctrl+C or SIGHUP (its terminal closed) the manager stops Factorio, waits up to 50 seconds for it to save and exit, then exits. Before, Factorio was killed and play since the last autosave was lost. The compose files set `stop_grace_period: 60s` (Docker's default of 10 seconds can be too short for a large map). A start that is launching Factorio at that moment is waited for and stopped too, and nothing is started after it. On Linux Factorio now runs in its own process group, so Ctrl+C reaches it only once, through the manager. Windows is unchanged.
- Two start requests at the same time (or a start during autostart) could launch two Factorio processes; the second one is now refused (HTTP 409). A start that fails right away reports its error at once instead of after 4 seconds, and no longer as `<nil>`. A start where the Factorio process takes longer than 4 seconds to come up is no longer reported as failed: it gets HTTP 202 and the UI says that the server is still starting.
- `go vet` passes (save decoder methods renamed from `ReadFrom` to `Decode`, the file lock is no longer copied) and runs in CI.
- The Docker `HEALTHCHECK` checks the address, port and scheme the manager really listens on, also when they come from arguments after the image name (`--host`, `--port`, `--conf`, `--tls-cert`/`--tls-key`). The manager writes that URL to the file named by `FSM_LISTEN_URL_FILE`, which the image sets.

### Security
- The Docker entrypoint no longer prints `RCON_PASS` to the log, and passes it to `jq` as an argument, so quotes or backslashes in it cannot break the generated `conf.json`.
- The session cookie is `HttpOnly` and `SameSite=Lax`.
- Generated admin and RCON passwords use `crypto/rand`.
- Removed the unused `css-minimizer-webpack-plugin` build dependency and the `css-what` override that only it needed. This drops the vulnerable `domutils` 3.2.2 it pulled in ([GHSA-qx47-vpjg-465w](https://github.com/advisories/GHSA-qx47-vpjg-465w)). The frontend build output is unchanged.

### Docker
- Factorio downloads are checked against the checksums published by factorio.com (only a warning if no checksum can be fetched) and unpacked first; the installed version is only replaced when download, checksum and unpacking all worked. Replacing the game files is rolled back if it fails part-way, and a replacement cut off by a killed container is rolled back on the next start, so a failed update never leaves a mix of two versions.
- With `FACTORIO_VERSION=stable` or `latest` the container no longer moves to a new major Factorio release (e.g. 2.0 to 2.1) by itself: it logs a warning and keeps the installed version. Set `FACTORIO_ALLOW_MAJOR_UPDATE=true` or the exact version to update.
- The base image is pinned to `ubuntu:24.04`, the image has a `HEALTHCHECK` on the web UI (`docker/healthcheck.sh`, over HTTP or HTTPS), and the manager download fails the build on an HTTP error. The Traefik compose example uses Traefik v3.

## [0.11.0] - 2026-12-18

### Upgrade notes / behaviour changes
Please read before upgrading:
- **Build requirements:** Go **1.26+** and Node.js **20.19+** (CI uses Node 22). Release zips and the Docker image are unaffected.
- **Configuration precedence** is now strictly *defaults < `conf.json` < environment (`FSM_*`) < CLI flags*. Environment variable names are uppercase and prefixed with `FSM_` (see [docs/configuration.md](docs/configuration.md)).
- **An invalid `conf.json` is now fatal** (the manager stops with an error and never overwrites the file). An invalid `--game-port` / `FSM_FACTORIO_PORT` is fatal too; an invalid `factorio_port` in `conf.json` is ignored with a warning.
- **Secure session cookie:** the `secure` flag defaults to `false` (plain HTTP works out of the box). Set `"secure": true` when HTTPS is terminated by a reverse proxy. With built-in TLS (`tls_cert` / `tls_key`) the cookie is always `Secure`.
- **Upload limit:** `--max-upload` / `FSM_MAX_UPLOAD` (MB, default **1024**) is now really enforced on all upload endpoints; larger uploads get HTTP 413. In `conf.json`, `max_upload_size` is in bytes.
- **Game port range:** the game port must be between **1024 and 65535**; other ports are rejected.
- **User management is admin-only:** listing, adding and removing users needs the `admin` role. If a database has no admin, the oldest user is promoted on startup. The last admin and your own user cannot be removed.
- **Mods:** *Load Mods from Save* deletes all installed mods first (a confirmation is shown) and needs a factorio.com mod portal login.
- **Docker:** `factorio.auth` and `mod_packs` now live in the `/opt/fsm-data` volume (existing files are copied once on start). **Map `/opt/fsm-data` explicitly**: the entrypoint warns when it is not mapped, because the admin login is lost with the container otherwise. Factorio is only re-downloaded when the version differs.
- **Authentication modes:** in `proxy` mode `proxy_trusted_cidrs` is required and local login/user management are disabled; `none` disables authentication entirely.

### Security
- Fixed path traversal and SSRF in mod portal, mod pack and save handling (GHSL-2024-309, GHSL-2024-310, GHSL-2024-311; advisory [GHSA-5333-h826-vrm4](https://github.com/OpenFactorioServerManager/factorio-server-manager/security/advisories/GHSA-5333-h826-vrm4)). Names of saves, mods and mod packs are validated as a single safe path element, mod portal download URLs are pinned to `https://mods.factorio.com/download/...` with checked redirects and no non-public addresses. Malformed mod zips no longer terminate the manager. **Everybody should upgrade.**
- Updated Go and npm dependencies to patched versions (`golang.org/x/crypto`, `x/net`, `gorilla/websocket`, react-router 7, axios 1.x, ...). This is why Go 1.26 and Node 20+ are required to build.
- Role checks use one helper (`User.IsAdmin`); user list responses no longer contain password hashes. Cross-site state-changing requests are rejected in `proxy` and `none` mode.

### Added
- Optional built-in HTTPS (`tls_cert` / `tls_key`)
- Authentication modes `local`, `proxy` (trusted reverse proxy header, `proxy_auth_header`, `proxy_trusted_cidrs`) and `none`
- Autostart is a persistent setting (`autostart` in `conf.json`, `FSM_AUTOSTART`, `--autostart`) and accepts `true`/`false`/`1`/`0`
- Factorio 2.0 / **Space Age** support: switch between Space Age and Vanilla (`space-age`, `quality`, `elevated-rails` in `mod-list.json`); DLC mods are skipped by *Load Mods from Save*
- *Load Mods from Save* with a result list (installed/skipped/failed); mod portal login with e-mail verification code and a loading indicator
- Upload of `mod-settings.dat` and `mod-list.json`; multi file upload with progress
- Saves/mods UI: newest-first saves, copy a save, mod author column, collapsible mod packs, live mod portal login status
- The replies of the game to console commands are shown in the console
- Save the running game under a new name from the Saves page (RCON `/server-save`)
- The last used game bind address and port are remembered in `conf.json` and prefilled in the Controls form; `--game-port` sets the default port and `--game-port-lock` fixes it - supersedes #356, thanks to @karlh5926
- Optional automatic restart after a crash (`--auto-restart`, `auto_restart_max_attempts`) with exponential backoff
- Translatable web UI (i18next): English and Russian, the language is chosen in the sidebar (or on the login page) and remembered in the browser; `npm run test:i18n` checks the translation files for missing keys - thanks to @Nawot
- Documentation in the repository (`docs/`) with a CI check that every setting is documented and links resolve
- Docker: `tzdata` (`TZ` works), optional non-root mode via `PUID`/`PGID`, warning for an unmapped `/opt/fsm-data`, Factorio is only downloaded when the installed version differs from `FACTORIO_VERSION`, entrypoint forwards CLI arguments to the manager - Supersedes #355, thanks to @huin
- CI: tests for the Docker entrypoint, a container smoke test, actionlint, Go tests on Linux and Windows, and a tag-triggered release workflow that builds the zips, creates the GitHub release and pushes `ofsm/ofsm:latest` and the version tag. Only `develop` publishes `ofsm/ofsm:develop`.

### Changed
- Updated all dependencies - thanks to @jannaahs and @knoxfighter
- Removed CGO as dependency (pure Go SQLite)
- Mod handling is more resilient: nil-safe mod directory walks, the mods directory is kept, *Update all* runs sequentially and reports failures, initialisation errors are reported instead of crashing
- Game server process handling and console rework: clearer start/stop state, more reliable console output
- Configuration environment variables are now uppercase and prefixed with `FSM_`
- New users can be created as `admin` or `user`; duplicate user names are resolved and rejected

### Fixed
- The shipped `conf.json.example` (and so the release zips and the Docker image) limited uploads to about 2 MB (`max_upload_size` was 2000000 bytes) now that the limit is enforced; it is now 1024 MB like the built-in default
- The game is started with `--mod-directory`, so a custom mods directory works
- Windows: stopping the server no longer kills the game while it is still writing the save
- Selecting a file in the mod and save upload forms was not passed to the form, so uploads from the UI sent no file; save and mod upload fixes
- Duplicate user names, the server settings form submit and multi-line descriptions
- Error messages on password change; the password fields are cleared after a successful change
- Port validation in the UI (maximum value, IP format), missing redirect on reload, a typo in the help page
- `config.json` truncation when saving, `Load Latest` shown where it did not belong

## [0.10.1] - 2021-03-09
### Fixed
- Single admin user can no longer be deleted (so there is always a user)
- fixed incompatibility to glibc 2.32 by linking dynamic on linux
- Moved from alpine to ubuntu docker image base, to prevent factorio not running correctly

## [0.10.0] - 2021-02-10
### Added
- Config files can be defined with absolute paths. - Thanks to @FoxAmes
- Support for >= 1.1.14 factorio saves - Thanks to @knoxfighter
- Setting in `info.json` to allow usage without ssl/tls - Thanks to @knoxfighter

### Changed
- Rework of the authentication, to have a bit more security. - Thanks to @knoxfighter
- Changed from leveldb to sqlite3 as backend database. - Thanks to @knoxfighter
- generate new random passwords, if no exist, or if they are "factorio". - Thanks to @knoxfighter
- Use "OpenFactorioServerManager" instead of "mroote" as go package name. - Thanks to @mroote
- Disable mods-page, while server is running - Thanks to @knoxfighter
- Renamed GO-package from `mroote` to `OpenFactorioServerManager` to match git repo - Thanks to @mroote

### Fixed
- old factorio versions depended by mods always shown as compatible - Thanks to @knoxfighter
- Crosscompilation with mingw-w64 on linux. (Broke with sqlite3) - Thanks to @knoxfighter
- Crash on async writing to websocket room array. - Thanks to @knoxfighter

## [0.9.0] - 2021-01-07
### Added
- Autostart factorio, when starting the server-manager - Thanks to @Psychomantis71

### Changed
- Complete rework of the UI - Thanks to @jannaahs
- Backend is refactored and improved - Thanks to @knoxfighter and @jannaahs
- Rework of the docker image, so it allows easy updating of factorio - Thanks to @ita-sammann

### Fixed
- Console page is now working correctly - Thanks to @jannaahs
- Mod Search fixed by new implementation, which does not rely on the search endpoint of the mod portal - Thanks to @jannaahs
- Listen on port 80, previously port 8080 was used. Can be changed with `--port <port>`
- Update version numbers in Docker containers

## [0.8.2] - 2020-01-08
Many bugfixes and a few small features in this release.
- Adds a flag for a custom glibc version, required on some distros such as CentOS
- bugfixes with file handling
- UI fixes and improvements
- CI bug fixes and build improvements
- and more bugfixes

Special thanks to @knoxfighter for all the contributions.

### Added
- Support for 0.17 server-adminlist.json
- Support for custom glibc location (RHEL/CENTOS)

### Changed
- Use bootstrap-fileinputs for savefile upload
- Login-Page uses bootstrap 4

### Fixed
- Login Page Design
- Sweetalert2 API changes
- allow_commands not misinterpreted as boolean anymore
- Fixed some filepaths on windows
- Fixed hardcoded Settings Path
- Fixed Upgrading, Removing Mods on Windows results in error

## [0.8.1] - 2019-03-01
### Fixed
- Fixed redirect, when not logged in
- Fixed login page completely white

## [0.8.0] - 2019-02-27
This release contains many bug fixes and features. Thanks to @knoxfighter @sean-callahan for the contributions!
- Fixes error in Factorio 0.17 saves
- Refactors and various bug fixes

## [0.7.5] - 2018-08-08
## Fixed
- fixes crash when mods have no basemodversion defined

## [0.7.4] - 2018-08-04
- Ability to auto download mods used in a save file courtesy @knoxfighter
- Fix bug in mod logging courtesy @c0nnex

## [0.7.3] - 2018-06-02
- Fixes fields in the settings dialog unable to be set to false. Courtesy @winadam.
- Various bugfixes in the mod settings page regarding version compatability. Courtesy @knoxfighter.

## [0.7.2] - 2018-05-02
### Fixed
- Fixes an error when searching in the mod portal.

## [0.7.1] - 2018-02-11
### Fixed
- Fixes an error in the configuration form where some fields were not editable.

## [0.7.0] - 2018-01-21
- Rewritten mods section now supporting installing mods directly from the Factorio mod portal and many other features courtesy @knoxfighter
- Various bug fixes

## [0.6.1] - 2017-12-22
- Adds the ability to specify the IP address for the Factorio game server to bind too.
- Updates the --rcon-password flag
- Small fixes

## [0.6.0] - 2017-01-25
This release adds a console feature using rcon to send commands and chat from the management interface.

## [0.5.2] - 2016-11-01
This release moves the server-settings.json config file. It will now save the file in the factorio/config directory.

## [0.5.1] - 2016-10-31
- Fixed bug where server-settings.json file is overwritten with default settings
- Started adding UI for editing the server-settings.json file

## [0.5.0] - 2016-10-11
- This release adds beta support for Windows users.
- Various updates for Factorio 0.14 are also included.

## [0.4.3] - 2016-09-15
This release has some small bug fixes in order to support Factorio server 0.14.
- Made the --latency-ms optional as it is removed in version 0.14
- Improved some error handling messages when starting the server.

## [0.4.2] - 2016-07-13
This release fixes a bug with Factorio 0.13 where the full path for save files must be specified when launching the server.

## [0.4.1] - 2016-05-15
This release fixes a bug where the UI reports an error when the Factorio Server was successfully started.

## [0.4.0] - 2016-05-15
### New features
- Abillity to create modpacks for easy distribution of mods
- Multiple users are now supported, create and delete users in the settings menu

### Features
- Allows control of the Factorio Server, starting and stopping the Factorio binary.
- Allows the management of save files, upload, download and delete saves.
- Manage installed mods, upload new ones, delete uneeded mods. Enable or disable individual mods.
- Allow viewing of the server logs and current configuration.
- Authentication for protecting against unauthorized users
- Available as a Docker container
- Abillity to create modpacks for easy distribution of mods
- Multiple users are now supported, create and delete users in the settings menu

## [0.3.1] - 2016-05-03
### Fixed
Fixes bug in #24 where Docker container cannot find conf.json file.

## [0.3.0] - 2016-05-01
### New features
- This release adds an authentication feature in Factorio Server Manager.
- Now able to be installed as a Docker container.
- Admin user credentials are configured in the conf.json file included in the release zip file.

### Features
- Allows control of the Factorio Server, starting and stopping the Factorio binary.
- Allows the management of save files, upload, download and delete saves.
- Manage installed mods, upload new ones, delete uneeded mods. Enable or disable individual mods.
- Allow viewing of the server logs and current configuration.
- Authentication for protecting against unauthorized users
- Available as a Docker container

## [0.2.0] - 2016-04-27
This release adds the ability to control the Factorio server. Allows stopping and starting of the server binary with advanced options.

### Features
- Allows control of the Factorio Server, starting and stopping the Factorio binary.
- Allows the management of save files, upload, download and delete saves.
- Manage installed mods, upload new ones, delete uneeded mods. Enable or disable individual mods.
- Allow viewing of the server logs and current configuration.

## [0.1.0] - 2016-04-25
First release of Factorio Server Manager

### Features
- Managing save files, create, download, delete saves
- Managing installed mods
- Factorio log tailing
- Factorio server configuration viewing
