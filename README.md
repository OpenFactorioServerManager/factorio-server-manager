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
| `--config` | `FSM_FACTORIO_CONFIG_FILE` | `config_file` | `config/config.ini` |
| `--max-upload` (MB) | `FSM_MAX_UPLOAD` | `max_upload_size` (x100000, bytes) | `20` |
| `--bin` | `FSM_BINARY` | `factorio_binary` | `bin/x64/factorio` |
| `--rcon-port` | `FSM_RCON_PORT` | `rcon_port` | random 40000-45000 |
| `--autostart` | `FSM_AUTOSTART` | `autostart` | `false` |
| `--mod-pack-dir` | `FSM_MODPACK_DIR` | `mod_pack_dir` | `./mod_packs` |
| `--glibc-custom` | `FSM_GLIBC_CUSTOM` | - | `false` |
| `--glibc-loc` | `FSM_GLIBC_LOCATION` | - | `/opt/glibc-2.18/lib/ld-2.18.so` |
| `--glibc-lib-loc` | `FSM_GLIBC_LIB` | - | `/opt/glibc-2.18/lib` |

Boolean values (`autostart`) accept `true`/`false`/`1`/`0`. With `autostart` enabled, the Factorio server
is started with the latest save when the manager boots. In Docker, extra arguments after the image name
are passed to the manager, e.g. `docker run ... IMAGE --autostart true`.
`secure` (`conf.json` only, default `false`) marks session cookies as Secure; enable it only when serving over HTTPS.
See `conf.json.example` for the remaining `conf.json`-only keys.

## [Installation and Usage](https://github.com/OpenFactorioServerManager/factorio-server-manager/wiki/Installation-and-Usage)

## [Development](https://github.com/OpenFactorioServerManager/factorio-server-manager/wiki/Development)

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
