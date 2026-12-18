# Saves

The *Saves* page manages the files in the `saves` directory of the Factorio installation (`<factorio_dir>/saves`).

* **Upload**: upload one or more `.zip` saves. The size is limited by `max_upload_size` (default 1024 MB,
  [configuration](configuration.md)); larger uploads are rejected with HTTP 413.
* **Download / delete**: per save. Deleting cannot be undone.
* **Create**: creates a new map with the *Create save* button. Factorio generates the map.
* **Save under a new name** (while the server runs): saves the running game via RCON (`/server-save`). Needs the RCON
  settings of `conf.json` to be intact (`rcon_port`, `rcon_pass`).
* **Load Mods from Save**: installs the mods a save needs, see [Mods](mods.md#load-mods-from-a-save).

The server always starts with the **latest save** (most recently modified) unless you pick one on the *Controls* page.
Save names may not contain path separators; the manager rejects anything that would leave the `saves` directory.

Saves from Factorio 1.1.14 and later (including 2.0 / Space Age) can be read for the *Load Mods from Save* feature.
