# OFCL Launcher & Online

> **Anciennes versions et migration**
>
> RF4 Hub assure désormais la maintenance des composants de connexion, de diagnostic et de gestion du serveur. Pour une nouvelle installation, téléchargez Hub et lancez `RF4Hub.exe`. Pour conserver votre progression, arrêtez l’ancien serveur, sauvegardez-le et suivez le guide de migration. Les instructions ci-dessous concernent les anciennes installations OFCL.
>
> [Télécharger RF4 Hub](https://github.com/OpenFisherCommunity/RF4_HUB/releases/latest) · [Migrer les sauvegardes](https://github.com/OpenFisherCommunity/RF4_HUB/blob/main/docs/migration-from-ofcl.md) · [Signaler un problème dans Hub](https://github.com/OpenFisherCommunity/RF4_HUB/issues)

[简体中文](README.md) · [English](README.en.md) · [Русский](README.ru.md)

OFCL fournit deux outils Windows pour jouer à RF4 en local ou sur un réseau local de confiance. Le **lanceur** gère la connexion, le diagnostic et le démarrage du jeu. Le **centre de contrôle** permet de gérer les services locaux, de consulter les journaux et d’ouvrir le panneau d’administration.

[Archive Windows complète](https://github.com/OpenFisherCommunity/rf4_server_simulator/releases/latest) · [Outils OFCL seuls](https://github.com/OpenFisherCommunity/OFCL/releases) · [Guide du lanceur](docs/join-exe.md) · [Discord et QQ](https://github.com/OpenFisherCommunity/.github/blob/main/profile/README.md#community)

## Choisir le mode de jeu

Vous devez disposer du client **RF4 4.0.25034**. L’archive complète du serveur comprend OFCL et le fichier `bin\join.json` correspondant. Les outils seuls ne permettent pas d’héberger une partie.

| Situation | Marche à suivre |
| --- | --- |
| Jouer en local ou héberger une partie | Extrayez [l’archive du serveur](https://github.com/OpenFisherCommunity/rf4_server_simulator/releases/latest). Lancez `启动服务器.cmd` et attendez que le [centre de contrôle](http://127.0.0.1:9500/) soit prêt. Pour jouer sur le même PC, exécutez `加入服务器.cmd` avec l’adresse `127.0.0.1:443`. |
| Rejoindre un ami | Exécutez uniquement `加入服务器.cmd`. En mode réseau local, saisissez l’adresse, le port et les identifiants de joueur fournis par l’hôte. |
| Utiliser [RF4 Hub](https://github.com/OpenFisherCommunity/RF4_HUB) | Démarrez l’environnement dans Hub. À l’ouverture d’OFCL, vérifiez le chemin du client choisi. Hub se charge du serveur. |

Utilisez les raccourcis `.cmd` de l’archive complète. Le code actuel et les aperçus récents utilisent `bin\RF4 开源版启动器.exe`. Les anciennes versions peuvent encore contenir `bin\join.exe`. Consultez le fichier `快速开始.txt` fourni avec votre version.

## Connexion et dépannage

1. Sélectionnez `rf4_x64.exe` et connectez-vous avec un **compte joueur**. L’hôte peut en créer un dans le [panneau d’administration](http://127.0.0.1:9500/admin/). Le compte administrateur est distinct.
2. OFCL vérifie la configuration signée et le certificat, puis prépare le fichier hosts, la session de jeu et le proxy local si nécessaire. Windows peut demander une autorisation. Gardez le lanceur ouvert pendant la partie. Sa fermeture arrête le proxy et les services locaux qu’il gère.
3. En cas d’échec, ouvrez « Diagnostic » et vérifiez l’adresse, le port et le chemin du jeu. Pour annuler les réglages locaux, quittez le jeu et choisissez « Rétablir l’officiel ». Avant de [signaler un problème](https://github.com/OpenFisherCommunity/RF4_HUB/issues), masquez les identifiants, jetons et chemins personnels. Ne partagez jamais votre dossier d’installation après utilisation.

**Messages de connexion.** Les versions récentes distinguent une passerelle inaccessible d’un échec de vérification du certificat. Le mode réseau local accepte aussi les réseaux locaux virtuels de confiance et les ports personnalisés. En cas d’exclusion temporaire, le lanceur affiche le motif et la date de fin communiqués par le serveur.

**Langue.** Le lanceur propose le chinois simplifié, l’anglais, le français et le russe. Avec une passerelle compatible, choisissez la langue et lancez le jeu une fois pour enregistrer la région du joueur. La détection automatique de la langue de Windows conserve ce choix. [Langue et région](docs/join-exe.md#界面语言与游戏区域)

**Mise à jour de l’archive complète.** Arrêtez le serveur et faites une sauvegarde. Copiez l’ancien dossier `data/` en entier avant le premier démarrage de la nouvelle version. Gardez le nouveau `server_data/` et laissez les fichiers `-wal` et `-shm` intacts. [Mise à jour et restauration](docs/upgrade.md)

## Développement

[`cmd/join`](cmd/join/) gère la connexion, `Session.dat`, le proxy local sur le port 443 et le diagnostic. [`cmd/launcher`](cmd/launcher/) lance `seed.exe` puis supervise `gameserver.exe`, `gateway.exe` et `admin.exe`. La configuration signée est définie dans [`internal/joinconfig`](internal/joinconfig/). Le jeu côté serveur, les comptes, la base de données et l’administration relèvent de [rf4_server_simulator](https://github.com/OpenFisherCommunity/rf4_server_simulator).

À la racine du dépôt, avec Go 1.27.3 ou une version ultérieure, exécutez les commandes suivantes.

```powershell
go test ./...
go vet ./...
go build ./...
.\build.ps1
```

`.\tools\package-launcher.ps1 -Zip` regroupe uniquement les outils client. Lancez les tests Playwright après toute modification de l’interface du centre de contrôle.

[Contribuer](CONTRIBUTING.md) · [Architecture](docs/architecture.md) · [Création de l’archive](docs/packaging.md) · [Licence MIT](LICENSE)
