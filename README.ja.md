# OFCL Launcher & Online

[简体中文](README.md) · [English](README.en.md) · [Français](README.fr.md) · [Русский](README.ru.md)

OFCL は RF4 のクライアント入口を担当します。ローカルサーバーのコントロールセンター、オープンソースランチャー、マルチプレイ接続、クライアント診断を提供します。サーバーシミュレーター、データベース移行、プロトコル、ゲームプレイ、管理画面は [rf4_server_simulator](https://github.com/OpenFisherCommunity/rf4_server_simulator) で管理します。

> このリポジトリにはゲーム本体は含まれず、サーバーのソースやビルドも含みません。

**通常のプレイヤーは [rf4ss Windows 完全パッケージ](https://github.com/OpenFisherCommunity/rf4_server_simulator/releases/latest) をダウンロードしてください。** rf4ss の Release/Preview は対応する最新 OFCL ツールを自動的に同梱するため、展開後すぐに起動できます。OFCL の Release は最新のクライアントツール単体版のみを提供します。

## 構成

| プログラム | 役割 |
| --- | --- |
| `cmd/launcher` | rf4ss の `seed.exe`、`gameserver.exe`、`gateway.exe`、`admin.exe` を監督し、コントロールセンター、ログ、hosts 切替、ゲーム起動を提供します。 |
| `cmd/join` | 署名済みサーバー設定、証明書、ログイン、`Session.dat`、ローカル 443 プロキシ、クライアントファイル確認、診断を担当するオープンソース参加ランチャーです。 |
| `internal/joinconfig` | クライアントとサーバーで共有する署名設定契約です。 |

launcher はプロセス境界を通して rf4ss を呼び出し、サーバーの Go パッケージやデータベースには接続しません。

## 使い方

### 既存サーバーへ参加

配布パッケージの `bin/join.exe` を実行し、サーバーアドレス、アカウント、パスワードを入力します。署名済み設定を検証し、HTTPS 証明書をインストールしてクライアントを接続します。

ログイン画面は簡体字中国語、英語、日本語、フランス語、ロシア語に対応します。選択した言語は `join.json` に保存され、`--lang <code>` または `RF4_JOIN_LANG` で上書きできます。

### ローカルサーバー

1. rf4ss の Windows パッケージを展開します。
2. `启动服务器.cmd` をダブルクリックします。参加ランチャーが必要な場合は `加入服务器.cmd` を使用します。
3. `http://127.0.0.1:9500` を開き、初回設定とゲームパスを完了します。

パッケージには `bin\launcher.exe`、`bin\join.exe`、`bin\join-config-key.exe` と、ローカルサーバーを信頼する `bin\join.json` が含まれます。launcher は `seed.exe` の後、`gameserver.exe`、`gateway.exe`、`admin.exe` の順に起動します。

## 開発

```powershell
go test ./...
go vet ./...
go build ./...
.\build.ps1
```

成果物は `bin/launcher.exe`、`bin/join.exe`、`bin/join-config-key.exe` です。最新のクライアントツール単体パッケージは `.\tools\package-launcher.ps1 -Zip` で作成し、rf4ss の取得や結合は行いません。

## 境界

- プロトコル、サーバーアカウント、データベース、ゲームプレイ、管理画面、静的データは rf4ss に別 PR として提出します。
- ランチャー、マルチプレイ接続、クライアント診断、サーバープロセス監督、コントロールセンターはこのリポジトリで変更します。
- サーバー側の作業を移すときは元のコミット作者を保持します。
- OFCL は最新のクライアントツール一式のみを公開し、完全版には rf4ss の Release/Preview が自動的に同梱します。

## ライセンス

[MIT License](LICENSE) で提供されます。ローカルプレイ、学習、研究、信頼できる LAN での利用を目的とします。
