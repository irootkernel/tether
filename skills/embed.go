// Package skills embeds the paired use-tether Agent Skill source tree for zero-IO TIDE contract digests.
package skills

import "embed"

// UseTetherFS contains the distributed skills/use-tether tree.
//
//go:embed use-tether
var UseTetherFS embed.FS
