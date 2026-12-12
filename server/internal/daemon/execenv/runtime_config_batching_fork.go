package execenv

import "strings"

// writeTurnBatching asks for independent commands to share a model turn. Each
// turn re-reads the whole context, so one command per turn multiplies the cost
// of a long run.
func writeTurnBatching(b *strings.Builder) {
	b.WriteString("## Batch Your Commands\n\n")
	b.WriteString("Each turn re-reads your whole context, so turns are what a run costs. Before calling a tool, list everything you already know you need and ask for all of it in that ONE turn: file reads, searches, status and history checks, independent edits. Prefer parallel tool calls, which keep each output whole; otherwise join the commands in one shell call (`;` when each must run anyway, `&&` when a later one only makes sense after success). Take a new turn only when the next command depends on a result you do not have yet. This does not allow skipping a check or cutting output short.\n\n")
}
