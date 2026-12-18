# Mods

The *Mods* page manages the mods directory (`mods_dir`) and mod packs. It is read-only while the game runs.

## Space Age or vanilla (Factorio 2.0)

For Factorio 2.0 the *Game content* box switches between **Space Age** and **Vanilla**. Space Age enables the
`space-age`, `quality` and `elevated-rails` DLC mods in `mod-list.json`, vanilla disables them. Factorio 1.1 has no DLC and
the switch is hidden. The DLC mods ship with the game and are never downloaded from the mod portal.

## Mod portal login

Downloading mods needs your factorio.com account (game ownership is verified). The login form is part of the mod portal dialog:

1. Enter your factorio.com user name and password.
2. If the account has e-mail verification enabled, factorio.com mails you a code and the manager asks for it.
   Enter the code to finish the login. (Accounts without it log in directly.)
3. Only a token is kept: the manager stores the user name and the token in `factorio.auth`
   (`factorio_credentials_file`), **not your password**. *Logout* deletes the token.

Login errors are shown as returned by factorio.com. Installing from the mod portal and *Load Mods from Save* both need this login.
first.

## Installing and updating

* *Install Mod* searches the mod portal, lets you choose a version and installs it with its dependencies.
* *Upload Mod* adds `.zip` mods from your computer, also `mod-settings.dat` and `mod-list.json`.
  Uploads are limited by `max_upload_size` ([configuration](configuration.md)).
* *Update all*, *Download all* (zip of all mods) and *Delete all* work on the whole directory.
* Each mod can be enabled/disabled, which edits `mod-list.json`.

## Load Mods from a save

On the *Saves* page, *Load Mods from Save* reads the list of mods a save was created with and installs exactly those
versions from the mod portal (login required).

* **It deletes all currently installed mods first.** A confirmation dialog warns about it.
* DLC mods (`base`, `space-age`, `quality`, `elevated-rails`) are skipped.
* The result lists each mod as *installed*, *skipped* or *failed* with details; failed mods can be fixed by hand.
* The save must be a Factorio 1.1.14+ save.

## Mod packs

A mod pack is a stored snapshot of the mods directory. *Add ModPack with current installed Mods* creates one,
*Load ModPack* replaces the installed mods with it (after a confirmation). Packs live in `mod_pack_dir`
(`/opt/fsm-data/mod_packs` in Docker, so they survive upgrades).
