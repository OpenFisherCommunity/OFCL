//go:build windows

package main

// 贡献者名单数据。
//
// 名单来源于 GitHub 仓库 OpenFisherCommunity/rf4_server_simulator 的提交记录。
// 只收录在 git 中留有记录的账号，另有大量参与者通过 QQ 群、Discord、issue 反馈
// 与实机测试帮助本项目，他们没有 git 提交记录，无法在这里逐一列出，
// 由页面底部的致谢文案统一感谢。
//
// 维护约定：
//   - 只按 GitHub 登录名列出，不写真实姓名、邮箱或其他个人信息；
//   - 名单顺序对应仓库 contributors 接口的返回顺序（提交数降序），
//     仅用于让名单稳定、每次打开都一样，**不表示贡献大小或排名先后**——
//     页面上不显示序号，文案也明确写了「不分先后」。
//     新增贡献者直接追加到末尾即可，不必插入到中间打乱既有顺序。

// creditEntry 是榜单上的一位贡献者。
type creditEntry struct {
	Login string // GitHub 登录名
	Note  string // 可选的中文说明；为空时只显示登录名
}

// projectCredits 是仓库贡献者名单（按提交数降序）。
var projectCredits = []creditEntry{
	{Login: "glance522"},
	{Login: "472756921"},
	{Login: "cjm61177"},
	{Login: "Crystalpiny"},
	{Login: "Cccc-Ch"},
	{Login: "wlr-1995"},
	{Login: "maunallyz-creator"},
	{Login: "unix-cc"},
	{Login: "Quunn815"},
	{Login: "MYMYMYT"},
	{Login: "loseinsummer"},
	{Login: "xiaoxiaolijingjingganbanmennongfu"},
	{Login: "kbyxiaohei-1"},
	{Login: "foangfangkeeke"},
	{Login: "axin2001-tian"},
	{Login: "qiuchi1016"},
	{Login: "a398289244-hue"},
	{Login: "Lunac1a"},
	{Login: "lucifer6120"},
	{Login: "xiaotian-zz"},
	{Login: "reptiz"},
	{Login: "PrivateLiang"},
	{Login: "HelloWorldwangjiacheng"},
	{Login: "wf025"},
	{Login: "KimQ1"},
	{Login: "Water-Xu"},
	{Login: "XZ7577"},
	{Login: "remixmessi"},
	{Login: "Xiong-China"},
	{Login: "June11225566"},
	{Login: "xyxydmdm"},
	{Login: "zelohon"},
	{Login: "NaiveYuan"},
	{Login: "6x6m6x"},
	{Login: "Ldy8698"},
	{Login: "bzasy"},
	{Login: "deng120401"},
	{Login: "xiaogai-dev"},
	{Login: "Bagaaa"},
	{Login: "codex"},
	{Login: "D-Together"},
	{Login: "xzoo7"},
	{Login: "zengxiaomi"},
	{Login: "sanjintravel985-prog"},
	{Login: "ktiger7"},
	{Login: "mantoubaobaozi"},
	{Login: "stpyy168"},
}

// creditsRepoURL 是本项目的服务端仓库地址，页面上作为名单出处展示。
const creditsRepoURL = "https://github.com/OpenFisherCommunity/rf4_server_simulator"

// creditsNote 是名单下方的致谢：讲清名单从哪来、还有哪些人没法列进去、以及感谢玩家。
//
// 分工约定：这一处只讲「来源与遗漏」，不再重复排序说明——「排名不分先后」
// 由名单正上方的 creditsOrderNote 单独负责，两处各说一件事，避免同一句话上下说两遍。
const creditsNote = "名单来自仓库的提交记录。还有许多贡献者没有 git 账号或未使用 git 协作，" +
	"他们的帮助同样重要，无法在此逐一列出。" +
	"同时感谢广大玩家提供的 bug 反馈与参与测试，你们的每一条反馈都在让这个项目变得更好。"

// creditsSubtitle 是贡献者页标题下方的说明。
const creditsSubtitle = "感谢每一位为本项目提交代码、反馈问题、参与测试的贡献者"

// creditsOrderNote 是名单正上方的排序说明，直接对着名单说清「不是排名」，
// 避免用户把列表从上到下读成贡献大小。只讲排序，不讲来源（来源在下方致谢里）。
const creditsOrderNote = "以下名单排名不分先后"
