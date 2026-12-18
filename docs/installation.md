# Installation

You need a Factorio **headless/standalone server** (or a normal Factorio install) on the same machine. The manager
starts and stops the game binary and edits its saves, mods and settings. Download Factorio from
<https://factorio.com/download> (headless: <https://factorio.com/download#headless>).

Release bundles for Linux and Windows are on the
[releases page](https://github.com/OpenFactorioServerManager/factorio-server-manager/releases).
Docker users can skip to [Docker](#docker).

## Linux

1. Download and unpack the Factorio server, e.g. to `/opt/factorio`.
2. Download `factorio-server-manager-linux-<version>.zip` from the releases page and unpack it:
   ```
   unzip factorio-server-manager-linux-*.zip
   cd factorio-server-manager
   ```
3. Start it and point `--dir` at the Factorio directory (the one containing `bin/` and `data/`):
   ```
   ./factorio-server-manager --dir /opt/factorio --port 8080
   ```
   For a Steam install use `--dir ~/.steam/steam/steamapps/common/Factorio`.
4. Open <http://localhost:8080>.

The default web port is **80**, which needs root or `CAP_NET_BIND_SERVICE` on Linux; use `--port 8080` (or any port
above 1024) to run as a normal user.

On the first start the manager prints a generated password for the user `admin` in its output. Log in, change the
password under *User management* and read [Authentication](authentication.md). To start it at boot see the
[systemd example](faq.md#how-do-i-start-the-manager-at-boot-systemd).

Settings can be given as flags, environment variables or in `conf.json`; see the
[configuration reference](configuration.md).

## Windows

1. Download and unpack the Factorio server, e.g. to `C:\Factorio`.
2. Download `factorio-server-manager-windows-<version>.zip` and unpack it.
3. Open `cmd` or PowerShell in the unpacked folder and run:
   ```
   .\factorio-server-manager.exe --dir C:\Factorio --port 8080
   ```
4. Open <http://localhost:8080>. The generated `admin` password is printed in the console window.

On Windows set `--bin` if your binary is not `bin/x64/factorio` (e.g. `--bin bin\x64\factorio.exe`).
Allow the manager and Factorio through the Windows firewall (TCP for the web UI, UDP for the game port).

## Docker

```
docker run -d --name ofsm \
  -p 80:80 -p 34197:34197/udp \
  -v fsm-data:/opt/fsm-data \
  -v factorio-saves:/opt/factorio/saves \
  -v factorio-mods:/opt/factorio/mods \
  -v factorio-config:/opt/factorio/config \
  ofsm/ofsm:latest
```

The admin password is in `docker logs ofsm` on the first start. **Always map the volumes**, otherwise your login and
saves are lost when the container is removed. Details, compose files, `PUID`/`PGID`, HTTPS and upgrades:
[Docker](docker.md).

## Next steps

* Read [Authentication](authentication.md) before exposing the manager to the internet.
* Upload a save or create one on the *Saves* page, then start the server on the *Controls* page
  ([Server control](server-control.md)).
* Open the game port (UDP 34197 by default) in your firewall/router.
