# Building from source

## Requirements

* **Go 1.26 or newer** (`go.mod` declares `go 1.26.0`)
* **Node.js 20 or newer** with npm (CI uses 22)
* `make` and `zip` for the release bundle

## Build and run

```
git clone https://github.com/OpenFactorioServerManager/factorio-server-manager.git
cd factorio-server-manager
make                 # UI bundle + backend + zip for your OS in build/
make gen_release     # Linux and Windows zips in build/
```

`make` runs `npm install && npm run build` (output in `app/`) and `go build` in `src/`. The zip contains the binary, `app/`
and `conf.json` (from `conf.json.example`). Cross compiling Windows from Linux needs no C compiler.

For development build the pieces separately:

```
npm install
npm run watch                # rebuild the UI on changes (dev: npm run dev)
cd src && go build -o ../factorio-server-manager-dev . && cd ..
cp conf.json.example conf.json
./factorio-server-manager-dev --dir /path/to/factorio --port 8080
```

The manager serves the UI from `./app/` relative to its working directory, so start it from the repository root.

## Tests

```
cd src && go test ./... -test.short       # Go tests (full suite needs factorio.com credentials)
npm test                                   # translation key check
npm run test:docs                          # documentation checks
bash docker/tests/entrypoint_test.sh       # docker entrypoint (needs bash and jq)
```

Go tests write generated secrets into their configuration: copy the example first (`cp conf.json.example conf.json`).

## Windows

1. Install Go (<https://go.dev/dl/>), Node.js LTS (<https://nodejs.org/>) and Git.
2. In PowerShell:
   ```
   git clone https://github.com/OpenFactorioServerManager/factorio-server-manager.git
   cd factorio-server-manager
   npm install
   npm run build
   cd src
   go build -o ..\factorio-server-manager.exe .
   cd ..
   .\factorio-server-manager.exe --dir C:\Factorio --port 8080
   ```
3. `make` is optional; use WSL, Git Bash or the steps above if it isn't installed.

## Release bundles in a container

`docker/Dockerfile-build` builds the Linux and Windows zips without installing Go/Node/zip locally:

```
DOCKER_BUILDKIT=1 docker build --no-cache -f docker/Dockerfile-build -t ofsm-build --target=build -o dist .
```

The zips are written to `./dist`. Use Docker 20 or newer.

## Contributing

Branch from `develop`, add a line to `CHANGELOG.md`, open the pull request against `develop`. If you change a setting in
`src/bootstrap/config.go`, document it in [configuration.md](configuration.md) (CI checks it).
