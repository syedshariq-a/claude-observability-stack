// Package deploy embeds the stack's compose files, rules and dashboards, so the
// cos binary can write them out and start the stack with only Docker installed.
package deploy

import "embed"

// Files holds compose/, rules/ and dashboards/.
//
//go:embed all:compose rules dashboards
var Files embed.FS
