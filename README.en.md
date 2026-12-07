# OFCL Launcher & Online

[简体中文](README.md) · [日本語](README.ja.md) · [Français](README.fr.md) · [Русский](README.ru.md)

OFCL provides the RF4 client entry points: the local server control center, open-source launcher, multiplayer connection, and client diagnostics. Server simulation, database migrations, protocol implementation, gameplay logic, and the administration console are maintained in [rf4_server_simulator](https://github.com/OpenFisherCommunity/rf4_server_simulator).

> This repository does not contain the game itself and no longer contains or builds the server.

**Players should download the complete [rf4ss Windows package](https://github.com/OpenFisherCommunity/rf4_server_simulator/releases/latest).** rf4ss Release and Preview builds automatically embed the latest OFCL tools for their matching channel, so the extracted package is ready to use. OFCL releases only provide the latest standalone client-tool bundle.

## Components

| Program | Responsibility |
| --- | --- |
| `cmd/launcher` | Supervises rf4ss `seed.exe`, `gameserver.exe`, `gateway.exe`, and `admin.exe`; provides the control center, logs, hosts switching, and game startup. |
| `cmd/join` | Open-source sign-in and multiplayer launcher for signed server configuration, certificates, sign-in, `Session.dat`, local port 443 proxying, client-file checks, and diagnostics. |
| `internal/joinconfig` | Signed client/server configuration contract. |

The launcher uses the process boundary to call rf4ss. It does not link server Go packages or read the server database.

## Usage

### Join an existing server

Run `bin/join.exe` from the release package, then enter the server address, account, and password. The launcher verifies the signed server configuration, installs the current HTTPS certificate, and connects the client to the target server.

The sign-in window supports Simplified Chinese, English, Japanese, French, and Russian. The selected language is stored in `join.json`; `--lang <code>` and `RF4_JOIN_LANG` override the saved value.

### Local server

1. Download and extract the rf4ss Windows package.
2. Double-click `启动服务器.cmd`; use `加入服务器.cmd` when the client launcher is needed.
3. Open `http://127.0.0.1:9500` for first-run setup and game-path configuration.

The package already contains `bin\launcher.exe`, `bin\join.exe`, `bin\join-config-key.exe`, and a `bin\join.json` trusted by the local server. The launcher runs `seed.exe`, then starts `gameserver.exe`, `gateway.exe`, and `admin.exe` in order.

## Development

```powershell
go test ./...
go vet ./...
go build ./...
.\build.ps1
```

Artifacts are written to `bin/launcher.exe`, `bin/join.exe`, and `bin/join-config-key.exe`. Build only the latest standalone client-tool package with `.\tools\package-launcher.ps1 -Zip`; it never downloads or combines rf4ss.

## Boundaries

- Change protocol, server accounts, database, gameplay, administration, or static data in rf4ss through a separate PR.
- Change the launcher, multiplayer connection, client diagnostics, server process supervision, or control center in this repository.
- Preserve original commit authorship when moving server-side work to rf4ss.
- OFCL publishes only the latest client-tool bundle; rf4ss embeds it automatically in full Release/Preview packages.

## License

Licensed under the [MIT License](LICENSE). Intended for local play, learning, research, and trusted LAN use.
