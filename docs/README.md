# Factorio Server Manager documentation

These pages live in the repository so they can be improved with pull requests.

| Page | Content |
|---|---|
| [Installation](installation.md) | Linux, Windows and Docker |
| [Configuration reference](configuration.md) | Every `conf.json` key, environment variable and CLI flag |
| [Authentication](authentication.md) | Local users, reverse proxy login, no login, HTTPS |
| [Mods](mods.md) | Mod portal, uploads, mod packs, Space Age, loading mods from a save |
| [Saves](saves.md) | Upload, download, create, save under a new name |
| [Server control](server-control.md) | Start/stop, bind address and port, autostart, auto-restart |
| [Docker](docker.md) | Volumes, `PUID`/`PGID`, `TZ`, upgrading, proxies |
| [Building from source](building.md) | Go, Node, Windows notes, release bundles |
| [Translations](translations.md) | Adding a language, the key check |
| [FAQ](faq.md) | Lost password, systemd, Traefik IP bans, common errors |

Documentation is checked in CI (`npm run test:docs`): every setting in `src/bootstrap/config.go` must be listed in
[configuration.md](configuration.md) and relative links must resolve.
