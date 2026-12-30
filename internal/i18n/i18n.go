// Package i18n provides the small set of UI strings in English and Chinese
// (FR-TUI-06). The language follows the system locale unless configured.
package i18n

import (
	"os"
	"strings"
)

// Lang is a language code.
type Lang string

const (
	EN Lang = "en"
	ZH Lang = "zh"
)

// Detect resolves "auto" using LC_ALL / LC_MESSAGES / LANG.
func Detect(pref string) Lang {
	switch strings.ToLower(pref) {
	case "zh", "zh-cn", "cn":
		return ZH
	case "en":
		return EN
	}
	for _, k := range []string{"LC_ALL", "LC_MESSAGES", "LANG", "LANGUAGE"} {
		if v := strings.ToLower(os.Getenv(k)); v != "" {
			if strings.HasPrefix(v, "zh") {
				return ZH
			}
			return EN
		}
	}
	return detectOS()
}

var zh = map[string]string{
	"title":           "十驾 TenRein",
	"no instances":    "暂无实例。安装入口替换后照常启动 harness：tenrein shim install claude codex",
	"node offline":    "节点未运行：tenrein node run",
	"connecting":      "连接中…",
	"view.all":        "全部（按节点）",
	"view.needs":      "只看需要我的",
	"view.project":    "按项目",
	"view.harness":    "按 harness",
	"state":           "状态",
	"since":           "持续",
	"via":             "来源",
	"cwd":             "目录",
	"adapter":         "适配器",
	"summary":         "摘要",
	"screen":          "屏幕",
	"no screen":       "（只读实例，没有实时屏幕）",
	"send prompt":     "发送消息（Enter 发送，Esc 取消）：",
	"filter prompt":   "过滤：",
	"confirm":         "确认%s %s？(y/N)",
	"interrupt":       "中断",
	"done":            "%s：%s 完成",
	"queued":          "（本地正在输入，已排队）",
	"switch prompt":   "切换账号 profile（留空使用推荐，Enter 确认，Esc 取消）：",
	"handoff prompt":  "交接给目标 harness（如 codex / claude，Enter 确认，Esc 取消）：",
	"confirm switch":  "确认将 %s 换号为 %q 并原地重启？（请遵守厂商服务条款）(y/N)",
	"confirm handoff": "确认将 %s 交接给 %s 并新开后台会话？(y/N)",
	"batch done":      "批量批准完成：%d/%d 成功",
	"help":            "↑/↓ 选择  Space 多选  a 批准  A 批量批准  d 拒绝  i 输入  c 继续  x 中断  t 接入  s 换号  h 交接  / 过滤  v 视图  q 退出",
}

var en = map[string]string{
	"title":           "TenRein 十驾",
	"no instances":    "No instances yet. Install shims, then start harnesses as usual: tenrein shim install claude codex",
	"node offline":    "node is not running: tenrein node run",
	"connecting":      "connecting…",
	"view.all":        "all (by node)",
	"view.needs":      "needs me",
	"view.project":    "by project",
	"view.harness":    "by harness",
	"state":           "state",
	"since":           "for",
	"via":             "via",
	"cwd":             "cwd",
	"adapter":         "adapter",
	"summary":         "summary",
	"screen":          "screen",
	"no screen":       "(read-only instance: no live screen)",
	"send prompt":     "Send message (Enter to send, Esc to cancel): ",
	"filter prompt":   "Filter: ",
	"confirm":         "Really %s %s? (y/N)",
	"interrupt":       "interrupt",
	"done":            "%s: %s ok",
	"queued":          " (queued: local user typing)",
	"switch prompt":   "Switch to profile (blank = recommended, Enter confirm, Esc cancel): ",
	"handoff prompt":  "Handoff to target harness (e.g. codex / claude): ",
	"confirm switch":  "Switch %s to profile %q and restart in place? (respect provider ToS) (y/N)",
	"confirm handoff": "Handoff %s to %s in a new background session? (y/N)",
	"batch done":      "batch approve: %d/%d ok",
	"help":            "↑/↓ select  Space mark  a approve  A batch-approve  d deny  i input  c continue  x interrupt  t attach  s switch  h handoff  / filter  v view  q quit",
}

// T translates key.
func (l Lang) T(key string) string {
	m := en
	if l == ZH {
		m = zh
	}
	if v, ok := m[key]; ok {
		return v
	}
	return key
}
