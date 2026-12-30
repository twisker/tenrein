// Package hook implements `tenrein hook`: the receiver invoked by harness
// hooks, and installers that register it in each harness's configuration
// (FR-STATE-09).
package hook

import (
	"bufio"
	"context"
	"encoding/json"
	"io"
	"os"
	"strings"
	"time"

	"golang.org/x/term"

	"github.com/twisker/tenrein/internal/client"
	"github.com/twisker/tenrein/internal/proto"
)

// EnvSession mirrors host.EnvSession (duplicated to keep this package tiny,
// since it runs on every hook invocation).
const EnvSession = "TENREIN_SESSION_ID"

// Receive parses a hook payload and forwards it to the local node. It never
// fails loudly and never writes to stdout, because some harnesses treat hook
// stdout as model context. args are the positional arguments after flags
// (Codex passes its JSON payload as the last argument).
func Receive(harness string, args []string) {
	ctx, cancel := context.WithTimeout(context.Background(), 1500*time.Millisecond)
	defer cancel()
	payload := readPayload(args)
	ev := Parse(harness, payload)
	ev.SessionID = os.Getenv(EnvSession)
	ev.PID = os.Getppid()
	_ = client.Local().PostHook(ctx, ev)
}

func readPayload(args []string) []byte {
	for i := len(args) - 1; i >= 0; i-- {
		if s := strings.TrimSpace(args[i]); strings.HasPrefix(s, "{") {
			return []byte(s)
		}
	}
	if term.IsTerminal(int(os.Stdin.Fd())) {
		return nil
	}
	done := make(chan []byte, 1)
	go func() {
		b, _ := io.ReadAll(io.LimitReader(bufio.NewReader(os.Stdin), 1<<20))
		done <- b
	}()
	select {
	case b := <-done:
		return b
	case <-time.After(time.Second):
		return nil
	}
}

func str(m map[string]any, keys ...string) string {
	for _, k := range keys {
		if v, ok := m[k]; ok {
			if s, ok := v.(string); ok && s != "" {
				return s
			}
		}
	}
	return ""
}

// Parse normalises the payload formats of Claude Code, Codex and Gemini CLI
// into a HookEvent.
func Parse(harness string, payload []byte) proto.HookEvent {
	ev := proto.HookEvent{Harness: harness, At: time.Now()}
	var m map[string]any
	if len(payload) > 0 && json.Unmarshal(payload, &m) == nil {
		ev.Event = str(m, "hook_event_name", "type", "event")
		ev.Subtype = str(m, "notification_type", "matcher")
		ev.HarnessSID = str(m, "session_id", "thread-id", "thread_id", "sessionId")
		ev.Cwd = str(m, "cwd")
		ev.Transcript = str(m, "transcript_path")
		ev.Message = str(m, "message", "last-assistant-message", "last_assistant_message")
		if r := []rune(ev.Message); len(r) > 200 {
			ev.Message = string(r[:197]) + "..."
		}
		if len(payload) <= 16<<10 {
			ev.Payload = json.RawMessage(payload)
		}
	}
	if ev.Cwd == "" {
		ev.Cwd, _ = os.Getwd()
	}
	return ev
}
