// Package site embeds the static agent documentation from site/docs/agent.md
// so the binary can sync an exact local copy to <DataDir>/docs/agent.md.
package site

import _ "embed"

// AgentDocMD is the canonical Agent reference manual from site/docs/agent.md.
//
//go:embed docs/agent.md
var AgentDocMD string
