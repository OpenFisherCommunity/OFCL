package joini18n

var catalog = map[string]translation{
	"检测到 steam_api64.dll，已阻止启动。该文件可能导致游戏无法正常运行，请删除此文件后重试。": {
		En: "Launch blocked: steam_api64.dll may prevent the game from running properly. Delete this file and try again.",
		Fr: "Lancement bloqué : steam_api64.dll peut empêcher le jeu de fonctionner correctement. Supprimez ce fichier et réessayez.",
		Ru: "Запуск заблокирован: steam_api64.dll может мешать работе игры. Удалите этот файл и повторите попытку.",
	},
	"无法检查 steam_api64.dll，已取消启动。请检查游戏目录的访问权限。": {
		En: "Launch canceled: could not check steam_api64.dll. Check access permissions for the game folder.",
		Fr: "Lancement annulé : impossible de vérifier steam_api64.dll. Vérifiez les droits d’accès au dossier du jeu.",
		Ru: "Запуск отменён: не удалось проверить steam_api64.dll. Проверьте права доступа к папке игры.",
	},
	"数据迁移": {
		En: "Data migration",
		Fr: "Migration des données",
		Ru: "Перенос данных",
	},
	"换版本前的存档备份": {
		En: "Save backups before switching versions",
		Fr: "Sauvegardes avant changement de version",
		Ru: "Резервные копии перед сменой версии",
	},
	"一、换版本只搬 data 文件夹": {
		En: "1. Copy only the data folder when upgrading",
		Fr: "1. Ne copiez que le dossier data lors d'une mise à niveau",
		Ru: "1. При обновлении копируйте только папку data",
	},
	"1. data 里是玩家存档与账号；server_data 是静态资料，随新版发布，不要搬旧的。": {
		En: "data holds player saves and accounts; server_data is static content shipped with the new version — do not copy the old one.",
		Fr: "data contient les sauvegardes et comptes des joueurs ; server_data est le contenu statique livré avec la nouvelle version — ne copiez pas l'ancien.",
		Ru: "В data хранятся сохранения и учётные записи; server_data — статические данные новой версии, старую копию не переносите.",
	},
	"2. 只搬 data 就能保住角色进度，这是最省事的做法。": {
		En: "2. Copying only data preserves character progress and is the simplest path.",
		Fr: "2. Copier uniquement data suffit à conserver la progression des personnages.",
		Ru: "2. Достаточно скопировать только data — прогресс персонажа сохранится.",
	},
	"二、顺序：先复制 data，再启动新版": {
		En: "2. Order: copy data first, then start the new version",
		Fr: "2. Ordre : copiez d'abord data, puis démarrez la nouvelle version",
		Ru: "2. Порядок: сначала скопируйте data, затем запускайте новую версию",
	},
	"1. 完全退出旧版，确认没有服务在运行。": {
		En: "1. Exit the old version completely and confirm no service is running.",
		Fr: "1. Quittez complètement l'ancienne version et vérifiez qu'aucun service ne tourne.",
		Ru: "1. Полностью закройте старую версию и убедитесь, что сервисы не работают.",
	},
	"2. 解压新版到新目录，先不要启动。": {
		En: "2. Extract the new version into a new folder — do not start it yet.",
		Fr: "2. Extrayez la nouvelle version dans un nouveau dossier — ne la démarrez pas encore.",
		Ru: "2. Распакуйте новую версию в новую папку — пока не запускайте.",
	},
	"3. 把旧版 data 整个复制进新版目录，覆盖同名文件。": {
		En: "3. Copy the whole old data folder into the new directory, overwriting files with the same name.",
		Fr: "3. Copiez tout l'ancien dossier data dans le nouveau répertoire en écrasant les fichiers de même nom.",
		Ru: "3. Скопируйте всю старую папку data в новый каталог, перезаписав одноимённые файлы.",
	},
	"4. 不要手工删 data 里的 -wal / -shm：启动器会先备份，只在迁移报库损坏时才清理并重试。": {
		En: "4. Do not delete -wal / -shm in data by hand: the launcher backs up first and only cleans them when the migration reports a corrupt database.",
		Fr: "4. Ne supprimez pas -wal / -shm dans data à la main : le lanceur sauvegarde d'abord et ne les nettoie que si la migration signale une base corrompue.",
		Ru: "4. Не удаляйте -wal / -shm в data вручную: лаунчер сначала делает резервную копию и очищает их только при сообщении о повреждении базы.",
	},
	"5. 启动新版，等它自动完成迁移。": {
		En: "5. Start the new version and let it finish the migration automatically.",
		Fr: "5. Démarrez la nouvelle version et laissez la migration se terminer automatiquement.",
		Ru: "5. Запустите новую версию и дождитесь автоматического завершения миграции.",
	},
	"三、发现旧版本存档": {
		En: "3. Found an older save",
		Fr: "3. Ancienne sauvegarde détectée",
		Ru: "3. Найдено сохранение старой версии",
	},
	"未发现同级旧版本存档。请确认旧版本目录与当前版本目录放在同一父目录下。": {
		En: "No older save was found beside this version. Place the old and current version folders under the same parent folder.",
		Fr: "Aucune ancienne sauvegarde trouvée à côté de cette version. Placez les dossiers des deux versions dans le même dossier parent.",
		Ru: "Рядом не найдено сохранение старой версии. Поместите папки старой и текущей версии в общий родительский каталог.",
	},
	"检测到旧版本：%s（%s）": {
		En: "Older version found: %s (%s)",
		Fr: "Ancienne version détectée : %s (%s)",
		Ru: "Найдена старая версия: %s (%s)",
	},
	"迁移此存档": {
		En: "Migrate this save",
		Fr: "Migrer cette sauvegarde",
		Ru: "Перенести это сохранение",
	},
	"正在迁移…": {
		En: "Migrating…",
		Fr: "Migration…",
		Ru: "Перенос…",
	},
	"下一个（%d/%d）": {
		En: "Next (%d/%d)",
		Fr: "Suivant (%d/%d)",
		Ru: "Следующая (%d/%d)",
	},
	"将先备份当前 data，再用「%s」的存档替换并执行新版迁移。是否继续？": {
		En: "The current data will be backed up, then replaced with the save from %s and migrated. Continue?",
		Fr: "Les données actuelles seront sauvegardées, puis remplacées par celles de %s et migrées. Continuer ?",
		Ru: "Текущие данные будут сохранены, затем заменены сохранением из %s и перенесены. Продолжить?",
	},
	"迁移旧版本存档": {
		En: "Migrate an older save",
		Fr: "Migrer une ancienne sauvegarde",
		Ru: "Перенос сохранения старой версии",
	},
	"立即备份 data": {
		En: "Back up data now",
		Fr: "Sauvegarder data maintenant",
		Ru: "Создать копию data",
	},
	"打开备份目录": {
		En: "Open backup folder",
		Fr: "Ouvrir le dossier de sauvegarde",
		Ru: "Открыть папку резервных копий",
	},
	"还没有 data 目录，首次启动服务端后才会生成存档。": {
		En: "No data folder yet; saves appear after the server starts for the first time.",
		Fr: "Pas encore de dossier data ; les sauvegardes apparaissent au premier démarrage du serveur.",
		Ru: "Папки data пока нет; сохранения появятся после первого запуска сервера.",
	},
	"RF4 开源版启动器": {
		En: "RF4 Open Source Launcher",
		Fr: "Lanceur RF4 open source",
		Ru: "RF4 — лаунчер с открытым исходным кодом",
	},
	"RF4 一键加入": {
		En: "RF4 Quick Join",
		Fr: "Connexion rapide RF4",
		Ru: "Быстрое подключение RF4",
	},
	"RF4 一键还原": {
		En: "RF4 Quick Restore",
		Fr: "Restauration rapide RF4",
		Ru: "Быстрое восстановление RF4",
	},
	"本项目免费开源，作者未收取任何费用，谨防被骗，三个QQ交流群：1128152596、1134665746、1135201674": {
		En: "This project is free and open source. The authors charge no fees. Beware of scams. Discord: https://discord.com/invite/qaEQEG3TS",
		Fr: "Ce projet est libre et open source. Les auteurs ne facturent aucun frais. Méfiez-vous des arnaques. Discord : https://discord.com/invite/qaEQEG3TS",
		Ru: "Проект бесплатный и с открытым исходным кодом. Авторы не взимают плату. Остерегайтесь мошенников. Discord: https://discord.com/invite/qaEQEG3TS",
	},
	"支持本地或局域网游玩（禁止公网）；服务器、账号与目录会自动保存": {
		En: "Local or LAN play only (public hosting is prohibited). Server, account, and directory settings are saved automatically.",
		Fr: "Jeu local ou en réseau local uniquement (hébergement public interdit). Le serveur, le compte et le dossier sont enregistrés automatiquement.",
		Ru: "Только локальная сеть или LAN (размещение в интернете запрещено). Сервер, аккаунт и папка сохраняются автоматически.",
	},
	"连接诊断结果与自动修复 · 按 Esc 或「返回」回到连接设置": {
		En: "Connection diagnostics and automatic repair · Press Esc or Back to return",
		Fr: "Diagnostic et réparation automatique · Échap ou Retour pour revenir aux réglages",
		Ru: "Диагностика и автоисправление · Esc или «Назад» возвращает к настройкам",
	},
	"服务器地址": {
		En: "Server address",
		Fr: "Adresse du serveur",
		Ru: "Адрес сервера",
	},
	"由启动参数锁定": {
		En: "Locked by launch arguments",
		Fr: "Verrouillé par les arguments de lancement",
		Ru: "Заблокировано аргументами запуска",
	},
	"账号": {
		En: "Account",
		Fr: "Compte",
		Ru: "Аккаунт",
	},
	"密码": {
		En: "Password",
		Fr: "Mot de passe",
		Ru: "Пароль",
	},
	"游戏根目录": {
		En: "Game directory",
		Fr: "Dossier du jeu",
		Ru: "Папка игры",
	},
	"本地": {
		En: "Local",
		Fr: "Local",
		Ru: "Локально",
	},
	"局域网": {
		En: "LAN",
		Fr: "LAN",
		Ru: "LAN",
	},
	"一键还原官方配置": {
		En: "Restore defaults",
		Fr: "Réinitialiser",
		Ru: "Сбросить настройки",
	},
	"正在还原…": {
		En: "Restoring…",
		Fr: "Restauration…",
		Ru: "Восстановление…",
	},
	"连接诊断": {
		En: "Diagnostics",
		Fr: "Diagnostic",
		Ru: "Диагностика",
	},
	"诊断中…": {
		En: "Diagnosing…",
		Fr: "Diagnostic en cours…",
		Ru: "Диагностика…",
	},
	"登录": {
		En: "Sign in",
		Fr: "Connexion",
		Ru: "Войти",
	},
	"启动游戏加入服务器": {
		En: "Start game and join",
		Fr: "Lancer le jeu et rejoindre",
		Ru: "Запустить игру и войти",
	},
	"正在校验…": {
		En: "Checking…",
		Fr: "Vérification…",
		Ru: "Проверка…",
	},
	"浏览…": {
		En: "Browse…",
		Fr: "Parcourir…",
		Ru: "Обзор…",
	},
	"正在获取服务器配置并检查本地登录缓存…": {
		En: "Loading server configuration and checking the local session…",
		Fr: "Chargement de la configuration serveur et vérification de la session locale…",
		Ru: "Загрузка конфигурации сервера и проверка локального сеанса…",
	},
	"仅支持本地或局域网连接（禁止架设到公网）；密码只用于本次登录，不落盘。": {
		En: "Local or LAN connections only (public hosting is prohibited). The password is used only for this sign-in and is never stored.",
		Fr: "Connexions locales ou LAN uniquement (hébergement public interdit). Le mot de passe sert uniquement à cette connexion et n’est jamais enregistré.",
		Ru: "Только локальные подключения или LAN (публичное размещение запрещено). Пароль используется только для этого входа и не сохраняется.",
	},
	"正在登录…": {
		En: "Signing in…",
		Fr: "Connexion…",
		Ru: "Вход…",
	},
	"已登录": {
		En: "Signed in",
		Fr: "Connecté",
		Ru: "Вход выполнен",
	},
	"本地缓存可用": {
		En: "Local session available",
		Fr: "Session locale disponible",
		Ru: "Локальный сеанс доступен",
	},
	"未登录": {
		En: "Not signed in",
		Fr: "Non connecté",
		Ru: "Вход не выполнен",
	},
	"连接状态": {
		En: "Connection status",
		Fr: "État de la connexion",
		Ru: "Состояние подключения",
	},
	"未设置": {
		En: "Not set",
		Fr: "Non défini",
		Ru: "Не задано",
	},
	"未填写": {
		En: "Not entered",
		Fr: "Non renseigné",
		Ru: "Не указано",
	},
	"内置配置 · 自动保存": {
		En: "Built-in config · Auto-save",
		Fr: "Config intégrée · Enregistrement auto",
		Ru: "Встроенная конфигурация · Автосохранение",
	},
	"服务器": {
		En: "Server",
		Fr: "Serveur",
		Ru: "Сервер",
	},
	"游戏目录": {
		En: "Game directory",
		Fr: "Dossier du jeu",
		Ru: "Папка игры",
	},
	"配置文件": {
		En: "Configuration",
		Fr: "Configuration",
		Ru: "Конфигурация",
	},
	"填写连接信息": {
		En: "Enter connection details",
		Fr: "Saisir la connexion",
		Ru: "Введите данные",
	},
	"登录服务器": {
		En: "Sign in to server",
		Fr: "Se connecter au serveur",
		Ru: "Войти на сервер",
	},
	"启动游戏": {
		En: "Start game",
		Fr: "Lancer le jeu",
		Ru: "Запустить игру",
	},
	"请输入账号": {
		En: "Enter account",
		Fr: "Saisir le compte",
		Ru: "Введите аккаунт",
	},
	"请输入密码": {
		En: "Enter password",
		Fr: "Saisir le mot de passe",
		Ru: "Введите пароль",
	},
	"自动识别中，也可点右侧「浏览…」手动选择": {
		En: "Detecting automatically, or use Browse… to select manually",
		Fr: "Détection automatique, ou utilisez Parcourir… pour choisir manuellement",
		Ru: "Идёт автопоиск или выберите вручную через «Обзор…»",
	},
	"请输入局域网 IP，如 192.168.1.100:443": {
		En: "Enter a LAN IP, for example 192.168.1.100:443",
		Fr: "Saisissez une IP LAN, par exemple 192.168.1.100:443",
		Ru: "Введите IP в LAN, например 192.168.1.100:443",
	},
	"已保存": {
		En: "Saved",
		Fr: "Enregistré",
		Ru: "Сохранено",
	},
	"选择 rf4_x64.exe": {
		En: "Select rf4_x64.exe",
		Fr: "Sélectionner rf4_x64.exe",
		Ru: "Выберите rf4_x64.exe",
	},
	"RF4 (rf4_x64.exe)": {
		En: "RF4 (rf4_x64.exe)",
		Fr: "RF4 (rf4_x64.exe)",
		Ru: "RF4 (rf4_x64.exe)",
	},
	"所有文件 (*.*)": {
		En: "All files (*.*)",
		Fr: "Tous les fichiers (*.*)",
		Ru: "Все файлы (*.*)",
	},
	"正在校验并保存游戏目录…": {
		En: "Checking and saving the game directory…",
		Fr: "Vérification et enregistrement du dossier du jeu…",
		Ru: "Проверка и сохранение папки игры…",
	},
	"正在还原官方配置，请稍候…": {
		En: "Restoring official settings. Please wait…",
		Fr: "Restauration de la configuration officielle. Veuillez patienter…",
		Ru: "Восстановление официальных настроек. Подождите…",
	},
	"正在执行连接诊断，请稍候…": {
		En: "Running connection diagnostics. Please wait…",
		Fr: "Diagnostic de connexion en cours. Veuillez patienter…",
		Ru: "Выполняется диагностика подключения. Подождите…",
	},
	"正在自动修复可处理的问题，如需修改 Hosts 将弹出管理员授权…": {
		En: "Repairing supported issues automatically. Administrator approval may appear for the Hosts file…",
		Fr: "Réparation automatique des problèmes pris en charge. Une autorisation administrateur peut apparaître pour le fichier Hosts…",
		Ru: "Автоматическое исправление доступных проблем. Для файла hosts может потребоваться разрешение администратора…",
	},
	"未执行任何更改": {
		En: "No changes were made",
		Fr: "Aucune modification effectuée",
		Ru: "Изменения не внесены",
	},
	"请填写服务器、账号和密码": {
		En: "Enter the server, account, and password",
		Fr: "Saisissez le serveur, le compte et le mot de passe",
		Ru: "Введите сервер, аккаунт и пароль",
	},
	"正在登录服务器并验证证书，请稍候…": {
		En: "Signing in and verifying the certificate. Please wait…",
		Fr: "Connexion au serveur et vérification du certificat. Veuillez patienter…",
		Ru: "Вход на сервер и проверка сертификата. Подождите…",
	},
	"正在登录，请稍候…": {
		En: "Signing in. Please wait…",
		Fr: "Connexion en cours. Veuillez patienter…",
		Ru: "Выполняется вход. Подождите…",
	},
	"正在校验游戏目录与登录状态…": {
		En: "Checking the game directory and sign-in state…",
		Fr: "Vérification du dossier du jeu et de la session…",
		Ru: "Проверка папки игры и состояния входа…",
	},
	"正常 %d": {
		En: "OK %d",
		Fr: "OK %d",
		Ru: "Норма %d",
	},
	"注意 %d": {
		En: "Warnings %d",
		Fr: "Avertissements %d",
		Ru: "Предупреждения %d",
	},
	"失败 %d": {
		En: "Failed %d",
		Fr: "Échecs %d",
		Ru: "Ошибки %d",
	},
	"本地模式": {
		En: "Local mode",
		Fr: "Mode local",
		Ru: "Локальный режим",
	},
	"局域网模式": {
		En: "LAN mode",
		Fr: "Mode LAN",
		Ru: "Режим LAN",
	},
	"目标服务器": {
		En: "Target server",
		Fr: "Serveur cible",
		Ru: "Целевой сервер",
	},
	"报告": {
		En: "Report",
		Fr: "Rapport",
		Ru: "Отчёт",
	},
	"未填写局域网服务器地址（仅检测本机客户端环境）": {
		En: "LAN server address is empty (only the local client environment will be checked)",
		Fr: "L’adresse du serveur LAN est vide (seul l’environnement client local sera vérifié)",
		Ru: "Адрес сервера LAN не указан (проверяется только локальная среда клиента)",
	},
	"可修复": {
		En: "Fixable",
		Fr: "Réparable",
		Ru: "Исправимо",
	},
	"重新诊断": {
		En: "Run diagnostics again",
		Fr: "Relancer le diagnostic",
		Ru: "Повторить диагностику",
	},
	"无需自动修复": {
		En: "No automatic repair needed",
		Fr: "Aucune réparation automatique requise",
		Ru: "Автоисправление не требуется",
	},
	"正在修复…": {
		En: "Repairing…",
		Fr: "Réparation…",
		Ru: "Исправление…",
	},
	"一键修复（%d 项）": {
		En: "Repair all (%d)",
		Fr: "Tout réparer (%d)",
		Ru: "Исправить всё (%d)",
	},
	"返回": {
		En: "Back",
		Fr: "Retour",
		Ru: "Назад",
	},
	"打开报告": {
		En: "Open report",
		Fr: "Ouvrir le rapport",
		Ru: "Открыть отчёт",
	},
	"全部检查通过，可以直接启动游戏": {
		En: "All checks passed. You can start the game.",
		Fr: "Toutes les vérifications ont réussi. Vous pouvez lancer le jeu.",
		Ru: "Все проверки пройдены. Игру можно запускать.",
	},
	"发现 %d 项阻断问题 · %d 项可一键修复": {
		En: "Found %d blocking issues · %d can be repaired automatically",
		Fr: "%d problèmes bloquants · %d réparables automatiquement",
		Ru: "Найдено %d блокирующих проблем · %d можно исправить автоматически",
	},
	"发现 %d 项阻断问题（需按右侧提示处理）": {
		En: "Found %d blocking issues (follow the guidance on the right)",
		Fr: "%d problèmes bloquants (suivez les indications à droite)",
		Ru: "Найдено %d блокирующих проблем (следуйте подсказкам справа)",
	},
	"发现 %d 项待处理 · %d 项可一键修复": {
		En: "Found %d issues · %d can be repaired automatically",
		Fr: "%d problèmes détectés · %d réparables automatiquement",
		Ru: "Найдено %d проблем · %d можно исправить автоматически",
	},
	"发现 %d 项提醒（暂不影响直接启动）": {
		En: "Found %d warnings (not currently blocking startup)",
		Fr: "%d avertissements (sans blocage immédiat du démarrage)",
		Ru: "Найдено %d предупреждений (запуск пока не блокируется)",
	},
	"发现 %d 个阻断性问题、%d 个待修复项（详见下方 [失败]）。": {
		En: "Found %d blocking issues and %d items to repair (see [Failed] below).",
		Fr: "%d problèmes bloquants et %d éléments à réparer (voir [Échec] ci-dessous).",
		Ru: "Найдено %d блокирующих проблем и %d элементов для исправления (см. [Ошибка] ниже).",
	},
	"没有阻断性问题，有 %d 个待修复项（多数点一次「启动游戏加入服务器」会自动处理）。": {
		En: "No blocking issues. There are %d items to repair; starting the game usually fixes most of them.",
		Fr: "Aucun problème bloquant. %d éléments sont à réparer ; le lancement du jeu en corrige généralement la plupart.",
		Ru: "Блокирующих проблем нет. Есть %d элементов для исправления; большинство исправляется при запуске игры.",
	},
	"各项检查正常。": {
		En: "All checks are normal.",
		Fr: "Toutes les vérifications sont normales.",
		Ru: "Все проверки в норме.",
	},
	"[正常]": {
		En: "[OK]",
		Fr: "[OK]",
		Ru: "[Норма]",
	},
	"[注意]": {
		En: "[Warning]",
		Fr: "[Avertissement]",
		Ru: "[Предупреждение]",
	},
	"[失败]": {
		En: "[Failed]",
		Fr: "[Échec]",
		Ru: "[Ошибка]",
	},
	"[信息]": {
		En: "[Info]",
		Fr: "[Info]",
		Ru: "[Инфо]",
	},
	"RF4 诊断报告": {
		En: "RF4 Diagnostic Report",
		Fr: "Rapport de diagnostic RF4",
		Ru: "Диагностический отчёт RF4",
	},
	"RF4 诊断工具": {
		En: "RF4 Diagnostic Tool",
		Fr: "Outil de diagnostic RF4",
		Ru: "Средство диагностики RF4",
	},
	"生成时间": {
		En: "Generated at",
		Fr: "Généré le",
		Ru: "Время создания",
	},
	"系统": {
		En: "System",
		Fr: "Système",
		Ru: "Система",
	},
	"程序": {
		En: "Program",
		Fr: "Programme",
		Ru: "Программа",
	},
	"结论": {
		En: "Conclusion",
		Fr: "Conclusion",
		Ru: "Результат",
	},
	"阻断性问题 %d 个，待修复项 %d 个": {
		En: "%d blocking issues, %d items to repair",
		Fr: "%d problèmes bloquants, %d éléments à réparer",
		Ru: "%d блокирующих проблем, %d элементов для исправления",
	},
	"报告保存失败": {
		En: "Failed to save the report",
		Fr: "Échec de l’enregistrement du rapport",
		Ru: "Не удалось сохранить отчёт",
	},
	"报告已保存": {
		En: "Report saved",
		Fr: "Rapport enregistré",
		Ru: "Отчёт сохранён",
	},
	"日志文件：": {
		En: "Log file: ",
		Fr: "Fichier journal : ",
		Ru: "Файл журнала: ",
	},
	"如仍有问题，请把报告和 %s 一起发回。": {
		En: "If problems remain, send this report together with %s.",
		Fr: "Si le problème persiste, envoyez ce rapport avec %s.",
		Ru: "Если проблема остаётся, отправьте этот отчёт вместе с %s.",
	},
	"如仍有问题，请把本报告和同目录的 %s 一起发回。": {
		En: "If problems remain, send this report together with %s from the same directory.",
		Fr: "Si le problème persiste, envoyez ce rapport avec %s depuis le même dossier.",
		Ru: "Если проблема остаётся, отправьте этот отчёт вместе с %s из той же папки.",
	},
	"按回车键退出…": {
		En: "Press Enter to exit…",
		Fr: "Appuyez sur Entrée pour quitter…",
		Ru: "Нажмите Enter для выхода…",
	},
	"服务器连通": {
		En: "Server connectivity",
		Fr: "Connectivité du serveur",
		Ru: "Подключение к серверу",
	},
	"Hosts 域名映射": {
		En: "Hosts mapping",
		Fr: "Mappage Hosts",
		Ru: "Сопоставление Hosts",
	},
	"HTTPS 证书信任": {
		En: "HTTPS certificate trust",
		Fr: "Confiance du certificat HTTPS",
		Ru: "Доверие сертификату HTTPS",
	},
	"证书缓存目录": {
		En: "Certificate cache",
		Fr: "Cache des certificats",
		Ru: "Кэш сертификатов",
	},
	"本机 443 代理": {
		En: "Local port 443 proxy",
		Fr: "Proxy local sur le port 443",
		Ru: "Локальный прокси на порту 443",
	},
	"本机 443 端口": {
		En: "Local port 443",
		Fr: "Port local 443",
		Ru: "Локальный порт 443",
	},
	"客户端 DLL": {
		En: "Client DLL",
		Fr: "DLL client",
		Ru: "DLL клиента",
	},
	"本地配置文件": {
		En: "Local configuration",
		Fr: "Configuration locale",
		Ru: "Локальная конфигурация",
	},
	"局域网服务端": {
		En: "LAN server",
		Fr: "Serveur LAN",
		Ru: "Сервер LAN",
	},
	"本地服务端": {
		En: "Local server",
		Fr: "Serveur local",
		Ru: "Локальный сервер",
	},
	"配置文件正常": {
		En: "Configuration file is valid",
		Fr: "Le fichier de configuration est valide",
		Ru: "Файл конфигурации корректен",
	},
	"填写局域网服务器地址后，启动游戏时将自动配置": {
		En: "Enter the LAN server address; Hosts will be configured automatically when the game starts",
		Fr: "Saisissez l’adresse du serveur LAN ; Hosts sera configuré automatiquement au lancement du jeu",
		Ru: "Укажите адрес сервера LAN; Hosts будет настроен автоматически при запуске игры",
	},
	"服务器地址未解析，暂无法检查 Hosts 映射": {
		En: "The server address is unresolved, so the Hosts mapping cannot be checked yet",
		Fr: "L’adresse du serveur n’est pas résolue ; le mappage Hosts ne peut pas encore être vérifié",
		Ru: "Адрес сервера не разрешён; сопоставление Hosts пока проверить нельзя",
	},
	"证书有效但尚未安装到系统受信任根证书（可一键安装）": {
		En: "The certificate is valid but not installed in the trusted root store (it can be installed automatically)",
		Fr: "Le certificat est valide mais absent du magasin racine approuvé (installation automatique possible)",
		Ru: "Сертификат действителен, но не установлен в доверенное корневое хранилище (можно установить автоматически)",
	},
	"本机 443 被其他程序占用，请先关闭占用程序": {
		En: "Local port 443 is used by another program. Close it first.",
		Fr: "Le port local 443 est utilisé par un autre programme. Fermez-le d’abord.",
		Ru: "Локальный порт 443 занят другой программой. Сначала закройте её.",
	},
	"443 端口空闲，启动游戏时将自动开启本机代理": {
		En: "Port 443 is available; the local proxy will start with the game",
		Fr: "Le port 443 est disponible ; le proxy local démarrera avec le jeu",
		Ru: "Порт 443 свободен; локальный прокси запустится вместе с игрой",
	},
	"服务器地址未解析，暂未检测 443 端口状态": {
		En: "The server address is unresolved, so port 443 status could not be checked",
		Fr: "L’adresse du serveur n’est pas résolue ; l’état du port 443 n’a pas été vérifié",
		Ru: "Адрес сервера не разрешён; состояние порта 443 не проверено",
	},
	"未找到 rf4_x64.exe，请返回点击「浏览…」手动选择": {
		En: "rf4_x64.exe was not found. Go back and select it with Browse…",
		Fr: "rf4_x64.exe est introuvable. Revenez puis utilisez Parcourir…",
		Ru: "rf4_x64.exe не найден. Вернитесь и выберите файл через «Обзор…»",
	},
	"未定位游戏目录，暂未检查 GameAssembly.dll": {
		En: "Game directory not found; GameAssembly.dll was not checked",
		Fr: "Dossier du jeu introuvable ; GameAssembly.dll n’a pas été vérifié",
		Ru: "Папка игры не найдена; GameAssembly.dll не проверялся",
	},
	"GameAssembly.dll 为官方原始版本": {
		En: "GameAssembly.dll is the original official version",
		Fr: "GameAssembly.dll est la version officielle d’origine",
		Ru: "GameAssembly.dll является исходной официальной версией",
	},
	"GameAssembly.dll 被第三方改动，请先退出游戏后再修复": {
		En: "GameAssembly.dll was modified by a third party. Exit the game before repairing it.",
		Fr: "GameAssembly.dll a été modifié par un tiers. Quittez le jeu avant de le réparer.",
		Ru: "GameAssembly.dll изменён третьей стороной. Закройте игру перед исправлением.",
	},
	"GameAssembly.dll 被第三方改动，可一键备份并还原": {
		En: "GameAssembly.dll was modified by a third party and can be backed up and restored automatically",
		Fr: "GameAssembly.dll a été modifié par un tiers ; une sauvegarde et une restauration automatiques sont possibles",
		Ru: "GameAssembly.dll изменён третьей стороной; можно автоматически создать резервную копию и восстановить файл",
	},
	"本地 join.json 格式损坏，可一键重置为内置默认": {
		En: "Local join.json is corrupted and can be reset to built-in defaults",
		Fr: "Le fichier join.json local est corrompu et peut être réinitialisé aux valeurs intégrées",
		Ru: "Локальный join.json повреждён; его можно сбросить к встроенным значениям",
	},
	"本地与联机控制台": {
		En: "Local & LAN Console",
		Fr: "Console locale et LAN",
		Ru: "Консоль локального и LAN режима",
	},
	"启动台": {
		En: "Launchpad",
		Fr: "Lancement",
		Ru: "Запуск",
	},
	"登录与启动游戏": {
		En: "Sign in & start game",
		Fr: "Connexion et lancement",
		Ru: "Вход и запуск игры",
	},
	"服务器管理": {
		En: "Servers",
		Fr: "Serveurs",
		Ru: "Серверы",
	},
	"5 项服务端组件": {
		En: "5 server components",
		Fr: "5 composants serveur",
		Ru: "5 компонентов сервера",
	},
	"环境诊断": {
		En: "Diagnostics",
		Fr: "Diagnostic",
		Ru: "Диагностика",
	},
	"443 / Hosts / 证书": {
		En: "443 / Hosts / Cert",
		Fr: "443 / Hosts / Cert",
		Ru: "443 / Hosts / Серт.",
	},
	"账号与说明": {
		En: "Accounts & Info",
		Fr: "Comptes et aide",
		Ru: "Аккаунты и справка",
	},
	"密码来源与还原": {
		En: "Credentials & restore",
		Fr: "Identifiants et reset",
		Ru: "Источник пароля и сброс",
	},
	"运行模式": {
		En: "Mode",
		Fr: "Mode",
		Ru: "Режим",
	},
	"本地单机": {
		En: "Local solo",
		Fr: "Local solo",
		Ru: "Локальный",
	},
	"局域网联机": {
		En: "LAN co-op",
		Fr: "LAN",
		Ru: "Локальная сеть",
	},
	"权限状态": {
		En: "Privilege",
		Fr: "Privilèges",
		Ru: "Права",
	},
	"管理员权限": {
		En: "Administrator",
		Fr: "Administrateur",
		Ru: "Администратор",
	},
	"普通用户": {
		En: "Standard user",
		Fr: "Utilisateur standard",
		Ru: "Обычный",
	},
	"本地直连 · 127.0.0.1": {
		En: "Local direct · 127.0.0.1",
		Fr: "Direct local · 127.0.0.1",
		Ru: "Локально · 127.0.0.1",
	},
	"局域网联机模式": {
		En: "LAN multiplayer mode",
		Fr: "Mode réseau local",
		Ru: "Режим LAN",
	},
	"管理服务器 →": {
		En: "Manage servers →",
		Fr: "Gérer les serveurs →",
		Ru: "Серверы →",
	},
	"本地服务端组件管理": {
		En: "Local Server Component Manager",
		Fr: "Gestion des composants serveur locaux",
		Ru: "Управление локальными компонентами сервера",
	},
	"一键启动全部": {
		En: "Start all",
		Fr: "Tout démarrer",
		Ru: "Запустить все",
	},
	"全部停止": {
		En: "Stop all",
		Fr: "Tout arrêter",
		Ru: "Остановить все",
	},
	"全部重启": {
		En: "Restart all",
		Fr: "Tout redémarrer",
		Ru: "Перезапустить все",
	},
	"处理中…": {
		En: "Working…",
		Fr: "En cours…",
		Ru: "Выполняется…",
	},
	"数据库初始化": {
		En: "Database Seed",
		Fr: "Initialisation BDD",
		Ru: "Инициализация БД",
	},
	"游戏主服": {
		En: "Game Server",
		Fr: "Serveur de jeu",
		Ru: "Игровой сервер",
	},
	"登录网关": {
		En: "Auth Gateway",
		Fr: "Passerelle",
		Ru: "Шлюз входа",
	},
	"管理后台": {
		En: "Admin Console",
		Fr: "Console admin",
		Ru: "Админ-панель",
	},
	"本地控制中心": {
		En: "Local Control Center",
		Fr: "Centre de contrôle",
		Ru: "Центр управления",
	},
	"执行初始化": {
		En: "Run seed",
		Fr: "Exécuter seed",
		Ru: "Инициализировать",
	},
	"初始化中…": {
		En: "Seeding…",
		Fr: "Initialisation…",
		Ru: "Инициализация…",
	},
	"启动": {
		En: "Start",
		Fr: "Démarrer",
		Ru: "Запуск",
	},
	"停止": {
		En: "Stop",
		Fr: "Arrêter",
		Ru: "Стоп",
	},
	"重启": {
		En: "Restart",
		Fr: "Redémarrer",
		Ru: "Рестарт",
	},
	"打开后台": {
		En: "Open Admin",
		Fr: "Ouvrir Admin",
		Ru: "Админка",
	},
	"打开面板": {
		En: "Open Panel",
		Fr: "Ouvrir Panneau",
		Ru: "Панель",
	},
	"刷新状态": {
		En: "Refresh",
		Fr: "Actualiser",
		Ru: "Обновить",
	},
	"打开日志目录": {
		En: "Open logs",
		Fr: "Dossier journaux",
		Ru: "Папка логов",
	},
	"前往环境诊断": {
		En: "Go to Diagnostics",
		Fr: "Aller au diagnostic",
		Ru: "К диагностике",
	},
	"未找到": {
		En: "Missing",
		Fr: "Absent",
		Ru: "Не найден",
	},
	"外部运行": {
		En: "External",
		Fr: "Externe",
		Ru: "Внешний",
	},
	"运行中": {
		En: "Running",
		Fr: "En cours",
		Ru: "Работает",
	},
	"启动中": {
		En: "Starting",
		Fr: "Démarrage",
		Ru: "Запуск",
	},
	"重启中": {
		En: "Restarting",
		Fr: "Redémarrage",
		Ru: "Перезапуск",
	},
	"已失败": {
		En: "Failed",
		Fr: "Échec",
		Ru: "Ошибка",
	},
	"已完成": {
		En: "Done",
		Fr: "Terminé",
		Ru: "Готово",
	},
	"待执行": {
		En: "Ready",
		Fr: "Prêt",
		Ru: "Ожидает",
	},
	"未启动": {
		En: "Stopped",
		Fr: "Arrêté",
		Ru: "Остановлен",
	},
	"打开管理后台": {
		En: "Open Admin Console",
		Fr: "Ouvrir l’admin",
		Ru: "Открыть админку",
	},
	"返回启动台": {
		En: "Back to Launchpad",
		Fr: "Retour au lancement",
		Ru: "К запуску",
	},
	"admin 是管理后台账号（config.yaml 的 admin 段），仅能登录管理后台，不能直接登录游戏；请改用玩家账号或配置账号": {
		En: "admin is an admin-console account (admin section in config.yaml) and cannot sign in to the game; use a player account or configured login_account",
		Fr: "admin est un compte de console d’administration (section admin de config.yaml) et ne peut pas se connecter au jeu ; utilisez un compte joueur ou login_account",
		Ru: "admin — учётная запись админ-панели (раздел admin в config.yaml); она не подходит для входа в игру. Используйте аккаунт игрока или login_account",
	},
	"本机 443 未监听，请先在「服务器管理」启动服务端（gateway.exe）": {
		En: "Local port 443 is not listening; start the server (gateway.exe) in the Servers tab first",
		Fr: "Le port local 443 n’écoute pas ; démarrez d’abord le serveur (gateway.exe) dans l’onglet Serveurs",
		Ru: "Локальный порт 443 не прослушивается; сначала запустите сервер (gateway.exe) на вкладке «Серверы»",
	},
	"本机 443 不是服务端占用，正被系统进程 System (PID 4，常见为 IIS/HTTP.sys) 占用；请先停止占用 443 的系统服务或关闭对应程序后重试": {
		En: "Local port 443 is NOT used by the server; it is occupied by System (PID 4, often IIS/HTTP.sys). Stop that system service or process and retry.",
		Fr: "Le port local 443 n’est PAS utilisé par le serveur mais par System (PID 4, souvent IIS/HTTP.sys). Arrêtez ce service système et réessayez.",
		Ru: "Локальный порт 443 занят НЕ сервером, а системным процессом System (PID 4, обычно IIS/HTTP.sys). Остановите соответствующую службу и повторите попытку.",
	},
	"本机 443 被系统进程 System (PID 4，常见为 IIS/HTTP.sys) 占用，无法启动代理；请先停止相关系统服务后重试": {
		En: "Local port 443 is occupied by System (PID 4, often IIS/HTTP.sys), blocking the proxy. Stop that system service and retry.",
		Fr: "Le port local 443 est occupé par System (PID 4, souvent IIS/HTTP.sys), empêchant le proxy de démarrer. Arrêtez ce service et réessayez.",
		Ru: "Локальный порт 443 занят процессом System (PID 4, обычно IIS/HTTP.sys); прокси не может запуститься. Остановите службу и повторите попытку.",
	},
	"本机 443 被其他未知程序占用，登录代理无法启动；请在任务管理器排查并杀掉占用 443 的进程后重试": {
		En: "Local port 443 is occupied by an unknown process, blocking the login proxy. Check Task Manager, kill the process on port 443, and retry.",
		Fr: "Le port local 443 est occupé par un processus inconnu, bloquant le proxy. Terminez le processus sur le port 443 via le Gestionnaire des tâches et réessayez.",
		Ru: "Локальный порт 443 занят неизвестным процессом; прокси входа не может запуститься. Завершите процесс на порту 443 в Диспетчере задач и повторите.",
	},
	"本机 443 正被其他未知程序占用，并非服务端 gateway.exe；请杀掉占用 443 的进程后重试": {
		En: "Local port 443 is occupied by an unknown program rather than gateway.exe. Kill the process using port 443 and retry.",
		Fr: "Le port local 443 est occupé par un programme inconnu et non par gateway.exe. Terminez ce processus et réessayez.",
		Ru: "Локальный порт 443 занят неизвестной программой, а не gateway.exe. Завершите этот процесс и повторите попытку.",
	},
	"还原官方配置": {
		En: "Restore Official",
		Fr: "Rétablir l’officiel",
		Ru: "Сброс настроек",
	},
	"账号来源与日志": {
		En: "Credentials & logs",
		Fr: "Identifiants et journaux",
		Ru: "Аккаунты и логи",
	},
	"前往连接诊断": {
		En: "Go to Diagnostics",
		Fr: "Aller au diagnostic",
		Ru: "К диагностике",
	},
	"连接诊断、服务器管理与还原官方配置请从左侧菜单进入": {
		En: "Open Diagnostics, Servers, or Restore Official from the left sidebar.",
		Fr: "Ouvrez Diagnostic, Serveurs ou Rétablir l’officiel depuis le menu de gauche.",
		Ru: "Диагностика, серверы и сброс к официальному доступны в левом меню.",
	},
	"撤销本地联机对系统 Hosts 与根证书的写入，立即恢复连接官方服务器。": {
		En: "Revert local-server Hosts mappings and root certificates to reconnect to official servers immediately.",
		Fr: "Supprimez les entrées Hosts et certificats racine du serveur local pour retrouver les serveurs officiels.",
		Ru: "Удалите записи Hosts и корневые сертификаты локального сервера, чтобы вернуться на официальные серверы.",
	},
	"还原范围说明": {
		En: "What Restore Cleans",
		Fr: "Éléments rétablis",
		Ru: "Область сброса",
	},
	"1. 系统 Hosts：备份后删除由本工具写入的 api.rf4game.ru / api.rf4game.com 本地映射（需要管理员权限）。": {
		En: "1. Hosts file: Backs up Hosts and removes api.rf4game.ru / api.rf4game.com entries added by this tool (requires UAC).",
		Fr: "1. Fichier Hosts : sauvegarde puis supprime les entrées api.rf4game.ru / api.rf4game.com ajoutées par cet outil (droits admin requis).",
		Ru: "1. Файл Hosts: создаёт резервную копию и удаляет записи api.rf4game.ru / api.rf4game.com, добавленные программой (нужны права администратора).",
	},
	"2. 本地 HTTPS 根证书：从当前用户与本机「受信任的根证书颁发机构」移除本服及本地代理签名证书。": {
		En: "2. Local HTTPS root certs: Removes server and local proxy certificates from Current User and Local Machine Root stores.",
		Fr: "2. Certificats racine HTTPS : retire les certificats serveur et proxy des magasins Utilisateur et Ordinateur.",
		Ru: "2. Локальные корневые сертификаты HTTPS: удаляет сертификаты сервера и прокси из хранилищ текущего пользователя и компьютера.",
	},
	"3. 客户端安全保留：不删除游戏本体目录与 .rf4-local / .rf4-mod 模组备份，还原后可随时再连回私服。": {
		En: "3. Game files preserved: Keeps the game directory and .rf4-local / .rf4-mod backups untouched so you can rejoin later anytime.",
		Fr: "3. Fichiers du jeu conservés : le dossier du jeu et les sauvegardes .rf4-local / .rf4-mod restent intacts.",
		Ru: "3. Файлы игры сохранены: каталог игры и резервные копии .rf4-local / .rf4-mod не удаляются.",
	},
	"执行状态": {
		En: "Status",
		Fr: "État",
		Ru: "Статус",
	},
	"点击右下角「一键还原官方配置」开始还原；如需修改系统 Hosts，Windows 会弹出 UAC 授权提示。": {
		En: "Click \"Restore Official Config\" below to start. Windows will show a UAC prompt if Hosts needs changes.",
		Fr: "Cliquez sur « Rétablir la config officielle » ci-dessous pour démarrer (une invite UAC peut s’afficher pour Hosts).",
		Ru: "Нажмите «Восстановить официальную конфигурацию» ниже для запуска (может потребоваться подтверждение UAC для Hosts).",
	},
	"正在清理 Hosts 映射并卸载本地服务端根证书，请在系统提权弹窗中点击允许…": {
		En: "Cleaning Hosts entries and removing local root certificates; approve the Windows UAC prompt if shown…",
		Fr: "Nettoyage de Hosts et suppression des certificats racine en cours ; validez l’invite UAC si elle apparaît…",
		Ru: "Очистка Hosts и удаление локальных сертификатов; подтвердите запрос UAC, если он появится…",
	},
	"还原未完成": {
		En: "Restore Failed",
		Fr: "Échec de la restauration",
		Ru: "Сбой сброса",
	},
	"还原完成": {
		En: "Restore Complete",
		Fr: "Restauration terminée",
		Ru: "Сброс выполнен",
	},
	"缺少静态配置库 server_data/static.sqlite3（由 rf4_server_simulator 发布包提供；OFCL 仅含客户端启动器，请将 RF4 开源版启动器.exe 放入 rf4ss 完整包或补充 server_data/static.sqlite3）": {
		En: "Missing static database server_data/static.sqlite3 (provided by rf4_server_simulator release package; OFCL contains client launcher only).",
		Fr: "Base statique server_data/static.sqlite3 manquante (fournie par le paquet rf4_server_simulator ; OFCL ne contient que le lanceur client).",
		Ru: "Отсутствует статическая БД server_data/static.sqlite3 (входит в релиз rf4_server_simulator; OFCL содержит только клиентский лаунчер).",
	},
	"服务器地址可填本机、局域网或公网；密码只用于本次登录，不落盘。": {
		En: "Server address supports localhost, LAN IP, or domain/public host; password is used for sign-in only and is never saved to disk.",
		Fr: "L’adresse du serveur accepte localhost, IP LAN ou hôte public ; le mot de passe sert uniquement à la connexion et n’est jamais enregistré.",
		Ru: "Адрес сервера поддерживает localhost, LAN IP и внешний хост; пароль используется только для входа и не сохраняется на диск.",
	},
	"局域网联机仅限单机或局域网研究使用；任何公网暴露、运营及由此产生的攻击与法律责任均由使用者自行承担，项目方不承担责任。": {
		En: "LAN multiplayer is for solo or LAN research use only. Users assume all responsibility for public exposure, operation, attacks, and legal consequences; the project accepts no liability.",
		Fr: "Le multijoueur LAN est réservé à la recherche en solo ou en LAN. L’utilisateur assume toute responsabilité en cas d’exposition publique, d’exploitation, d’attaque ou de conséquence juridique ; le projet décline toute responsabilité.",
		Ru: "Сетевая игра по LAN предназначена только для исследования в одиночной игре или локальной сети. Пользователь несёт полную ответственность за публичное размещение, эксплуатацию, атаки и юридические последствия; проект ответственности не несёт.",
	},
	"启动顺序：seed.exe → gameserver.exe → gateway.exe → admin.exe → launcher.exe（一键启停同步控制全部组件）": {
		En: "Startup order: seed.exe -> gameserver.exe -> gateway.exe -> admin.exe -> launcher.exe (Start/Stop All controls every component).",
		Fr: "Ordre de démarrage : seed.exe -> gameserver.exe -> gateway.exe -> admin.exe -> launcher.exe (Tout démarrer/arrêter gère tous les composants).",
		Ru: "Порядок запуска: seed.exe -> gameserver.exe -> gateway.exe -> admin.exe -> launcher.exe (общие кнопки управляют всеми компонентами).",
	},
	"未检测到完整服务端包或 config.yaml（仅可连接外部服务器）": {
		En: "Complete server package or config.yaml not detected (external server connections only).",
		Fr: "Paquet serveur complet ou config.yaml introuvable (connexion à un serveur externe uniquement).",
		Ru: "Полный пакет сервера или config.yaml не найден (доступно только подключение к внешнему серверу).",
	},
	"幂等建库、导入静态数据与初始化默认档案": {
		En: "Idempotent schema migration, static catalog import, and default profile seeding",
		Fr: "Migration idempotente, import des données statiques et profil par défaut",
		Ru: "Идемпотентная миграция, импорт статических данных и базовый профиль",
	},
	"一次性前置": {
		En: "One-shot setup",
		Fr: "Initialisation unique",
		Ru: "Разовая подготовка",
	},
	"钓鱼、背包、任务等核心玩法计算": {
		En: "Core gameplay logic for fishing, inventory, and quests",
		Fr: "Logique de jeu : pêche, inventaire et quêtes",
		Ru: "Игровая логика: рыбалка, инвентарь и задания",
	},
	"处理登录认证与游戏实时连接转发": {
		En: "Authentication and realtime game connection forwarding",
		Fr: "Authentification et relais temps réel du client de jeu",
		Ru: "Авторизация и маршрутизация игровых подключений",
	},
	"Web 管理后台与玩家账号管理": {
		En: "Web admin console and player account management",
		Fr: "Console Web d’administration et gestion des comptes",
		Ru: "Веб-панель администратора и управление аккаунтами",
	},
	"托盘控制中心与内嵌管理面板（独立进程）": {
		En: "Tray control center and embedded management panel",
		Fr: "Centre de contrôle et panneau d’administration intégré",
		Ru: "Центр управления в трее и встроенная панель",
	},
	"一、玩家游戏账号（推荐 · 每账号独立存档）": {
		En: "1. Player Game Accounts (Recommended · Separate Save per Account)",
		Fr: "1. Comptes joueurs (Recommandé · sauvegarde par compte)",
		Ru: "1. Игровые аккаунты (Рекомендуется · отдельный профиль)",
	},
	"二、配置单账号（本机 config.yaml 兼容回退）": {
		En: "2. Configured Single Account (config.yaml Fallback)",
		Fr: "2. Compte unique de secours (config.yaml)",
		Ru: "2. Резервный аккаунт из config.yaml",
	},
	"三、重要区分：管理后台账号不能直接登录游戏": {
		En: "3. Important: Admin Console Accounts Cannot Sign In to Game",
		Fr: "3. Important : le compte admin ne permet pas d’entrer en jeu",
		Ru: "3. Важно: аккаунт админ-панели не подходит для входа в игру",
	},
	"四、开源声明与排障日志": {
		En: "4. Open-Source Notice & Diagnostic Logs",
		Fr: "4. Licence open source et journaux de diagnostic",
		Ru: "4. Открытая лицензия и журналы диагностики",
	},
	"正在执行连接与 443 端口诊断，请稍候…": {
		En: "Running connection and port 443 diagnostics, please wait…",
		Fr: "Diagnostic de connexion et du port 443 en cours…",
		Ru: "Выполняется диагностика подключения и порта 443…",
	},
	"点击「重新诊断」开始检测服务器连通性、本机 443 占用、Hosts 与证书": {
		En: "Click Re-run Diagnostics to check server reachability, port 443 ownership, Hosts, and certificates.",
		Fr: "Cliquez sur Relancer le diagnostic pour vérifier le serveur, le port 443, Hosts et les certificats.",
		Ru: "Нажмите «Повторить» для проверки сервера, порта 443, Hosts и сертификатов.",
	},
	"局域网反代模式，启动游戏时将自动配置本地代理映射": {
		En: "LAN proxy mode: local proxy Hosts mapping will be configured automatically when starting the game.",
		Fr: "Mode proxy LAN : le mappage Hosts du proxy local sera configuré automatiquement au lancement du jeu.",
		Ru: "Режим LAN-прокси: запись Hosts для локального прокси настроится автоматически при запуске игры.",
	},
	"主题设置": {
		En: "Themes",
		Fr: "Thèmes",
		Ru: "Темы",
	},
	"配色方案与自定义": {
		En: "Presets & custom accent",
		Fr: "Thèmes et couleur d’accent",
		Ru: "Темы и свой акцент",
	},
	"主题配色方案": {
		En: "Color Themes",
		Fr: "Thèmes de couleurs",
		Ru: "Цветовые темы",
	},
	"自定义强调色": {
		En: "Custom Accent Color",
		Fr: "Couleur d’accent personnalisée",
		Ru: "Свой акцентный цвет",
	},
	"点击预设色块或打开系统调色板，实时定制按钮、焦点边框与高亮强调色，并自动保存到配置。": {
		En: "Pick a preset swatch or open the Windows color picker to customize buttons, focus rings, and highlights (auto-saved).",
		Fr: "Choisissez une nuance ou ouvrez le sélecteur système pour personnaliser boutons, bordures actives et reflets (sauvegarde auto).",
		Ru: "Выберите готовый оттенок или откройте системную палитру для настройки кнопок, рамок фокуса и акцентов (автосохранение).",
	},
	"当前": {
		En: "Current",
		Fr: "Actuel",
		Ru: "Текущий",
	},
	"自定义取色…": {
		En: "Pick Color…",
		Fr: "Choisir…",
		Ru: "Выбрать цвет…",
	},
	"实时配色预览": {
		En: "Live Palette Preview",
		Fr: "Aperçu en direct",
		Ru: "Предпросмотр палитры",
	},
	"下方展示当前配色下的按钮、输入框焦点、状态标签与正文对比效果：": {
		En: "Preview of buttons, focused inputs, status badges, and text contrast with the active theme:",
		Fr: "Aperçu des boutons, champs actifs, badges d’état et contraste du texte avec le thème actuel :",
		Ru: "Предпросмотр кнопок, активного поля ввода, индикаторов состояния и контраста текста:",
	},
	"主按钮效果": {
		En: "Primary",
		Fr: "Principal",
		Ru: "Основная",
	},
	"次按钮效果": {
		En: "Secondary",
		Fr: "Secondaire",
		Ru: "Вторичная",
	},
	"恢复默认配色": {
		En: "Reset to Default",
		Fr: "Thème par défaut",
		Ru: "Сбросить тему",
	},
	"正常": {
		En: "OK",
		Fr: "OK",
		Ru: "Норма",
	},
	"注意": {
		En: "Warn",
		Fr: "Alerte",
		Ru: "Внимание",
	},
	"失败": {
		En: "Fail",
		Fr: "Échec",
		Ru: "Ошибка",
	},
	"深邃翡翠": {
		En: "Deep Emerald",
		Fr: "Émeraude sombre",
		Ru: "Глубокий изумруд",
	},
	"深色 · 经典翡翠绿": {
		En: "Dark · Classic emerald",
		Fr: "Sombre · Émeraude classique",
		Ru: "Тёмная · Изумрудная",
	},
	"午夜深海": {
		En: "Midnight Ocean",
		Fr: "Océan nocturne",
		Ru: "Полночный океан",
	},
	"深色 · 靛蓝与天青": {
		En: "Dark · Navy & sky cyan",
		Fr: "Sombre · Bleu nuit et cyan",
		Ru: "Тёмная · Синий и циан",
	},
	"黑曜琥珀": {
		En: "Obsidian Amber",
		Fr: "Ambre obsidienne",
		Ru: "Обсидиан и янтарь",
	},
	"深色 · 暖炭与琥珀金": {
		En: "Dark · Warm charcoal & gold",
		Fr: "Sombre · Charbon et ambre",
		Ru: "Тёмная · Уголь и янтарь",
	},
	"星云极光": {
		En: "Nebula Violet",
		Fr: "Nébuleuse violette",
		Ru: "Фиолетовая туманность",
	},
	"深色 · 暗紫与极光紫": {
		En: "Dark · Indigo & aurora violet",
		Fr: "Sombre · Indigo et aurore",
		Ru: "Тёмная · Индиго и фиолет",
	},
	"暗夜绯红": {
		En: "Crimson Graphite",
		Fr: "Graphite cramoisi",
		Ru: "Тёмный кармин",
	},
	"深色 · 石墨与绯樱红": {
		En: "Dark · Graphite & rose crimson",
		Fr: "Sombre · Graphite et rose",
		Ru: "Тёмная · Графит и роза",
	},
	"清爽浅色": {
		En: "Crisp Light",
		Fr: "Clair épuré",
		Ru: "Светлая тема",
	},
	"浅色 · 明亮护眼模式": {
		En: "Light · Clean bright surface",
		Fr: "Clair · Surface lumineuse",
		Ru: "Светлая · Чистая палитра",
	},
	"极简黑白": {
		En: "Monochrome Noir",
		Fr: "Noir monochrome",
		Ru: "Чёрно-белая тёмная",
	},
	"深色 · 纯粹黑白极简": {
		En: "Dark · Pure monochrome minimal",
		Fr: "Sombre · Monochrome minimaliste",
		Ru: "Тёмная · Чистый монохром",
	},
	"纯净浅白": {
		En: "Monochrome Paper",
		Fr: "Blanc monochrome",
		Ru: "Чистый светлый монохром",
	},
	"浅色 · 极简黑白纸感": {
		En: "Light · Crisp monochrome paper",
		Fr: "Clair · Papier monochrome net",
		Ru: "Светлая · Контрастный монохром",
	},
	"纯白": {
		En: "Pure White",
		Fr: "Blanc pur",
		Ru: "Чистый белый",
	},
	"曜石黑": {
		En: "Obsidian Black",
		Fr: "Noir obsidienne",
		Ru: "Обсидиановый чёрный",
	},
	"请输入局域网 IP，如 192.168.1.100:443 或 26.x.x.x:26": {
		En: "Enter LAN IP, e.g. 192.168.1.100:443 or 26.x.x.x:26",
		Fr: "Saisissez l’IP LAN, ex. 192.168.1.100:443 ou 26.x.x.x:26",
		Ru: "Введите IP локальной сети, напр. 192.168.1.100:443 или 26.x.x.x:26",
	},
	"局域网客户端": {
		En: "LAN Client",
		Fr: "Client LAN",
		Ru: "Клиент ЛВС",
	},
	"本机443代理": {
		En: "Local 443 Proxy",
		Fr: "Proxy local 443",
		Ru: "Локальный прокси 443",
	},
	"局域网客户端 · 无需本机开服": {
		En: "LAN Client · No local server needed",
		Fr: "Client LAN · Aucun serveur local requis",
		Ru: "Клиент ЛВС · локальный сервер не нужен",
	},
	"仅房主电脑需要启动服务端；加入他人房间只需填写房主局域网或虚拟局域网 IP 后登录启动即可。": {
		En: "Only the host PC needs to run the server. To join someone else's room, just enter the host LAN/virtual LAN IP, sign in, and launch.",
		Fr: "Seul l’hôte doit démarrer le serveur. Pour rejoindre une partie, entrez l’IP LAN ou VPN de l’hôte, connectez-vous et lancez le jeu.",
		Ru: "Запускать сервер нужно только хосту. Чтобы подключиться, введите LAN или виртуальный IP хоста, войдите и запустите игру.",
	},
	"本机开服 / 管理 →": {
		En: "Host / Server →",
		Fr: "Héberger / Gérer →",
		Ru: "Хост / Сервер →",
	},
	"当前为局域网模式，请填写房主局域网或虚拟局域网 IP（如 192.168.1.100:443 或 26.x.x.x:26）": {
		En: "LAN mode is active. Enter the host LAN or virtual LAN IP (e.g. 192.168.1.100:443 or 26.x.x.x:26).",
		Fr: "Le mode LAN est actif. Saisissez l’IP LAN ou VPN de l’hôte (ex. 192.168.1.100:443 ou 26.x.x.x:26).",
		Ru: "Выбран режим ЛВС. Укажите LAN или виртуальный IP хоста (напр. 192.168.1.100:443 или 26.x.x.x:26).",
	},
	"请填写服务器地址（本地一般为 127.0.0.1:443）": {
		En: "Enter the server address (usually 127.0.0.1:443 for local play).",
		Fr: "Saisissez l’adresse du serveur (généralement 127.0.0.1:443 en local).",
		Ru: "Укажите адрес сервера (для локальной игры обычно 127.0.0.1:443).",
	},
	"请填写登录账号": {
		En: "Please enter your account name.",
		Fr: "Veuillez saisir votre identifiant de compte.",
		Ru: "Введите имя учётной записи.",
	},
	"请输入账号密码后再登录": {
		En: "Please enter your password before signing in.",
		Fr: "Veuillez saisir votre mot de passe avant de vous connecter.",
		Ru: "Введите пароль перед входом.",
	},
	"0.0.0.0 是服务端监听地址，连接本机请填 127.0.0.1，局域网联机请填房主实际 IP": {
		En: "0.0.0.0 is a server bind address. Use 127.0.0.1 for local play or the host's actual IP for LAN.",
		Fr: "0.0.0.0 est une adresse d’écoute serveur. Utilisez 127.0.0.1 en local ou l’IP réelle de l’hôte en LAN.",
		Ru: "0.0.0.0 — адрес прослушивания сервера. Для локальной игры укажите 127.0.0.1, для ЛВС — реальный IP хоста.",
	},
	"提示：admin 为管理后台账号，登录游戏请使用玩家账号或默认 player": {
		En: "Tip: admin is for the Web Admin panel only. Use a player account or default 'player' to enter the game.",
		Fr: "Astuce : admin est réservé au panneau d’administration. Utilisez un compte joueur ou 'player' par défaut pour jouer.",
		Ru: "Подсказка: admin — только для панели управления. Для входа в игру используйте аккаунт игрока или player по умолчанию.",
	},
	"局域网模式无需启动本机服务：填房主 IP（支持 192.168.x / 26.x / 100.64.x 及 :26 等端口）；密码不落盘。": {
		En: "LAN mode needs no local server: enter the host IP (supports 192.168.x / 26.x / 100.64.x and custom ports like :26). Password is not saved.",
		Fr: "Le mode LAN ne nécessite aucun serveur local : saisissez l’IP de l’hôte (192.168.x / 26.x / 100.64.x et ports comme :26). Le mot de passe n’est pas enregistré.",
		Ru: "В режиме ЛВС локальный сервер не нужен: укажите IP хоста (поддержка 192.168.x / 26.x / 100.64.x и портов вроде :26). Пароль не сохраняется.",
	},
	"本地模式直连本机服务端（127.0.0.1）；密码只用于本次登录，不落盘。": {
		En: "Local mode connects directly to this PC's server (127.0.0.1). Password is used for login only and is never saved.",
		Fr: "Le mode local se connecte au serveur sur ce PC (127.0.0.1). Le mot de passe sert uniquement à la connexion et n’est pas enregistré.",
		Ru: "Локальный режим подключается к серверу на этом ПК (127.0.0.1). Пароль используется только для входа и не сохраняется.",
	},
	"虚拟局域网 (Radmin / 26段)": {
		En: "Virtual LAN (Radmin / 26.x)",
		Fr: "LAN virtuel (Radmin / 26.x)",
		Ru: "Виртуальная ЛВС (Radmin / 26.x)",
	},
	"虚拟局域网 (Hamachi / 25段)": {
		En: "Virtual LAN (Hamachi / 25.x)",
		Fr: "LAN virtuel (Hamachi / 25.x)",
		Ru: "Виртуальная ЛВС (Hamachi / 25.x)",
	},
	"虚拟局域网 (Tailscale / 蒲公英 / EasyTier)": {
		En: "Virtual LAN (Tailscale / CGNAT)",
		Fr: "LAN virtuel (Tailscale / CGNAT)",
		Ru: "Виртуальная ЛВС (Tailscale / CGNAT)",
	},
	"虚拟局域网 (TUN / 虚拟网卡)": {
		En: "Virtual LAN (TUN Adapter)",
		Fr: "LAN virtuel (Adaptateur TUN)",
		Ru: "Виртуальная ЛВС (TUN-адаптер)",
	},
	"贡献者名单": {
		En: "Contributors",
		Fr: "Contributeurs",
		Ru: "Участники проекта",
	},
	"致谢开源贡献者": {
		En: "Thanks to our contributors",
		Fr: "Merci à nos contributeurs",
		Ru: "Благодарность участникам",
	},
	"感谢每一位为本项目提交代码、反馈问题、参与测试的贡献者": {
		En: "Thanks to everyone who contributed code, reported issues, or helped with testing.",
		Fr: "Merci à toutes les personnes qui ont contribué au code, signalé des problèmes ou participé aux tests.",
		Ru: "Спасибо всем, кто писал код, сообщал о проблемах или помогал с тестированием.",
	},
	"名单来自仓库的提交记录。还有许多贡献者没有 git 账号或未使用 git 协作，他们的帮助同样重要，无法在此逐一列出。同时感谢广大玩家提供的 bug 反馈与参与测试，你们的每一条反馈都在让这个项目变得更好。": {
		En: "This list comes from the repository's commit history. Many other contributors have no git account or did not use git, and their help matters just as much, though they cannot all be listed here. We also thank all players who reported bugs and took part in testing — every report makes this project better.",
		Fr: "Cette liste provient de l'historique des commits du dépôt. De nombreux autres contributeurs n'ont pas de compte git ou n'utilisent pas git ; leur aide compte tout autant, mais ils ne peuvent pas tous être listés ici. Nous remercions également tous les joueurs qui ont signalé des bugs et participé aux tests : chaque retour rend ce projet meilleur.",
		Ru: "Этот список составлен по истории коммитов репозитория. Многие участники не имеют аккаунта git или не использовали git, и их помощь столь же важна, но перечислить всех здесь невозможно. Отдельная благодарность всем игрокам за сообщения об ошибках и участие в тестировании — каждая обратная связь делает проект лучше.",
	},
	"以下名单排名不分先后": {
		En: "Listed in no particular order",
		Fr: "Liste sans ordre particulier",
		Ru: "Порядок перечисления не имеет значения",
	},
	"点击头像或名称可打开 GitHub 主页": {
		En: "Click an avatar or name to open their GitHub profile",
		Fr: "Cliquez sur un avatar ou un nom pour ouvrir le profil GitHub",
		Ru: "Нажмите на аватар или имя, чтобы открыть профиль GitHub",
	},
	"刷新名单": {
		En: "Refresh List",
		Fr: "Actualiser la liste",
		Ru: "Обновить список",
	},
	"正在同步最新名单…": {
		En: "Syncing latest contributors…",
		Fr: "Synchronisation des contributeurs…",
		Ru: "Синхронизация списка…",
	},
	"已实时同步": {
		En: "Live synced",
		Fr: "Synchronisé en direct",
		Ru: "Синхронизировано",
	},
	"离线内置名单": {
		En: "Built-in release data",
		Fr: "Liste intégrée hors ligne",
		Ru: "Встроенный список релиза",
	},
	"本地缓存名单": {
		En: "Cached list",
		Fr: "Liste en cache",
		Ru: "Кэшированный список",
	},
	"镜像同步名单": {
		En: "Mirror synced",
		Fr: "Synchronisé via miroir",
		Ru: "Синхронизировано через зеркало",
	},
	"已发现 %d 位新贡献者": {
		En: "Found %d new contributors",
		Fr: "%d nouveaux contributeurs détectés",
		Ru: "Найдено новых участников: %d",
	},
	"开源项目凝聚了众多开发者的贡献；点击卡片可跳转其 GitHub 主页。": {
		En: "This open-source project thrives on developer contributions. Click any card to open their GitHub profile.",
		Fr: "Ce projet open source vit grâce aux contributions des développeurs. Cliquez sur une carte pour ouvrir leur profil GitHub.",
		Ru: "Этот проект с открытым исходным кодом развивается благодаря разработчикам. Нажмите на карточку, чтобы открыть профиль GitHub.",
	},
	"感谢以上所有在 GitHub 提交记录中做出贡献的朋友，以及社区内协助测试、翻译、反馈问题的每一位成员。": {
		En: "Thanks to everyone who contributed on GitHub, as well as every community member helping with testing, translation, and feedback.",
		Fr: "Merci à toutes les personnes ayant contribué sur GitHub, ainsi qu'à chaque membre de la communauté aidant aux tests, traductions et retours.",
		Ru: "Спасибо всем, кто внёс вклад на GitHub, а также каждому участнику сообщества за тестирование, переводы и отзывы.",
	},
	"（报告已保存）": {
		En: " (Report saved)",
		Fr: " (Rapport enregistré)",
		Ru: " (Отчёт сохранён)",
	},
	"正在按序初始化并启动本机服务器…": {
		En: "Initializing and starting local server components in order…",
		Fr: "Initialisation et démarrage des composants du serveur local…",
		Ru: "Инициализация и запуск локальных компонентов сервера…",
	},
	"正在停止本机服务器组件…": {
		En: "Stopping local server components…",
		Fr: "Arrêt des composants du serveur local…",
		Ru: "Остановка локальных компонентов сервера…",
	},
	"正在重启本机服务器组件…": {
		En: "Restarting local server components…",
		Fr: "Redémarrage des composants du serveur local…",
		Ru: "Перезапуск локальных компонентов сервера…",
	},
	"已停止本机服务器组件": {
		En: "Local server components stopped",
		Fr: "Composants du serveur local arrêtés",
		Ru: "Локальные компоненты сервера остановлены",
	},
	"本机服务器组件已就绪": {
		En: "Local server components are ready",
		Fr: "Les composants du serveur local sont prêts",
		Ru: "Локальные компоненты сервера готовы",
	},
	"组件还在启动中，稍后会自动刷新状态": {
		En: "Components are still starting; status will refresh automatically",
		Fr: "Les composants démarrent encore ; l’état sera actualisé automatiquement",
		Ru: "Компоненты ещё запускаются; статус обновится автоматически",
	},
	"正在执行 seed.exe 初始化数据库与静态数据…": {
		En: "Running seed.exe to initialize database and static data…",
		Fr: "Exécution de seed.exe pour initialiser la base et les données statiques…",
		Ru: "Выполняется seed.exe для инициализации БД и статических данных…",
	},
	"seed.exe 数据库与静态数据初始化完成": {
		En: "seed.exe database and static data initialization complete",
		Fr: "Initialisation de la base et des données statiques par seed.exe terminée",
		Ru: "Инициализация БД и статических данных seed.exe завершена",
	},
	"管理后台尚未启动，请先在「服务器管理」启动 admin.exe 或 launcher.exe": {
		En: "Admin Console is not running. Start admin.exe or launcher.exe in the Servers tab first.",
		Fr: "La console d’administration n’est pas démarrée. Lancez admin.exe ou launcher.exe dans l’onglet Serveurs.",
		Ru: "Админ-панель не запущена. Сначала запустите admin.exe или launcher.exe на вкладке «Серверы».",
	},
	"launcher.exe 尚未启动，请先点击右侧「启动」按钮": {
		En: "launcher.exe is not running yet. Click Start on the right first.",
		Fr: "launcher.exe n’est pas encore démarré. Cliquez d’abord sur Démarrer à droite.",
		Ru: "launcher.exe ещё не запущен. Сначала нажмите «Запуск» справа.",
	},
	"日志目录尚未生成，请先启动一次服务端组件": {
		En: "Logs directory has not been created yet. Start the server components once first.",
		Fr: "Le dossier des journaux n’existe pas encore. Démarrez d’abord les composants serveur.",
		Ru: "Папка журналов ещё не создана. Сначала запустите компоненты сервера.",
	},
	"隧道 :9401 · 监控 :9502": {
		En: "Tunnel :9401 · Metrics :9502",
		Fr: "Tunnel :9401 · Métriques :9502",
		Ru: "Туннель :9401 · Мониторинг :9502",
	},
	"找不到 config.yaml：请确认 RF4 开源版启动器.exe 与 config.yaml 在同一目录或上级目录": {
		En: "config.yaml not found: ensure the RF4 open-source launcher is in the same or parent directory as config.yaml.",
		Fr: "config.yaml introuvable : placez le lanceur RF4 open source dans le même dossier ou le dossier parent de config.yaml.",
		Ru: "Файл config.yaml не найден: убедитесь, что лаунчер RF4 с открытым исходным кодом находится рядом с config.yaml или в подпапке.",
	},
	"服务器正在启动中，请稍候": {
		En: "Server is starting, please wait",
		Fr: "Le serveur démarre, veuillez patienter",
		Ru: "Сервер запускается, подождите",
	},
	"服务器组件还没全部就绪，可以稍后在界面重试": {
		En: "Not all server components are ready yet; you can retry in a moment",
		Fr: "Tous les composants serveur ne sont pas encore prêts ; réessayez dans un instant",
		Ru: "Не все компоненты сервера ещё готовы; повторите попытку позже",
	},
	"服务端管理器未初始化": {
		En: "Server manager is not initialized",
		Fr: "Le gestionnaire de serveur n’est pas initialisé",
		Ru: "Менеджер сервера не инициализирован",
	},
	"seed.exe 正在运行中，请稍候": {
		En: "seed.exe is currently running, please wait",
		Fr: "seed.exe est en cours d’exécution, veuillez patienter",
		Ru: "seed.exe сейчас выполняется, подождите",
	},
	"已自动识别游戏目录并载入登录缓存，可直接启动游戏": {
		En: "Detected game directory and loaded local session; you can start the game directly.",
		Fr: "Dossier du jeu détecté et session locale chargée ; vous pouvez lancer le jeu.",
		Ru: "Папка игры найдена и локальный сеанс загружен; можно сразу запускать игру.",
	},
	"本地登录缓存不可用，请重新登录": {
		En: "Local login session is unavailable; please sign in again.",
		Fr: "La session locale est indisponible ; veuillez vous reconnecter.",
		Ru: "Локальный сеанс недоступен; войдите снова.",
	},
	"已载入有效期内的本地登录缓存（暂未连上服务器校验），确认游戏目录后可主动启动": {
		En: "Loaded valid local login session (server unreachable for verification); confirm game directory and start when ready.",
		Fr: "Session locale valide chargée (serveur inaccessible pour vérification) ; vérifiez le dossier du jeu avant de lancer.",
		Ru: "Загружен действующий локальный сеанс (сервер недоступен для проверки); подтвердите папку игры и запускайте.",
	},
	"已载入有效期内的本地登录缓存，确认游戏目录后可主动启动": {
		En: "Loaded valid local login session; confirm the game directory and click Start game.",
		Fr: "Session locale valide chargée ; vérifiez le dossier du jeu puis lancez le jeu.",
		Ru: "Загружен действующий локальный сеанс; проверьте папку игры и запустите игру.",
	},
	"登录状态已失效（密码可能已修改或账号已停用），请重新登录": {
		En: "Sign-in session is no longer valid (password changed or account disabled); please sign in again.",
		Fr: "La session n’est plus valide (mot de passe modifié ou compte désactivé) ; veuillez vous reconnecter.",
		Ru: "Сеанс входа недействителен (пароль изменён или аккаунт отключён); войдите снова.",
	},
	"账号或密码错误": {
		En: "Incorrect account or password",
		Fr: "Compte ou mot de passe incorrect",
		Ru: "Неверный аккаунт или пароль",
	},
	"请填写账号和密码": {
		En: "Enter your account and password",
		Fr: "Saisissez votre compte et votre mot de passe",
		Ru: "Введите аккаунт и пароль",
	},
	"请填写服务器 IP/地址": {
		En: "Enter the server IP or address",
		Fr: "Saisissez l’IP ou l’adresse du serveur",
		Ru: "Введите IP или адрес сервера",
	},
	"服务器地址为空": {
		En: "Server address is empty",
		Fr: "L’adresse du serveur est vide",
		Ru: "Адрес сервера пуст",
	},
	"请填写游戏根目录": {
		En: "Enter the game root directory",
		Fr: "Saisissez le dossier racine du jeu",
		Ru: "Укажите корневую папку игры",
	},
	"请填写游戏根目录，或点击「浏览…」选择 rf4_x64.exe": {
		En: "Enter the game directory, or click Browse… to select rf4_x64.exe",
		Fr: "Saisissez le dossier du jeu ou cliquez sur Parcourir… pour choisir rf4_x64.exe",
		Ru: "Укажите папку игры или нажмите «Обзор…» и выберите rf4_x64.exe",
	},
	"登录尝试过于频繁，请稍后重试": {
		En: "Too many sign-in attempts; please try again later",
		Fr: "Trop de tentatives de connexion ; réessayez plus tard",
		Ru: "Слишком много попыток входа; повторите позже",
	},
	"登录请求被网关拒绝": {
		En: "Sign-in request was rejected by the gateway",
		Fr: "La demande de connexion a été refusée par la passerelle",
		Ru: "Запрос входа отклонён шлюзом",
	},
	"网关登录或证书服务暂不可用": {
		En: "Gateway login or certificate service is temporarily unavailable",
		Fr: "Le service de connexion ou de certificat de la passerelle est temporairement indisponible",
		Ru: "Служба входа или сертификатов шлюза временно недоступна",
	},
	"登录响应证书与 TLS 对端证书不一致": {
		En: "Login response certificate does not match the TLS peer certificate",
		Fr: "Le certificat de la réponse de connexion ne correspond pas au certificat TLS",
		Ru: "Сертификат ответа входа не совпадает с сертификатом TLS",
	},
	"登录响应缺少有效令牌或到期时间": {
		En: "Login response is missing a valid token or expiration time",
		Fr: "La réponse de connexion ne contient pas de jeton valide ou de date d’expiration",
		Ru: "В ответе входа отсутствует действительный токен или срок действия",
	},
	"登录响应超出大小限制": {
		En: "Login response exceeded size limit",
		Fr: "La réponse de connexion dépasse la taille maximale",
		Ru: "Ответ входа превысил допустимый размер",
	},
	"登录缓存不完整": {
		En: "Cached login session is incomplete",
		Fr: "Le cache de connexion est incomplet",
		Ru: "Кэш сеанса входа неполон",
	},
	"登录缓存属于其他服务器": {
		En: "Cached login belongs to a different server",
		Fr: "La session en cache appartient à un autre serveur",
		Ru: "Кэш входа относится к другому серверу",
	},
	"登录缓存属于其他账号": {
		En: "Cached login belongs to a different account",
		Fr: "La session en cache appartient à un autre compte",
		Ru: "Кэш входа относится к другому аккаунту",
	},
	"登录令牌已过期，请重新登录": {
		En: "Login token expired; please sign in again",
		Fr: "Le jeton de connexion a expiré ; veuillez vous reconnecter",
		Ru: "Срок действия токена истёк; войдите снова",
	},
	"服务器证书已变化，请重新登录": {
		En: "Server certificate changed; please sign in again",
		Fr: "Le certificat du serveur a changé ; veuillez vous reconnecter",
		Ru: "Сертификат сервера изменился; войдите снова",
	},
	"当前默认关闭自助注册（gateway.player_register_enabled: false），需由管理员创建": {
		En: "Self-registration is disabled by default (gateway.player_register_enabled: false); accounts must be created by an admin",
		Fr: "L’inscription libre est désactivée par défaut (gateway.player_register_enabled: false) ; un administrateur doit créer le compte",
		Ru: "Саморегистрация по умолчанию отключена (gateway.player_register_enabled: false); аккаунты создаёт администратор",
	},
	"本机已开启个人中心自助注册（gateway.player_register_enabled: true），也可在 /portal/ 注册": {
		En: "Local self-registration is enabled (gateway.player_register_enabled: true); you can also register at /portal/",
		Fr: "L’inscription libre est activée localement (gateway.player_register_enabled: true) ; vous pouvez aussi vous inscrire sur /portal/",
		Ru: "Локальная саморегистрация включена (gateway.player_register_enabled: true); также можно зарегистрироваться на /portal/",
	},
	"1. 玩家账号存放在服务端数据库 gw_account 表，由服主/管理员在管理后台「玩家账号」页创建与重置密码。": {
		En: "1. Player accounts are stored in the gw_account table and created or reset by the server admin on the Player Accounts page.",
		Fr: "1. Les comptes joueurs sont enregistrés dans la table gw_account et gérés par l’administrateur dans la page Comptes joueurs.",
		Ru: "1. Игровые аккаунты хранятся в таблице gw_account и создаются или сбрасываются администратором на странице «Аккаунты игроков».",
	},
	"；玩家账号仅用于登录游戏与个人中心，不具备管理后台权限。": {
		En: "; player accounts are used only for signing in to the game and portal, without Admin Console access.",
		Fr: " ; les comptes joueurs servent uniquement au jeu et au portail, sans accès à l’administration.",
		Ru: "; игровые аккаунты предназначены только для игры и портала, без доступа к админ-панели.",
	},
	"1. 服务端网关在未命中 gw_account 时，会回退校验 config.yaml 的 gateway.login_account 与 gateway.login_password。": {
		En: "1. When gw_account has no matching user, the gateway falls back to gateway.login_account and gateway.login_password in config.yaml.",
		Fr: "1. Si aucun compte gw_account ne correspond, la passerelle vérifie gateway.login_account et gateway.login_password dans config.yaml.",
		Ru: "1. Если пользователь не найден в gw_account, шлюз проверяет gateway.login_account и gateway.login_password из config.yaml.",
	},
	"2. 模板默认值为 player / player123（按来源 IP 分配或复用存档 UID）；请勿在公网/多人环境沿用弱口令。": {
		En: "2. The template defaults are player / player123 (UID assigned by client IP). Do not keep weak passwords in shared environments.",
		Fr: "2. Les valeurs par défaut sont player / player123 (UID selon l’IP). Évitez les mots de passe faibles en réseau partagé.",
		Ru: "2. По умолчанию используется player / player123 (UID по IP). Не оставляйте слабый пароль в общей сети.",
	},
	"1. 本机 config.yaml 未配置 gateway.login_account / login_password（已禁用配置单账号回退）。": {
		En: "1. Local config.yaml has no gateway.login_account / login_password configured (single-account fallback is disabled).",
		Fr: "1. config.yaml local ne définit pas gateway.login_account / login_password (secours désactivé).",
		Ru: "1. В локальном config.yaml не заданы gateway.login_account / login_password (резервный вход отключён).",
	},
	"2. 请直接由管理员在管理后台「玩家账号」页创建游戏账号后登录。": {
		En: "2. Ask the administrator to create a game account in the Admin Console Player Accounts page.",
		Fr: "2. Demandez à l’administrateur de créer un compte de jeu dans la page Comptes joueurs.",
		Ru: "2. Попросите администратора создать игровой аккаунт на странице «Аккаунты игроков» в админ-панели.",
	},
	"2. 游戏登录接口 /api/join-login 不会验证 admin_user 表；用管理后台账号直接登录游戏会提示账号或密码错误。": {
		En: "2. The game sign-in endpoint /api/join-login never checks admin_user; signing in to the game with an admin account will fail.",
		Fr: "2. L’API de connexion /api/join-login ne vérifie pas admin_user ; un compte admin échouera en jeu.",
		Ru: "2. Точка входа /api/join-login не проверяет admin_user; вход в игру под аккаунтом администратора вернёт ошибку.",
	},
	"配置单账号来自本机 config.yaml 的 gateway.login_account / login_password（默认 player / player123）": {
		En: "Single account comes from local config.yaml gateway.login_account / login_password (default player / player123).",
		Fr: "Le compte unique provient de config.yaml (gateway.login_account / login_password, par défaut player / player123).",
		Ru: "Одиночный аккаунт задан в локальном config.yaml (gateway.login_account / login_password, по умолчанию player / player123).",
	},
	"配置单账号来自本机 config.yaml 的 gateway.login_account / login_password（密码以本机 config.yaml 为准）": {
		En: "Single account comes from local config.yaml gateway.login_account / login_password (using your configured password).",
		Fr: "Le compte unique provient de config.yaml (gateway.login_account / login_password, mot de passe configuré).",
		Ru: "Одиночный аккаунт задан в локальном config.yaml (используется настроенный пароль).",
	},
	"本机未配置 gateway.login_account，请由管理员登录管理后台（admin）在「玩家账号」页创建游戏账号": {
		En: "gateway.login_account is not set locally; sign in to Admin Console to create a player account.",
		Fr: "gateway.login_account n’est pas configuré ; créez un compte joueur depuis la console d’administration.",
		Ru: "Локально gateway.login_account не задан; создайте аккаунт игрока в админ-панели.",
	},
	"玩家账号由管理员在后台「玩家账号」页创建，或通过个人中心 /portal/ 注册；忘记密码请联系管理员重置": {
		En: "Player accounts are created by an admin in Player Accounts or registered at /portal/; ask an admin to reset forgotten passwords.",
		Fr: "Les comptes joueurs sont créés par l’administrateur ou sur /portal/ ; contactez l’administrateur en cas d’oubli.",
		Ru: "Аккаунты игроков создаются администратором или на /portal/; для сброса пароля обратитесь к администратору.",
	},
	"玩家账号由管理员在管理后台「玩家账号」页创建（当前关闭自助注册）；忘记密码请联系管理员重置": {
		En: "Player accounts are created by an admin in Player Accounts (self-registration is off); ask an admin to reset forgotten passwords.",
		Fr: "Les comptes joueurs sont créés par l’administrateur (inscription libre fermée) ; contactez l’administrateur en cas d’oubli.",
		Ru: "Аккаунты игроков создаются администратором (саморегистрация отключена); для сброса пароля обратитесь к администратору.",
	},
	"本机未检测到完整服务端包；若连本地服务端，默认配置账号见服务端 config.yaml（模板为 player / player123）或由管理员在后台创建": {
		En: "No full server package detected locally; check server config.yaml (default player / player123) or ask an admin.",
		Fr: "Aucun paquet serveur complet détecté ; consultez config.yaml du serveur (player / player123) ou demandez à l’administrateur.",
		Ru: "Полный пакет сервера не обнаружен; проверьте config.yaml сервера (по умолчанию player / player123) или обратитесь к администратору.",
	},
	"游戏账号密码由服主在管理后台「玩家账号」页创建并提供（或开启自助注册后在 /portal/ 注册）；admin 账号不能登录游戏": {
		En: "Game accounts are provided by the host via Player Accounts (or /portal/ if enabled); admin accounts cannot sign in to the game.",
		Fr: "Les comptes de jeu sont fournis par l’hôte (ou via /portal/ si activé) ; les comptes admin ne peuvent pas jouer.",
		Ru: "Игровые аккаунты выдаёт владелец сервера (или регистрация на /portal/); аккаунт admin не подходит для входа в игру.",
	},
	"hosts 已恢复官方解析": {
		En: "Hosts restored to official resolution",
		Fr: "Hosts rétabli vers les serveurs officiels",
		Ru: "Hosts восстановлен к официальным адресам",
	},
	"hosts 已是官方解析": {
		En: "Hosts already uses official resolution",
		Fr: "Hosts utilise déjà la résolution officielle",
		Ru: "Hosts уже настроен на официальные адреса",
	},
	"已移除本服证书": {
		En: "Removed local server certificates",
		Fr: "Certificats du serveur local supprimés",
		Ru: "Сертификаты локального сервера удалены",
	},
	"证书存储中没有本服证书": {
		En: "No local server certificate found in store",
		Fr: "Aucun certificat du serveur local dans le magasin",
		Ru: "Сертификаты локального сервера в хранилище не найдены",
	},
	"没有福袋补丁安装记录": {
		En: "No lucky-bag pond patch installation record found",
		Fr: "Aucune trace d’installation du patch bassin",
		Ru: "Записей об установке патча не найдено",
	},
	"客户端文件保持原始版本；.rf4-local / .rf4-mod 内的备份已保留。": {
		En: "Client files remain unmodified; backups inside .rf4-local / .rf4-mod were preserved.",
		Fr: "Les fichiers du client restent intacts ; les sauvegardes dans .rf4-local / .rf4-mod sont conservées.",
		Ru: "Файлы клиента не изменены; резервные копии в .rf4-local / .rf4-mod сохранены.",
	},
	"HTTPS 证书": {
		En: "HTTPS certificate",
		Fr: "Certificat HTTPS",
		Ru: "Сертификат HTTPS",
	},
	"Hosts 映射": {
		En: "Hosts mapping",
		Fr: "Mappage Hosts",
		Ru: "Записи Hosts",
	},
	"DNS 缓存": {
		En: "DNS cache",
		Fr: "Cache DNS",
		Ru: "Кэш DNS",
	},
	"游戏正在运行，请先退出游戏再还原 GameAssembly.dll": {
		En: "Game is running; exit the game before restoring GameAssembly.dll",
		Fr: "Le jeu est en cours d’exécution ; quittez-le avant de restaurer GameAssembly.dll",
		Ru: "Игра запущена; закройте игру перед восстановлением GameAssembly.dll",
	},
	"hosts 文件无法读取": {
		En: "Unable to read Hosts file",
		Fr: "Impossible de lire le fichier Hosts",
		Ru: "Не удалось прочитать файл Hosts",
	},
	"未知程序": {
		En: "Unknown process",
		Fr: "Processus inconnu",
		Ru: "Неизвестный процесс",
	},
	"登录并启动游戏": {
		En: "Sign in and start",
		Fr: "Connexion et lancement",
		Ru: "Войти и запустить",
	},
	"正在登录并启动…": {
		En: "Signing in and starting…",
		Fr: "Connexion et démarrage…",
		Ru: "Вход и запуск…",
	},
	"正在登录服务器，登录成功后会自动启动游戏…": {
		En: "Signing in; the game will start automatically after sign-in…",
		Fr: "Connexion au serveur ; le jeu démarrera automatiquement après la connexion…",
		Ru: "Выполняется вход; игра запустится автоматически после успешного входа…",
	},
	"登录成功，正在启动游戏…": {
		En: "Signed in; starting the game…",
		Fr: "Connexion réussie ; démarrage du jeu…",
		Ru: "Вход выполнен; запуск игры…",
	},
	"请填写登录账号后启动游戏": {
		En: "Enter your account name to start",
		Fr: "Saisissez votre compte pour démarrer",
		Ru: "Введите имя учётной записи для запуска",
	},
	"请填写密码后启动游戏": {
		En: "Enter your password to start",
		Fr: "Saisissez votre mot de passe pour démarrer",
		Ru: "Введите пароль для запуска",
	},
	"请重新输入密码后登录": {
		En: "Enter your password again to sign in",
		Fr: "Saisissez à nouveau le mot de passe pour vous connecter",
		Ru: "Введите пароль ещё раз, чтобы войти",
	},
	"会话已被服务端吊销（密码被修改、账号被停用或登录失效），请重新输入密码后再启动": {
		En: "The server has revoked this session (password changed, account disabled, or sign-in expired). Enter your password again to start.",
		Fr: "Le serveur a révoqué cette session (mot de passe modifié, compte désactivé ou connexion expirée). Saisissez à nouveau le mot de passe avant de démarrer.",
		Ru: "Сервер аннулировал эту сессию (пароль изменён, учётная запись отключена или вход истёк). Введите пароль заново, чтобы запустить.",
	},
	"游戏已启动，启动器保持运行（手动关闭启动器时才会停止本地服务）": {
		En: "Game launched. Launcher will stay open (local server stops only when you close the launcher).",
		Fr: "Jeu lancé. Le lanceur reste ouvert (le serveur local ne s’arrête que lorsque vous fermez le lanceur).",
		Ru: "Игра запущена. Лаунчер останется открытым (локальный сервер остановится только при ручном закрытии лаунчера).",
	},
	"游戏启动后立即退出，请查看错误弹窗说明后重试": {
		En: "The game exited immediately after launch. Check the error dialog and try again.",
		Fr: "Le jeu s’est fermé immédiatement après le lancement. Consultez la fenêtre d’erreur puis réessayez.",
		Ru: "Игра завершилась сразу после запуска. Проверьте окно ошибки и повторите попытку.",
	},
	"游戏运行中": {
		En: "Game running",
		Fr: "Jeu en cours",
		Ru: "Игра запущена",
	},
	"游戏已经在运行，请先退出当前游戏后再启动": {
		En: "The game is already running. Exit the current game before starting it again.",
		Fr: "Le jeu est déjà en cours. Quittez la partie actuelle avant de le relancer.",
		Ru: "Игра уже запущена. Закройте текущую игру перед повторным запуском.",
	},
}
