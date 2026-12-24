# Server control

The *Controls* page starts, stops and kills the Factorio server and shows its status and version. The game output
is visible on the *Console* page (also written to `factorio-server-console.log`, `console_log_file`).

## Starting

Pick a save (the latest save is the default), the bind address and the port, then press *Start*.

* **Game port** is UDP and must be between **1024 and 65535**. Lower ports are privileged. A start request with another
  port is rejected. An invalid `factorio_port` in `conf.json` is ignored with a warning (34197 is used); an invalid
  `--game-port` / `FSM_FACTORIO_PORT` stops the manager with an error.
* **Bind IP** (`--game-bind-address`, default `0.0.0.0` = all interfaces) is the address of the *game*, not of the web UI
  (that is `--host`).
* The address and port of the last start are written to `factorio_ip` / `factorio_port` in `conf.json` and prefilled
  next time. With `--game-port-lock` the game always uses `factorio_port` and the UI cannot change it.
* The game is started with `--mod-directory` set to the manager's mods directory.

A start request while another start is in progress gets HTTP 409 (a running server: 423). If the Factorio process is
not up after 4 seconds the request gets HTTP 202 and the start goes on.

## Autostart

`autostart` (`--autostart true`, `FSM_AUTOSTART=true`) starts the game with the latest save when the manager boots, using the
remembered (or default) bind address and port.

## Auto-restart after a crash

`auto_restart` (`--auto-restart true`, `FSM_AUTO_RESTART=true`) restarts the game with the latest save when it exits
with an error **without being stopped by a user**.

* The delay doubles with every crash in a row: 5 s, 10 s, 20 s, ... at most 5 minutes.
* After `auto_restart_max_attempts` restarts in a row (default 5, `conf.json` only) it gives up.
* A run of 10 minutes or longer resets the counter.
* Stopping or killing the server in the UI never triggers a restart, and a scheduled restart can be cancelled there.

## Stop and kill

*Stop* asks Factorio to save and exit. *Kill* ends the process immediately and can lose progress. On Windows, stop
waits for the game to finish writing the save.

When the manager itself is stopped (SIGTERM, Ctrl+C, SIGHUP; not on Windows services or a closed console window) it
stops the game first and waits up to 50 seconds for it to save.

## RCON

The manager talks to the game through RCON on `rcon_port` (random 40000-45000 if unset) with `rcon_pass`
(generated on first start). It is only used locally; do not publish the port.

## Mods are locked while the server runs

The mods page is read-only while the game is running (*Changing mods is disabled while the server is running*).
