# Agent sessions

`kiu hook` records, in a private local directory, which AI agent sessions are waiting
on you. It runs as a hook; it always exits 0, prints nothing and never answers a
permission request or a question, so it cannot change what the agent does.

## Connect your agents

`kiu hook install` adds it for you:

- it shows every hook it would add and writes only after you answer `y`;
- it only adds what is missing: your other settings and hooks stay as they are, and a kiu
  hook you already have counts, wherever its binary is. Running it again adds nothing;
- it saves a copy next to each file it changes (`settings.json.kiu-backup-<date>`);
- if a file is not valid JSON it stops and writes nothing;
- it edits `~/.claude/settings.json` and `~/.codex/hooks.json` (or the files in
  `$CLAUDE_CONFIG_DIR` and `$CODEX_HOME`), and never Codex's `config.toml`. If your Codex
  hooks live in `config.toml`, it tells you and leaves them to you.

Restart open agent sessions afterwards. Codex runs new hooks only after you approve them:
type `/hooks` in Codex.

`kiu hook install --print` only prints the settings, to add them by hand.

## The Agents box

The Agents box is on the `all` screen and in its own view (key `2`); the header counts the agents that wait in every view. Each line reads as a sentence,
with how long the agent has been waiting:

```
Billing rewrite  — waiting for your approval: Bash  4m  Claude · billing
Release notes    — waiting for your answer          2m  Claude · docs
Data import      — working in background            9m  Claude · etl
Claude · flows   — finished, your turn              1h
```

What needs you comes first: agents waiting for an approval or an answer (the one that has waited
longest on top), then agents that are disconnected or silent (the latest on top), then those at
work, then the finished ones (the latest on top). Agents at work are listed by name, so each one keeps its place
while events come in. Permission requests and questions have the strongest colour:

- `waiting for your approval`: the agent asks to run a tool.
- `waiting for your answer`: the agent asks you a question (Claude Code's question tool, an
  MCP form or link, or a background session that needs input).
- `working in background`: the turn ended, but tasks the agent started still run (a
  command, a subagent, a monitor). When they finish, the agent usually takes a new turn.
- `finished, your turn`: the turn ended and nothing runs. A Claude Code session you named
with `/rename` or `claude --name` shows that name first, and the agent and folder at the
end; kiu learns a new name at your next prompt. Other sessions, and Codex ones, show the
agent and the project folder. Sessions whose names look the same get a short id suffix.

Known limits: agents send no event when you approve a request, so the line keeps saying
`waiting for your approval` until that tool ends, which for a long command can take a while.
They also do not say which call a request belongs to: if two calls of the same tool run in
parallel, the end of one clears the wait of the other.

## Connect by hand

For **Claude Code**: merge this into `~/.claude/settings.json`, do not replace the
file. If an event is already there, add the entry to its list and keep the others:

```json
{
  "hooks": {
    "Notification":       [{ "hooks": [{ "type": "command", "command": "kiu hook claude" }] }],
    "PermissionRequest":  [{ "matcher": "*", "hooks": [{ "type": "command", "command": "kiu hook claude" }] }],
    "PostToolUse":        [{ "hooks": [{ "type": "command", "command": "kiu hook claude" }] }],
    "PostToolUseFailure": [{ "hooks": [{ "type": "command", "command": "kiu hook claude" }] }],
    "UserPromptSubmit":   [{ "hooks": [{ "type": "command", "command": "kiu hook claude" }] }],
    "Stop":               [{ "hooks": [{ "type": "command", "command": "kiu hook claude" }] }],
    "SessionEnd":         [{ "hooks": [{ "type": "command", "command": "kiu hook claude" }] }]
  },
  "statusLine": { "type": "command", "command": "kiu statusline" }
}
```

For **Codex**, in `~/.codex/hooks.json` with the same format: `PermissionRequest`,
`PostToolUse`, `UserPromptSubmit`, `Stop` and `SessionEnd`, each running
`kiu hook codex`. Codex versions without hooks can only report finished turns, with
`notify = ["kiu", "hook", "codex"]` in `~/.codex/config.toml`.

## What is stored

Per session, in `$XDG_STATE_HOME/kiu/agents/` (default
`~/.local/state/kiu/agents/`, mode 0700, files 0600): the agent, a hash of the session
id, the name you gave the session, the working directory, the process number, the state (needs permission,
needs an answer, working, working in background, turn finished), the tool name of a permission request, and the time. The name is
the only free text: it is cut to 100 characters and stripped of control characters.
Prompts, messages, questions, tool input and transcripts are never stored; of the background
tasks kiu only checks whether there are any. Sessions idle for longer than `stale_hours` are marked stale; after
twice that they are deleted.

## Notifications

With `notifications = true` the live screen shows a desktop notification
when an agent starts waiting for your permission or your answer: the session name and the tool, nothing
else. kiu must be running, in any tab. It uses `osascript` on macOS and `notify-send` on
Linux; on macOS they appear under "Script Editor", which must be allowed to notify.

## Disconnected sessions

At each prompt the hook also stores the process number of the
agent. When that process no longer runs and the agent never said goodbye (terminal closed,
crash), the line reads `— disconnected`, no longer counts as waiting, and goes away an hour
after its last event. Agents running in a container or on another machine are not supported.

## Hook compatibility

| Event | What kiu does with it | Claude Code | Codex |
|-------|-----------------------|-------------|-------|
| `UserPromptSubmit` | working; session name and process | 1.0.54 or later | yes, without the name |
| `PermissionRequest` | waiting, with the tool | 2.0.45 or later | yes |
| `PreToolUse` (only `AskUserQuestion`) | waiting for your answer | yes | not used |
| `Notification` (`permission_prompt`) | waiting, without the tool | yes | no such event |
| `Notification` (`elicitation_dialog`, `elicitation_url_dialog`, `agent_needs_input`) | waiting for your answer | yes | no such event |
| `PostToolUse` | the approved tool has run: working | yes | yes |
| `PostToolUseFailure` | the same, for a tool that failed | yes | not used |
| `Stop` | finished, your turn; working in background while `background_tasks` is not empty | yes | yes, without background tasks |
| `SessionEnd` | removed from the list | 1.0.85 or later | yes |

The version numbers come from Claude Code's changelog. What has been tried for real:

- **Claude Code 2.1.347** on macOS: prompt, finished turn, session name, process.
- **Codex 0.177.4**: kiu follows its documented hook format, but a complete session has not
  been tried yet. Reports are welcome.
- **Linux**: automated tests only.

kiu ignores events and fields it does not know, so a newer agent cannot break it: at worst
a state is missing. A hook that fails never stops the agent.

## AI limits

The second line of the screen shows how much of each subscription is used, for every limit
the agent reports:

```
AI  Claude 5h 22% week 30% · Codex 5h 7% week 81% until Fri 18:20
```

It turns amber from 80% and red from 95%, with the time the limit starts again. These are the
numbers the agents last wrote on this machine: use from elsewhere shows at their next answer,
and numbers older than an hour say so. `ai_limits = false` hides the line.

- **Codex** needs nothing: kiu reads the numbers, and only those, from the end of its latest
  session files in `~/.codex/sessions` (or `$CODEX_HOME`). Directories named after it, such as
  `~/.codex-work`, are shown as other accounts. That file format is not documented: if it
  changes, Codex disappears from the line and the rest keeps working.
- **Claude Code** gives its limits only to a status line, and only with a Claude subscription.
  `kiu hook install` adds one, `kiu statusline`, which prints the model and the limits under
  the prompt and records the percentages. If you already have your own, it stays: pass the same
  input to kiu from your script, for example

  ```sh
  input=$(cat)
  printf '%s' "$input" | kiu statusline > /dev/null
  ```

  Accounts kept apart with `CLAUDE_CONFIG_DIR` (such as `~/.claude-work`) are shown separately.

[Back to the README](../README.md)
