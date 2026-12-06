# OFCL Launcher & Online

[简体中文](README.md) · [English](README.en.md) · [日本語](README.ja.md) · [Русский](README.ru.md)

OFCL fournit les points d’entrée client de RF4 : centre de contrôle du serveur local, lanceur open source, connexion multijoueur et diagnostic client. Le simulateur serveur, les migrations de base de données, le protocole, le gameplay et la console d’administration sont maintenus dans [rf4_server_simulator](https://github.com/OpenFisherCommunity/rf4_server_simulator).

> Ce dépôt ne contient pas le jeu et ne contient ni ne compile plus le serveur.

## Composants

| Programme | Responsabilité |
| --- | --- |
| `cmd/launcher` | Supervise `seed.exe`, `gameserver.exe`, `gateway.exe` et `admin.exe` de rf4ss ; fournit le centre de contrôle, les journaux, le basculement hosts et le lancement du jeu. |
| `cmd/join` | Lanceur de connexion open source : configuration serveur signée, certificats, connexion, `Session.dat`, proxy local sur le port 443, contrôle des fichiers client et diagnostic. |
| `internal/joinconfig` | Contrat de configuration signée partagé par le client et le serveur. |

Le lanceur appelle rf4ss via une frontière de processus. Il ne lie pas les paquets Go du serveur et ne lit pas sa base de données.

## Utilisation

### Rejoindre un serveur existant

Exécutez `bin/join.exe` depuis le paquet de distribution, puis saisissez l’adresse du serveur, le compte et le mot de passe. Le lanceur vérifie la configuration signée, installe le certificat HTTPS actuel et connecte le client.

La fenêtre de connexion prend en charge le chinois simplifié, l’anglais, le japonais, le français et le russe. La langue choisie est enregistrée dans `join.json` ; `--lang <code>` et `RF4_JOIN_LANG` remplacent la valeur enregistrée.

### Serveur local

1. Téléchargez et extrayez le paquet serveur Windows rf4ss.
2. Placez `bin/launcher.exe` d’OFCL dans le dossier `bin` du paquet serveur.
3. Lancez `launcher.exe`, puis ouvrez `http://127.0.0.1:9500`.

Le lanceur exécute d’abord `seed.exe`, puis démarre `gameserver.exe`, `gateway.exe` et `admin.exe` dans cet ordre. La console d’administration reste accessible via `/admin/`.

## Développement

```powershell
go test ./...
go vet ./...
go build ./...
.\build.ps1
```

Les artefacts sont `bin/launcher.exe` et `bin/join.exe`.

## Limites

- Les modifications de protocole, comptes serveur, base de données, gameplay, administration ou données statiques doivent être proposées à rf4ss dans une PR séparée.
- Le lanceur, la connexion multijoueur, le diagnostic client, la supervision des processus serveur et le centre de contrôle sont modifiés ici.
- Conservez l’auteur d’origine lors du déplacement de travaux côté serveur.

## Licence

Distribué sous [licence MIT](LICENSE). Destiné au jeu local, à l’apprentissage, à la recherche et à une utilisation sur un réseau local de confiance.
