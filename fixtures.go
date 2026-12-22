// Package claudeobservabilitystack holds files embedded in the cos binary that
// live at the top of the repository.
package claudeobservabilitystack

import "embed"

// Recorded holds the scrubbed recordings of Claude Code's telemetry in
// testdata/recorded, replayed by `cos demo` and the end-to-end tests.
//
//go:embed testdata/recorded
var Recorded embed.FS
