package joini18n

import (
	"fmt"
	"regexp"
	"strings"
)

// Default is the source language used by the join launcher UI.
const Default = "zh"

type Language struct {
	Code   string
	Native string
}

var supported = []Language{
	{Code: "zh", Native: "简体中文"},
	{Code: "en", Native: "English"},
	{Code: "ja", Native: "日本語"},
	{Code: "fr", Native: "Français"},
	{Code: "ru", Native: "Русский"},
}

// Supported returns the languages shared with the launcher control panel.
func Supported() []Language {
	out := make([]Language, len(supported))
	copy(out, supported)
	return out
}

func IsSupported(code string) bool {
	for _, lang := range supported {
		if lang.Code == code {
			return true
		}
	}
	return false
}

func Native(code string) string {
	for _, lang := range supported {
		if lang.Code == code {
			return lang.Native
		}
	}
	return Native(Default)
}

func Next(code string) string {
	code = Normalize(code)
	for i, lang := range supported {
		if lang.Code == code {
			return supported[(i+1)%len(supported)].Code
		}
	}
	return Default
}

// Normalize accepts common locale tags as well as the UI language codes.
func Normalize(tag string) string {
	tag = strings.ToLower(strings.TrimSpace(tag))
	if i := strings.IndexAny(tag, "_,;"); i >= 0 {
		tag = tag[:i]
	}
	if i := strings.IndexByte(tag, '-'); i >= 0 {
		tag = tag[:i]
	}
	switch tag {
	case "zh", "chs", "cn":
		return "zh"
	case "en":
		return "en"
	case "ja":
		return "ja"
	case "fr":
		return "fr"
	case "ru":
		return "ru"
	default:
		return ""
	}
}

// Resolve applies the join launcher preference order: CLI > env > saved > OS > zh.
func Resolve(cli, env, saved, system string) string {
	for _, value := range []string{cli, env, saved, system} {
		if code := Normalize(value); code != "" {
			return code
		}
	}
	return Default
}

type translation struct {
	En string
	Ja string
	Fr string
	Ru string
}

// Text translates a complete user-facing string. The Chinese source is the key
// so existing join error paths can be localized at their display boundary
// without duplicating a second technical error model.
func Text(lang, source string) string {
	lang = Normalize(lang)
	if lang == "" {
		lang = Default
	}
	if lang == Default {
		return source
	}
	if item, ok := catalog[source]; ok {
		return item.forLanguage(lang, source)
	}
	for _, rule := range textRules {
		match := rule.pattern.FindStringSubmatch(source)
		if match == nil {
			continue
		}
		return fillTemplate(rule.text.forLanguage(lang, source), match)
	}
	return source
}

// Sprintf localizes a format string before formatting runtime values.
func Sprintf(lang, format string, args ...any) string {
	return fmt.Sprintf(Text(lang, format), args...)
}

func (t translation) forLanguage(lang, fallback string) string {
	var value string
	switch lang {
	case "en":
		value = t.En
	case "ja":
		value = t.Ja
	case "fr":
		value = t.Fr
	case "ru":
		value = t.Ru
	}
	if value == "" && lang != "en" {
		value = t.En
	}
	if value == "" {
		return fallback
	}
	return value
}

type textRule struct {
	pattern *regexp.Regexp
	text    translation
}

func fillTemplate(template string, match []string) string {
	for i := len(match) - 1; i >= 1; i-- {
		template = strings.ReplaceAll(template, fmt.Sprintf("${%d}", i), match[i])
	}
	return template
}

var textRules = []textRule{
	{
		pattern: regexp.MustCompile(`^已登录 · (.*)$`),
		text: translation{
			En: "Signed in · ${1}",
			Ja: "ログイン済み · ${1}",
			Fr: "Connecté · ${1}",
			Ru: "Вход выполнен · ${1}",
		},
	},
	{
		pattern: regexp.MustCompile(`^内置配置 · (.*)$`),
		text: translation{
			En: "Built-in config · ${1}",
			Ja: "組み込み設定 · ${1}",
			Fr: "Config intégrée · ${1}",
			Ru: "Встроенная конфигурация · ${1}",
		},
	},
	{
		pattern: regexp.MustCompile(`^已选择并保存：(.*)$`),
		text: translation{
			En: "Selected and saved: ${1}",
			Ja: "選択して保存しました: ${1}",
			Fr: "Sélectionné et enregistré : ${1}",
			Ru: "Выбрано и сохранено: ${1}",
		},
	},
	{
		pattern: regexp.MustCompile(`^已自动识别游戏目录：(.*)$`),
		text: translation{
			En: "Detected game directory: ${1}",
			Ja: "ゲームフォルダーを自動検出しました: ${1}",
			Fr: "Dossier du jeu détecté : ${1}",
			Ru: "Папка игры найдена: ${1}",
		},
	},
	{
		pattern: regexp.MustCompile(`^保存配置失败: (.*)$`),
		text: translation{
			En: "Failed to save configuration: ${1}",
			Ja: "設定の保存に失敗しました: ${1}",
			Fr: "Échec de l’enregistrement de la configuration : ${1}",
			Ru: "Не удалось сохранить конфигурацию: ${1}",
		},
	},
	{
		pattern: regexp.MustCompile(`^登录失败：(.*)；已使用有效期内的本地登录缓存，可主动启动游戏$`),
		text: translation{
			En: "Sign-in failed: ${1}. A valid local session was used; you can start the game.",
			Ja: "ログインに失敗しました: ${1}。有効なローカルセッションを使用します。ゲームを起動できます。",
			Fr: "Connexion impossible : ${1}. Une session locale valide a été utilisée ; vous pouvez lancer le jeu.",
			Ru: "Не удалось войти: ${1}. Использован действующий локальный сеанс; игру можно запустить.",
		},
	},
	{
		pattern: regexp.MustCompile(`^解析服务器配置失败: (.*)$`),
		text: translation{
			En: "Failed to resolve server configuration: ${1}",
			Ja: "サーバー設定の解決に失敗しました: ${1}",
			Fr: "Échec de la résolution de la configuration serveur : ${1}",
			Ru: "Не удалось определить конфигурацию сервера: ${1}",
		},
	},
	{
		pattern: regexp.MustCompile(`^游戏目录不存在或无法访问（网络盘/离线盘会超时）: (.*)$`),
		text: translation{
			En: "Game directory does not exist or is inaccessible (network/offline drives may time out): ${1}",
			Ja: "ゲームフォルダーが存在しないかアクセスできません（ネットワーク/オフラインドライブはタイムアウトする場合があります）: ${1}",
			Fr: "Le dossier du jeu est introuvable ou inaccessible (les lecteurs réseau/hors ligne peuvent expirer) : ${1}",
			Ru: "Папка игры не существует или недоступна (сетевые/автономные диски могут не отвечать): ${1}",
		},
	},
	{
		pattern: regexp.MustCompile(`^目录下没有 rf4_x64\.exe: (.*)$`),
		text: translation{
			En: "rf4_x64.exe was not found in the directory: ${1}",
			Ja: "フォルダー内に rf4_x64.exe がありません: ${1}",
			Fr: "rf4_x64.exe est absent du dossier : ${1}",
			Ru: "В папке нет rf4_x64.exe: ${1}",
		},
	},
	{
		pattern: regexp.MustCompile(`^创建服务器配置窗口失败: (.*)$`),
		text: translation{
			En: "Failed to create the server settings window: ${1}",
			Ja: "サーバー設定ウィンドウの作成に失敗しました: ${1}",
			Fr: "Échec de la création de la fenêtre de configuration serveur : ${1}",
			Ru: "Не удалось создать окно настроек сервера: ${1}",
		},
	},
	{
		pattern: regexp.MustCompile(`^程序发生异常：(.*)$`),
		text: translation{
			En: "The program encountered an error: ${1}",
			Ja: "プログラムでエラーが発生しました: ${1}",
			Fr: "Le programme a rencontré une erreur : ${1}",
			Ru: "В программе произошла ошибка: ${1}",
		},
	},
	{
		pattern: regexp.MustCompile(`^已修复 (.*)；部分失败：(.*)$`),
		text: translation{
			En: "Fixed ${1}; partially failed: ${2}",
			Ja: "修復済み: ${1}、一部失敗: ${2}",
			Fr: "Corrigé : ${1} ; échecs partiels : ${2}",
			Ru: "Исправлено: ${1}; частичные ошибки: ${2}",
		},
	},
	{
		pattern: regexp.MustCompile(`^修复失败：(.*)$`),
		text: translation{
			En: "Repair failed: ${1}",
			Ja: "修復に失敗しました: ${1}",
			Fr: "Échec de la réparation : ${1}",
			Ru: "Не удалось исправить: ${1}",
		},
	},
	{
		pattern: regexp.MustCompile(`^已自动修复：(.*)$`),
		text: translation{
			En: "Repaired automatically: ${1}",
			Ja: "自動修復済み: ${1}",
			Fr: "Réparé automatiquement : ${1}",
			Ru: "Исправлено автоматически: ${1}",
		},
	},
	{
		pattern: regexp.MustCompile(`^无法解析地址 (.*)，请检查服务器地址是否正确$`),
		text: translation{
			En: "Could not resolve ${1}. Check the server address.",
			Ja: "${1} を解決できません。サーバーアドレスを確認してください。",
			Fr: "Impossible de résoudre ${1}. Vérifiez l’adresse du serveur.",
			Ru: "Не удалось разрешить ${1}. Проверьте адрес сервера.",
		},
	},
	{
		pattern: regexp.MustCompile(`^无法连接(本地|局域网)服务端 (.*)（请确认.*）$`),
		text: translation{
			En: "Cannot connect to the ${1} server at ${2}. Make sure it is running and reachable.",
			Ja: "${1}サーバー ${2} に接続できません。起動状態と接続先を確認してください。",
			Fr: "Impossible de joindre le serveur ${1} à ${2}. Vérifiez qu’il fonctionne et qu’il est accessible.",
			Ru: "Не удалось подключиться к серверу ${1} по адресу ${2}. Проверьте, что он запущен и доступен.",
		},
	},
	{
		pattern: regexp.MustCompile(`^已连通(本地|局域网)服务端 (.*)（延迟 (.*) ms）$`),
		text: translation{
			En: "Connected to the ${1} server at ${2} (${3} ms)",
			Ja: "${1}サーバー ${2} に接続しました（${3} ms）",
			Fr: "Serveur ${1} ${2} joignable (${3} ms)",
			Ru: "Подключение к серверу ${1} ${2} установлено (${3} мс)",
		},
	},
	{
		pattern: regexp.MustCompile(`^Hosts 已配置，但系统 DNS 仍解析为 (.*)（可一键刷新 DNS 缓存）$`),
		text: translation{
			En: "Hosts is configured, but system DNS still resolves to ${1} (DNS cache can be refreshed automatically)",
			Ja: "Hosts は設定済みですが、システム DNS はまだ ${1} に解決します（DNS キャッシュを自動更新できます）",
			Fr: "Hosts est configuré, mais le DNS système résout encore ${1} (le cache DNS peut être actualisé automatiquement)",
			Ru: "Hosts настроен, но системный DNS всё ещё разрешает ${1} (кэш DNS можно обновить автоматически)",
		},
	},
	{
		pattern: regexp.MustCompile(`^证书加载失败：(.*)$`),
		text: translation{
			En: "Failed to load certificate: ${1}",
			Ja: "証明書の読み込みに失敗しました: ${1}",
			Fr: "Échec du chargement du certificat : ${1}",
			Ru: "Не удалось загрузить сертификат: ${1}",
		},
	},
	{
		pattern: regexp.MustCompile(`^证书文件不可用（(.*)）$`),
		text: translation{
			En: "Certificate file is unavailable (${1})",
			Ja: "証明書ファイルを使用できません（${1}）",
			Fr: "Fichier de certificat indisponible (${1})",
			Ru: "Файл сертификата недоступен (${1})",
		},
	},
	{
		pattern: regexp.MustCompile(`^证书已于 (.*) 过期，请联系服主更新证书$`),
		text: translation{
			En: "The certificate expired on ${1}. Ask the server owner to update it.",
			Ja: "証明書は ${1} に期限切れです。サーバー所有者に更新を依頼してください。",
			Fr: "Le certificat a expiré le ${1}. Demandez au propriétaire du serveur de le renouveler.",
			Ru: "Срок действия сертификата истёк ${1}. Попросите владельца сервера обновить его.",
		},
	},
	{
		pattern: regexp.MustCompile(`^已信任且有效（到期 (.*)）$`),
		text: translation{
			En: "Trusted and valid (expires ${1})",
			Ja: "信頼済みで有効です（有効期限 ${1}）",
			Fr: "Approuvé et valide (expire le ${1})",
			Ru: "Доверенный и действительный (до ${1})",
		},
	},
	{
		pattern: regexp.MustCompile(`^无法写入 (.*)（(.*)）$`),
		text: translation{
			En: "Cannot write to ${1} (${2})",
			Ja: "${1} に書き込めません（${2}）",
			Fr: "Impossible d’écrire dans ${1} (${2})",
			Ru: "Не удалось записать в ${1} (${2})",
		},
	},
	{
		pattern: regexp.MustCompile(`^本机登录代理正在运行（→ (.*):([0-9]+)）$`),
		text: translation{
			En: "Local sign-in proxy is running (→ ${1}:${2})",
			Ja: "ローカルログインプロキシが動作中です（→ ${1}:${2}）",
			Fr: "Le proxy de connexion local fonctionne (→ ${1}:${2})",
			Ru: "Локальный прокси входа работает (→ ${1}:${2})",
		},
	},
	{
		pattern: regexp.MustCompile(`^直连远端 (.*):443，无需占用本机 443$`),
		text: translation{
			En: "Direct connection to remote ${1}:443; local port 443 is not required",
			Ja: "リモート ${1}:443 に直接接続します。ローカル 443 は不要です",
			Fr: "Connexion directe au serveur distant ${1}:443 ; le port local 443 n’est pas nécessaire",
			Ru: "Прямое подключение к ${1}:443; локальный порт 443 не требуется",
		},
	},
	{
		pattern: regexp.MustCompile(`^本机网关 (.*) 未监听，请先启动服务端$`),
		text: translation{
			En: "Local gateway ${1} is not listening. Start the server first.",
			Ja: "ローカルゲートウェイ ${1} が待ち受けていません。先にサーバーを起動してください。",
			Fr: "La passerelle locale ${1} n’écoute pas. Démarrez d’abord le serveur.",
			Ru: "Локальный шлюз ${1} не прослушивается. Сначала запустите сервер.",
		},
	},
	{
		pattern: regexp.MustCompile(`^本机网关 (.*) 监听正常$`),
		text: translation{
			En: "Local gateway ${1} is listening",
			Ja: "ローカルゲートウェイ ${1} は正常に待ち受けています",
			Fr: "La passerelle locale ${1} écoute correctement",
			Ru: "Локальный шлюз ${1} работает",
		},
	},
	{
		pattern: regexp.MustCompile(`^未配置目录，已自动检测到：(.*)$`),
		text: translation{
			En: "No directory configured; detected automatically: ${1}",
			Ja: "フォルダー未設定。自動検出: ${1}",
			Fr: "Aucun dossier configuré ; détecté automatiquement : ${1}",
			Ru: "Папка не задана; найдена автоматически: ${1}",
		},
	},
	{
		pattern: regexp.MustCompile(`^客户端 DLL 检查失败：(.*)$`),
		text: translation{
			En: "Client DLL check failed: ${1}",
			Ja: "クライアント DLL の確認に失敗しました: ${1}",
			Fr: "Échec de la vérification de la DLL client : ${1}",
			Ru: "Ошибка проверки DLL клиента: ${1}",
		},
	},
	{
		pattern: regexp.MustCompile(`^无法读取配置文件（(.*)），可一键恢复默认$`),
		text: translation{
			En: "Cannot read the configuration file (${1}). Defaults can be restored automatically.",
			Ja: "設定ファイルを読み込めません（${1}）。既定値へ自動復元できます。",
			Fr: "Impossible de lire le fichier de configuration (${1}). Les valeurs par défaut peuvent être restaurées automatiquement.",
			Ru: "Не удалось прочитать файл конфигурации (${1}). Настройки по умолчанию можно восстановить автоматически.",
		},
	},
	{
		pattern: regexp.MustCompile(`^本地 join\.json 内容异常（(.*)），可一键重置$`),
		text: translation{
			En: "Local join.json is invalid (${1}) and can be reset automatically",
			Ja: "ローカル join.json の内容が不正です（${1}）。自動リセットできます",
			Fr: "Le fichier join.json local est invalide (${1}) et peut être réinitialisé automatiquement",
			Ru: "Локальный join.json содержит ошибку (${1}); его можно автоматически сбросить",
		},
	},
	{
		pattern: regexp.MustCompile(`^本机 443 已由服务端 (.*) \(PID ([0-9]+)\) 正常监听$`),
		text: translation{
			En: "Local port 443 is actively listened by server ${1} (PID ${2})",
			Ja: "ローカル 443 はサーバー ${1} (PID ${2}) により正常に待ち受け中です",
			Fr: "Le port local 443 est bien écouté par le serveur ${1} (PID ${2})",
			Ru: "Локальный порт 443 прослушивается сервером ${1} (PID ${2})",
		},
	},
	{
		pattern: regexp.MustCompile(`^本机 443 不是服务端占用，正被 (.*) \(PID ([0-9]+)\) 占用；请先在任务管理器或执行 taskkill /F /PID ([0-9]+) 杀掉该进程后重试$`),
		text: translation{
			En: "Local port 443 is NOT used by the server; it is occupied by ${1} (PID ${2}). Kill it in Task Manager or run taskkill /F /PID ${3} and retry.",
			Ja: "ローカル 443 はサーバーではなく ${1} (PID ${2}) に占有されています。タスクマネージャーまたは taskkill /F /PID ${3} で終了して再試行してください。",
			Fr: "Le port local 443 n’est PAS utilisé par le serveur mais par ${1} (PID ${2}). Terminez-le via le Gestionnaire des tâches ou taskkill /F /PID ${3} et réessayez.",
			Ru: "Локальный порт 443 занят НЕ сервером, а процессом ${1} (PID ${2}). Завершите его в Диспетчере задач или через taskkill /F /PID ${3} и повторите.",
		},
	},
	{
		pattern: regexp.MustCompile(`^本机 443 被 (.*) \(PID ([0-9]+)\) 占用，登录代理无法启动；请先在任务管理器或执行 taskkill /F /PID ([0-9]+) 杀掉该进程后重试$`),
		text: translation{
			En: "Local port 443 is occupied by ${1} (PID ${2}), blocking the login proxy. Kill it in Task Manager or run taskkill /F /PID ${3} and retry.",
			Ja: "ローカル 443 が ${1} (PID ${2}) に占有されプロキシを起動できません。タスクマネージャーまたは taskkill /F /PID ${3} で終了して再試行してください。",
			Fr: "Le port local 443 est occupé par ${1} (PID ${2}), bloquant le proxy. Terminez-le via le Gestionnaire des tâches ou taskkill /F /PID ${3} et réessayez.",
			Ru: "Локальный порт 443 занят процессом ${1} (PID ${2}); прокси входа не может запуститься. Завершите его или выполните taskkill /F /PID ${3} и повторите.",
		},
	},
	{
		pattern: regexp.MustCompile(`^本机 443 被本地服务端 (.*) \(PID ([0-9]+)\) 占用，无法启动 443 代理；请先停止本地服务端或执行 taskkill /F /PID ([0-9]+) 后重试$`),
		text: translation{
			En: "Local port 443 is occupied by local server ${1} (PID ${2}), blocking the proxy. Stop the local server or run taskkill /F /PID ${3} and retry.",
			Ja: "ローカル 443 がローカルサーバー ${1} (PID ${2}) に占有されプロキシを起動できません。ローカルサーバーを停止するか taskkill /F /PID ${3} を実行して再試行してください。",
			Fr: "Le port local 443 est occupé par le serveur local ${1} (PID ${2}), bloquant le proxy. Arrêtez-le ou exécutez taskkill /F /PID ${3} et réessayez.",
			Ru: "Локальный порт 443 занят локальным сервером ${1} (PID ${2}); прокси не может запуститься. Остановите сервер или выполните taskkill /F /PID ${3} и повторите.",
		},
	},
	{
		pattern: regexp.MustCompile(`^(.*) 当前被 (.*) \(PID ([0-9]+)\) 占用，并非服务端 gateway\.exe；请先杀掉该进程（taskkill /F /PID ([0-9]+)）后再启动服务端重试$`),
		text: translation{
			En: "${1} is occupied by ${2} (PID ${3}) instead of gateway.exe. Kill it (taskkill /F /PID ${4}), then start the server and retry.",
			Ja: "${1} は gateway.exe ではなく ${2} (PID ${3}) に占有されています。プロセスを終了（taskkill /F /PID ${4}）してからサーバーを起動し再試行してください。",
			Fr: "${1} est occupé par ${2} (PID ${3}) au lieu de gateway.exe. Terminez ce processus (taskkill /F /PID ${4}) puis relancez le serveur.",
			Ru: "Адрес ${1} занят процессом ${2} (PID ${3}), а не gateway.exe. Завершите процесс (taskkill /F /PID ${4}) и запустите сервер снова.",
		},
	},
	{
		pattern: regexp.MustCompile(`^(.*) 当前被系统进程 System \(PID 4，常见为 IIS/HTTP\.sys\) 占用，并非服务端 gateway\.exe；请先停止相关系统服务后再启动服务端重试$`),
		text: translation{
			En: "${1} is occupied by System (PID 4, often IIS/HTTP.sys) instead of gateway.exe. Stop that system service, then start the server and retry.",
			Ja: "${1} は gateway.exe ではなく System (PID 4、IIS/HTTP.sys 等) に占有されています。関連サービスを停止してからサーバーを起動し再試行してください。",
			Fr: "${1} est occupé par System (PID 4, souvent IIS/HTTP.sys) au lieu de gateway.exe. Arrêtez ce service puis relancez le serveur.",
			Ru: "Адрес ${1} занят системным процессом System (PID 4, обычно IIS/HTTP.sys), а не gateway.exe. Остановите службу и запустите сервер снова.",
		},
	},
}
