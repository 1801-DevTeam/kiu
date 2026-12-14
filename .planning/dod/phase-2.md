# Definition of Done — Phase 2: agent sessions

Derived from `.planning/PLAN.md` (Data sources 1, Screen, Phase 2). The plan stays the
reference; this file lists how phase 2 is checked.

## Verified agent payloads

Checked against the sources before implementation:

- **Claude Code** hooks (https://code.claude.com/docs/en/hooks): JSON on stdin with
  `session_id`, `cwd`, `hook_event_name` and event fields (`notification_type`,
  `tool_name`, ...).
- **Codex** (openai/codex, `codex-rs/hooks`):
  - the `notify` program receives one JSON argument, the last in argv; its only type
    is `agent-turn-complete`, with kebab-case fields (`thread-id`, `turn-id`, `cwd`,
    `input-messages`, `last-assistant-message`);
  - Codex has no `approval-requested` notify event (that name is only a filter of its
    terminal notifications). Permission requests reach kiu through Codex's hooks,
    which use the same stdin shape as Claude Code (`session_id`, `cwd`,
    `hook_event_name`, `tool_name`) and include `PermissionRequest`,
    `UserPromptSubmit`, `Stop` and `SessionEnd`.
  - The notify `thread-id` and the hooks' `session_id` are the same Codex thread id
    (both serialise `ThreadId`), so they address the same session.
  - `.planning/PLAN.md` (Data sources 1) is updated accordingly in this phase.

## Criteria

1. **Commands.**
   - `kiu hook claude` reads one event from stdin.
   - `kiu hook codex <json>` reads a notify payload from the last argument;
     `kiu hook codex` without arguments reads a hook event from stdin.
   - Input larger than 1 MiB, invalid JSON or an unknown event is ignored.
2. **Event mapping.**
   - `Notification` with `notification_type` `permission_prompt` → *needs permission*;
     `idle_prompt` → *waiting for input*; other notification types are ignored.
   - `PermissionRequest` → *needs permission* (with `tool_name`).
   - `UserPromptSubmit` → *working*.
   - `Stop` and Codex `agent-turn-complete` → *turn finished*.
   - `SessionEnd` → the session's file is removed.
3. **Never in the agent's way.** The hook always exits 0 and writes nothing to stdout.
   Errors go to stderr as one line. A hook never returns a decision (allow/deny/block).
4. **What is stored.**
   - Stored: agent (`claude` or `codex`), hashed session id, `cwd`, state, `tool_name`
     for permission requests, timestamp.
   - Free text received from the agent is never stored: `message`, prompt,
     `last_assistant_message`, `input-messages`, `tool_input`, transcript path.
   - `cwd` is limited to 4096 bytes. `tool_name` is limited to 100 characters and
     restricted to letters, digits and `_-.:` (MCP tool names included); anything
     else is dropped.
   - The text shown is synthesised by kiu from the state and tool name.
5. **State directory safety.**
   - Location: `$XDG_STATE_HOME/kiu/agents/` (absolute values only), default
     `~/.local/state/kiu/agents/`; created with mode 0700, files 0600.
   - The directory is refused if it is a symlink, is not a directory, is not owned by
     the current user, or is group/world writable.
   - File name: a hash of agent plus session id, never a raw id or path. One file per
     session: for Codex, notify (`thread-id`) and hooks (`session_id`) update the same
     file, and `SessionEnd` removes it (tested).
   - Writes go to a private temporary file in the same directory, then a rename;
     a failed write leaves no temporary file.
   - Files are opened with `O_NOFOLLOW`; reads are limited in size; only regular files
     are read or deleted, and only inside that directory.
6. **Reading, stale and pruning.**
   - `kiu --once` and `--json` gain an agents section, listed first: agent, project
     (base name of `cwd`), state text, age.
   - Sessions with no event for longer than `stale_hours` (config, default 12) are
     marked stale. Sessions with no event for longer than twice `stale_hours` are
     deleted when kiu reads the directory, so a session is always stale before it is
     pruned.
   - Malformed files are skipped (and deleted only if they are regular files).
   - The agents section works without `gh`. If `gh` is missing or logged out,
     `--once` and `--json` still show the agents, plus the GitHub error.
   - All agent-derived text is sanitised in `--once`, like GitHub text.
7. **Documentation.** README explains the setup for Claude Code (`settings.json`
   hooks: `Notification`, `PermissionRequest`, `UserPromptSubmit`, `Stop`,
   `SessionEnd`) and for Codex (`notify` in `config.toml` plus its hooks), and what is
   and is not stored.
8. **Tests** (no network, no real agents):
   - sample payloads for every mapped event of both agents;
   - free text in the payload never appears in the stored file;
   - symlinked directory, symlinked state file, group-writable directory and a
     non-directory are refused, and nothing outside the directory is touched;
   - atomic write: no leftover temporary files; files are 0600, directory 0700;
   - stale marking, pruning after twice `stale_hours`, malformed files;
   - oversized input and unknown events are ignored with exit code 0.
9. **Unchanged guarantees.** No network packages (`scripts/check-no-network.sh`), CI
   green, gofmt/vet clean, public-repository hygiene as in phase 1.

## Out of scope for phase 2

Live full-screen renderer and 2-second re-read (phase 3), release (phase 4), desktop
notifications.

## Result

Verified: yes. Review in three rounds, approved in the third.
