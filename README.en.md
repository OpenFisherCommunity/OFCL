# OFCL Launcher & Online

[简体中文](README.md) · [日本語](README.ja.md) · [Français](README.fr.md) · [Русский](README.ru.md)

OFCL provides the RF4 client entry points: the local server control center, open-source launcher, multiplayer connection, and client diagnostics. Server simulation, database migrations, protocol implementation, gameplay logic, and the administration console are maintained in [rf4_server_simulator](https://github.com/OpenFisherCommunity/rf4_server_simulator).

> This repository does not contain the game itself and no longer contains or builds the server.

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

1. Download and extract the rf4ss Windows server package.
2. Place OFCL `bin/launcher.exe` in the server package's `bin` directory.
3. Run `launcher.exe`, then open `http://127.0.0.1:9500`.

The launcher first runs the adjacent `seed.exe`, then starts `gameserver.exe`, `gateway.exe`, and `admin.exe` in order. The administration console remains available through `/admin/`.

## Development

```powershell
go test ./...
go vet ./...
go build ./...
.\build.ps1
```

Artifacts are written to `bin/launcher.exe` and `bin/join.exe`.

## Boundaries

- Change protocol, server accounts, database, gameplay, administration, or static data in rf4ss through a separate PR.
- Change the launcher, multiplayer connection, client diagnostics, server process supervision, or control center in this repository.
- Preserve original commit authorship when moving server-side work to rf4ss.

## License

Licensed under the [MIT License](LICENSE). Intended for local play, learning, research, and trusted LAN use.
