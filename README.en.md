# OFCL Launcher & Online

> **Legacy versions and migration**
>
> RF4 Hub now maintains the sign-in, connection diagnostics and service management components. For a new installation, download Hub and run `RF4Hub.exe`. To keep an existing save, shut down the old server, back it up and follow the migration guide. The instructions below apply to legacy OFCL installations.
>
> [Download RF4 Hub](https://github.com/OpenFisherCommunity/RF4_HUB/releases/latest) · [Migrate saves](https://github.com/OpenFisherCommunity/RF4_HUB/blob/main/docs/migration-from-ofcl.md) · [Report an issue in Hub](https://github.com/OpenFisherCommunity/RF4_HUB/issues)

[简体中文](README.md) · [Français](README.fr.md) · [Русский](README.ru.md)

OFCL provides two Windows tools for local RF4 play and trusted LANs. The **player launcher** signs you in, checks the connection and starts the game. The **control center** manages local server processes, logs and access to the admin panel.

[Full Windows bundle](https://github.com/OpenFisherCommunity/rf4_server_simulator/releases/latest) · [Standalone OFCL tools](https://github.com/OpenFisherCommunity/OFCL/releases) · [Launcher guide](docs/join-exe.md) · [Discord and QQ](https://github.com/OpenFisherCommunity/.github/blob/main/profile/README.md#community)

## Choose how to start

Bring your own **RF4 4.0.25034** client. The full server bundle includes OFCL and a matching `bin\join.json`. The standalone tools cannot host a game on their own.

| Your setup | What to do |
| --- | --- |
| Play locally or host a LAN game | Extract the [server bundle](https://github.com/OpenFisherCommunity/rf4_server_simulator/releases/latest). Run `启动服务器.cmd` and wait for the [control center](http://127.0.0.1:9500/). To play on that PC, run `加入服务器.cmd` and use `127.0.0.1:443`. |
| Join a friend | Run only `加入服务器.cmd`. Choose **LAN mode** and enter the address, port and player account provided by the host. |
| Use [RF4 Hub](https://github.com/OpenFisherCommunity/RF4_HUB) | Start the environment in Hub. When OFCL opens, check the client path for that environment. Leave the server startup to Hub. |

Use the `.cmd` shortcuts in the full bundle. The current source and recent previews name the player launcher `bin\RF4 开源版启动器.exe`. Older bundles may call it `bin\join.exe`. Follow the enclosed `快速开始.txt` for your version.

## Sign in and troubleshoot

1. Select `rf4_x64.exe` and sign in with a **player account**. The host can create one in the [admin panel](http://127.0.0.1:9500/admin/). Admin credentials are separate.
2. OFCL checks the signed server configuration and certificate, then prepares the hosts file, game session and local proxy as needed. Windows may request administrator permission. Keep the launcher open while playing. Closing it stops the proxy and any local services it manages.
3. If you cannot connect, run **Diagnostics** and check the address, port and client path. To undo local connection settings, exit the game and choose **Restore Official**. Remove account details, tokens and personal paths before [reporting an issue](https://github.com/OpenFisherCommunity/RF4_HUB/issues). Never share a used installation directory.

**Connection messages.** Recent builds distinguish an unreachable gateway from a certificate failure. LAN mode also supports trusted virtual LANs and custom ports. When the server reports a temporary ban, the launcher shows the reason and expiry time.

**Language.** The launcher supports Simplified Chinese, English, French and Russian. With a compatible gateway, pick a language and launch once to save the game region for that player. Automatic Windows language detection leaves the account preference intact. [Language and region options](docs/join-exe.md#界面语言与游戏区域)

**Upgrading the full bundle.** Stop the server and back it up. Copy the entire old `data/` directory before the new version’s first start. Keep the new `server_data/` and leave `-wal` and `-shm` files intact. [Upgrade and recovery](docs/upgrade.md)

## Development

[`cmd/join`](cmd/join/) handles sign-in, `Session.dat`, the local port 443 proxy and diagnostics. [`cmd/launcher`](cmd/launcher/) runs `seed.exe` and supervises `gameserver.exe`, `gateway.exe` and `admin.exe`. See [`internal/joinconfig`](internal/joinconfig/) for the signed configuration contract. [rf4_server_simulator](https://github.com/OpenFisherCommunity/rf4_server_simulator) maintains gameplay, accounts, storage and the admin panel.

Run these commands from the repository root with Go 1.27.3 or later.

```powershell
go test ./...
go vet ./...
go build ./...
.\build.ps1
```

`.\tools\package-launcher.ps1 -Zip` packages the client tools only. Run the Playwright tests when changing the control center UI.

[Contributing](CONTRIBUTING.md) · [Architecture](docs/architecture.md) · [Packaging](docs/packaging.md) · [MIT License](LICENSE)
