# Adding Langfuse for conversation traces

This stack records how much Claude Code does and what it costs: counts, durations and tokens. It does not keep what was said. If you want to read sessions back turn by turn, [Langfuse](https://langfuse.com/) can sit next to it, through Langfuse's own [Claude Code integration](https://langfuse.com/integrations/developer-tools/claude-code). The two do not share anything and do not conflict.

## How it works

Langfuse's integration is a Claude Code [Stop hook](https://code.claude.com/docs/en/hooks-guide), available as a plugin ([langfuse/claude-observability-plugin](https://github.com/langfuse/claude-observability-plugin)) or as a script you add yourself. After each response, it reads the session's transcript and sends the turn to Langfuse as a trace: your prompt, Claude's answer, each model call with its token counts, and each tool call with its input and output.

Follow Langfuse's page to install it. It runs only in projects whose `.claude/settings.json` turns it on, and it needs a Langfuse project's keys.

## The privacy trade-off

This stack keeps prompt text out by default and stores what it has on your machine. Langfuse's integration sends the full content of each turn, including file contents that tools read, to the Langfuse host you configure, cut to a length limit per field. Langfuse's page describes no redaction.

- To keep it on your machine, [self-host Langfuse](https://langfuse.com/self-hosting) and set `LANGFUSE_BASE_URL` to it.
- Turn it on only in projects whose content may leave the machine, if you use Langfuse Cloud.
- Keep the project's `.claude/settings.json` out of version control if it holds the keys.

## Linking the two

Both carry Claude Code's session ID. In this stack it is the `session_id` label on token metrics and the `session_id` field on events in Loki, so a session that looks expensive on the dashboards can be found in Langfuse by the same ID.
