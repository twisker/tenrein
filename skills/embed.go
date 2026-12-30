// Package skills embeds the unified TenRein harness skill so `tenrein skill install`
// and `tenrein setup` can install it offline into any detected AI harness.
package skills

import _ "embed"

//go:embed tenrein/SKILL.md
var UnifiedEN string

//go:embed tenrein/SKILL.zh-CN.md
var UnifiedZH string
