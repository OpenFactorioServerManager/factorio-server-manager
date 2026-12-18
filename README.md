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

## Quick start

```
# Docker (map the volumes!)
docker run -d --name ofsm -p 80:80 -p 34197:34197/udp \
  -v fsm-data:/opt/fsm-data -v factorio-saves:/opt/factorio/saves \
  -v factorio-mods:/opt/factorio/mods -v factorio-config:/opt/factorio/config \
  ofsm/ofsm:latest

# Linux / Windows: unpack a release, then
./factorio-server-manager --dir /path/to/factorio --port 8080
```

The first start generates an `admin` password and prints it in the log.

## Documentation

Everything lives in [docs/](docs/README.md) and can be improved with pull requests:

* [Installation](docs/installation.md) (Linux, Windows, Docker)
* [Configuration reference](docs/configuration.md): `conf.json`, `FSM_*` environment variables and flags. Precedence: defaults < `conf.json` < environment < flags
* [Authentication and HTTPS](docs/authentication.md), [Mods](docs/mods.md), [Saves](docs/saves.md), [Server control](docs/server-control.md)
* [Docker](docs/docker.md), [Building from source](docs/building.md), [Translations](docs/translations.md)
* [FAQ](docs/faq.md): lost password, systemd, proxies, common errors

## Translations
The web UI is translated with i18next (English, Russian). See [docs/translations.md](docs/translations.md) to add a language.

## Contributing
1. Fork it!
2. Checkout the develop branch, only use that as a base: `git checkout develop`
2. Create your feature branch: `git checkout -b my-new-feature`
3. Commit your changes: `git commit -am 'Add some feature'`
4. Add your changes in a human readable way into CHANGELOG.md (see also [building](docs/building.md))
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
