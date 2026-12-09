package main

import (
	"os"
	"path/filepath"
	"strings"
)

// exeLocalSecrets 是「绝不允许随可执行文件目录分发」的登录凭据文件名模式。
//
// 背景：join.exe 的运行时状态曾经和可执行文件放在一起（exe/.rf4-join）。
// 打包分发时整个目录被复制，收到包的人运行时就会读到打包者的登录态——
// 表现为「本地跑完打个联机包，别人登录却登到了别人的账号上」。
//
// join.json 不在这个清单里：它由 rf4ss 发布包生成，是**服务端配置**
// （服务器地址 + 配置签名公钥），属于必须随包分发的合法文件。
// 真正随用户走的是登录令牌与登录时缓存的证书。
var exeLocalSecrets = []string{
	"login.bin",         // 登录令牌缓存（DPAPI 加密，但仍属本机凭据）
	"login-cert-*.crt",  // 登录时缓存的服务端证书
	"join-active-*.crt", // 已验签的活动证书
	"join-*.crt",        // 其他运行时证书缓存
}

// purgeExeLocalSecrets 清理可执行文件目录里残留的登录凭据，并返回被删掉的文件名。
//
// 在启动早期调用。老版本曾把凭据写在这里，升级后必须主动清掉，否则
// 被分发的旧目录仍然带着登录态。删除失败只记录，不阻断启动。
func purgeExeLocalSecrets(dir string, logf func(string, ...any)) []string {
	if strings.TrimSpace(dir) == "" {
		return nil
	}
	var removed []string
	for _, pattern := range exeLocalSecrets {
		matches, err := filepath.Glob(filepath.Join(dir, pattern))
		if err != nil {
			continue
		}
		for _, path := range matches {
			info, statErr := os.Stat(path)
			if statErr != nil || info.IsDir() {
				continue
			}
			if rmErr := os.Remove(path); rmErr != nil {
				if logf != nil {
					logf("清理可执行文件目录下的登录凭据失败: %v", rmErr)
				}
				continue
			}
			removed = append(removed, filepath.Base(path))
		}
	}
	if len(removed) > 0 && logf != nil {
		logf("已清理可执行文件目录下的登录凭据（不应随包分发）: %s", strings.Join(removed, ", "))
	}
	return removed
}
