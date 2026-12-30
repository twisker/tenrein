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
	"title":          "十驾 TenRein",
	"no instances":   "暂无实例。安装入口替换后照常启动 harness：tenrein shim install claude codex",
	"node offline":   "节点未运行：tenrein node run",
	"connecting":     "连接中…",
	"view.all":       "全部（按节点）",
	"view.needs":     "只看需要我的",
	"view.project":   "按项目",
	"view.harness":   "按 harness",
	"state":          "状态",
	"since":          "持续",
	"via":            "来源",
	"cwd":            "目录",
	"adapter":        "适配器",
	"summary":        "摘要",
	"screen":         "屏幕",
	"no screen":      "（只读实例，没有实时屏幕）",
	"send prompt":    "发送消息（Enter 发送，Esc 取消）：",
	"filter prompt":  "过滤：",
	"confirm":        "确认%s %s？(y/N)",
	"interrupt":      "中断",
	"done":           "%s：%s 完成",
	"queued":         "（本地正在输入，已排队）",
	"not yet":        "%s 将在 v0.2 提供",
	"switch account": "换号",
	"handoff":        "交接",
	"help":           "↑/↓ 选择  a 批准  d 拒绝  i 输入  c 继续  x 中断  t 接入  s 换号  h 交接  / 过滤  v 视图  ? 帮助  q 退出",
}

var en = map[string]string{
	"title":          "TenRein 十驾",
	"no instances":   "No instances yet. Install shims, then start harnesses as usual: tenrein shim install claude codex",
	"node offline":   "node is not running: tenrein node run",
	"connecting":     "connecting…",
	"view.all":       "all (by node)",
	"view.needs":     "needs me",
	"view.project":   "by project",
	"view.harness":   "by harness",
	"state":          "state",
	"since":          "for",
	"via":            "via",
	"cwd":            "cwd",
	"adapter":        "adapter",
	"summary":        "summary",
	"screen":         "screen",
	"no screen":      "(read-only instance: no live screen)",
	"send prompt":    "Send message (Enter to send, Esc to cancel): ",
	"filter prompt":  "Filter: ",
	"confirm":        "Really %s %s? (y/N)",
	"interrupt":      "interrupt",
	"done":           "%s: %s ok",
	"queued":         " (queued: local user typing)",
	"not yet":        "%s arrives in v0.2",
	"switch account": "account switch",
	"handoff":        "handoff",
	"help":           "↑/↓ select  a approve  d deny  i input  c continue  x interrupt  t attach  s switch  h handoff  / filter  v view  ? help  q quit",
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
