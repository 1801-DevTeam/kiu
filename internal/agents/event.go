// Package agents records AI agent sessions that wait on a human, from hook
// events, in a private local directory.
package agents

import (
	"encoding/json"
	"strings"
	"unicode/utf8"

	"github.com/1801-DevTeam/kiu/internal/output"
)

// State is what a session is doing.
type State string

const (
	NeedsPermission State = "needs_permission"
	NeedsAnswer     State = "needs_answer" // a question to the user, not a permission
	Working         State = "working"
	Background      State = "background" // the turn ended, background tasks still run
	TurnFinished    State = "turn_finished"
)

// askTool is the Claude Code tool that asks the user a question.
const askTool = "AskUserQuestion"

// Text is the line kiu shows for a state; it never contains agent free text.
func Text(s State, tool string) string {
	switch s {
	case NeedsPermission:
		if tool != "" {
			return "needs permission: " + tool
		}
		return "needs permission"
	case NeedsAnswer:
		return "needs an answer"
	case Background:
		return "working in background"
	case Working:
		return "working"
	case TurnFinished:
		return "turn finished"
	}
	return string(s)
}

// Event is a parsed hook event. Remove means the session ended.
type Event struct {
	Agent     string // "claude" or "codex"
	SessionID string
	CWD       string
	State     State
	Tool      string
	ToolDone  bool   // a tool ended: clears the wait for that tool
	Title     string // the name the user gave the session
	HasTitle  bool   // Title is current, even when empty; otherwise keep the stored one
	Prompt    bool   // a new prompt: the caller fills PID
	PID       int    // the agent process, 0 when unknown
	Remove    bool
}

const (
	maxCWD   = 4096
	maxTool  = 100
	maxTitle = 100
)

// hookInput is the stdin shape shared by Claude Code and Codex hooks. Only these
// fields are decoded: prompts, messages and tool input are never read into memory
// structures that could be stored. The only free text is the session title.
type hookInput struct {
	SessionID        string `json:"session_id"`
	CWD              string `json:"cwd"`
	Event            string `json:"hook_event_name"`
	NotificationType string `json:"notification_type"`
	ToolName         string `json:"tool_name"`
	SessionTitle     string `json:"session_title"` // Claude Code: set with /rename or --name
	// Stop (Claude Code): the tasks still in flight. Decoded into empty structs, so
	// only their number is kept, never their description or command.
	BackgroundTasks []struct{} `json:"background_tasks"`
}

// ParseHook parses a Claude Code or Codex hook event read from stdin. ok is
// false for events kiu ignores and for invalid input.
func ParseHook(agent string, data []byte) (Event, bool) {
	var in hookInput
	if err := json.Unmarshal(data, &in); err != nil || in.SessionID == "" {
		return Event{}, false
	}
	ev := Event{Agent: agent, SessionID: in.SessionID, CWD: cleanCWD(in.CWD)}
	switch in.Event {
	case "Notification":
		switch in.NotificationType {
		case "permission_prompt":
			ev.State = NeedsPermission
		case "elicitation_dialog", "elicitation_url_dialog", "agent_needs_input": // an MCP form, a link, a background session's question
			ev.State = NeedsAnswer
		default: // idle_prompt fires after every finished turn left alone ~60s: not a question, Stop already said TurnFinished
			return Event{}, false
		}
	case "PermissionRequest":
		ev.State, ev.Tool = NeedsPermission, cleanTool(in.ToolName)
		if ev.Tool == askTool { // a question is not a permission, in case it ever comes this way
			ev.State, ev.Tool = NeedsAnswer, ""
		}
	case "PreToolUse": // installed with the AskUserQuestion matcher; other tools are ignored
		if in.ToolName != askTool {
			return Event{}, false
		}
		ev.State = NeedsAnswer
	case "PostToolUse", "PostToolUseFailure": // the approved tool has run
		ev.State, ev.Tool, ev.ToolDone = Working, cleanTool(in.ToolName), true
	case "UserPromptSubmit":
		ev.State, ev.Prompt = Working, true
		// Claude Code documents session_title here: absent means no custom title.
		// Codex documents none.
		if agent == "claude" {
			ev.Title, ev.HasTitle = cleanTitle(in.SessionTitle), true
		}
	case "Stop":
		ev.State = TurnFinished
		if len(in.BackgroundTasks) > 0 {
			ev.State = Background
		}
	case "SessionEnd":
		ev.Remove = true
	default:
		return Event{}, false
	}
	return ev, true
}

// ParseCodexNotify parses the JSON argument Codex passes to its notify program.
func ParseCodexNotify(arg string) (Event, bool) {
	var in struct {
		Type     string `json:"type"`
		ThreadID string `json:"thread-id"`
		CWD      string `json:"cwd"`
	}
	if err := json.Unmarshal([]byte(arg), &in); err != nil || in.ThreadID == "" || in.Type != "agent-turn-complete" {
		return Event{}, false
	}
	// thread-id is the same ThreadId Codex hooks send as session_id.
	return Event{Agent: "codex", SessionID: in.ThreadID, CWD: cleanCWD(in.CWD), State: TurnFinished}, true
}

func cleanCWD(s string) string {
	if len(s) > maxCWD || !utf8.ValidString(s) {
		return ""
	}
	return s
}

// cleanTitle makes the title one short line of printable text.
func cleanTitle(s string) string {
	s = strings.Join(strings.Fields(output.Sanitize(s)), " ")
	if r := []rune(s); len(r) > maxTitle {
		s = strings.TrimSpace(string(r[:maxTitle]))
	}
	return s
}

// cleanTool keeps tool names such as Bash or mcp__server__tool and drops anything else.
func cleanTool(s string) string {
	if s == "" || utf8.RuneCountInString(s) > maxTool {
		return ""
	}
	if strings.IndexFunc(s, func(r rune) bool {
		return !(r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' || strings.ContainsRune("_-.:", r))
	}) >= 0 {
		return ""
	}
	return s
}
