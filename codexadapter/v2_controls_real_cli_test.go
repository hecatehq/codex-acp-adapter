//go:build real_cli

package codexadapter_test

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/hecatehq/acp-adapter-kit/acptest"
	"github.com/hecatehq/codex-acp-adapter/codexadapter"
)

func TestRealV2MCPAndTerminalSmoke(t *testing.T) {
	if os.Getenv("ACP_ADAPTER_REAL_CLI_SMOKE") != "1" {
		t.Skip("set ACP_ADAPTER_REAL_CLI_SMOKE=1")
	}
	terminalUpdates := 0
	c := acptest.NewLiveClient(t, codexadapter.NewProtocolServerWithRunner("controls-smoke", nil), acptest.WithLiveResponseHandler(func(c *acptest.LiveClient, r acptest.Response) {
		if r.Method == "session/update" && strings.Contains(string(r.Params), `"sessionUpdate":"terminal_update"`) {
			terminalUpdates++
		}
		if r.Method == "session/request_permission" {
			var p struct {
				Options []struct {
					ID   string `json:"optionId"`
					Kind string `json:"kind"`
				} `json:"options"`
			}
			_ = json.Unmarshal(r.Params, &p)
			outcome := map[string]string{"outcome": "cancelled"}
			for _, option := range p.Options {
				if option.Kind == "allow_once" {
					outcome = map[string]string{"outcome": "selected", "optionId": option.ID}
					break
				}
			}
			c.Write(map[string]any{"jsonrpc": "2.0", "id": r.ID, "result": map[string]any{"outcome": outcome}})
		}
	}))
	replies := c.Request("init", "initialize", map[string]any{"protocolVersion": 2, "info": map[string]any{"name": "smoke", "version": "test"}}, time.Minute)
	if replies[len(replies)-1].Error != nil {
		t.Fatal(replies[len(replies)-1].Error)
	}
	dir := t.TempDir()
	record := filepath.Join(dir, "record.txt")
	command := acptest.BuildMCPStdioEchoServer(t, dir)
	cwd := t.TempDir()
	servers := []any{map[string]any{"type": "stdio", "name": "hecatesmoke", "command": command, "env": []any{map[string]string{"name": "ACP_MCP_ECHO_RECORD_PATH", "value": record}}}}
	replies = c.Request("new", "session/new", map[string]any{"cwd": cwd, "mcpServers": servers, "configOptions": []any{map[string]any{"configId": "approval_policy", "type": "id", "value": "bypass"}}}, time.Minute)
	if replies[len(replies)-1].Error != nil {
		t.Fatal(replies[len(replies)-1].Error)
	}
	var session struct {
		ID string `json:"sessionId"`
	}
	replies[len(replies)-1].ResultInto(t, &session)
	replies = c.Request("prompt", "session/prompt", map[string]any{"sessionId": session.ID, "prompt": []any{map[string]any{"type": "text", "text": "Use the MCP tool named echo from server hecatesmoke exactly once with text v2-mcp-smoke. Then reply briefly with DONE. Do not inspect files or run shell commands."}}}, time.Minute)
	if replies[len(replies)-1].Error != nil {
		t.Fatal(replies[len(replies)-1].Error)
	}
	deadline := time.Now().Add(4 * time.Minute)
	idle := false
	for time.Now().Before(deadline) && !idle {
		replies = c.Request("state", "session/resume", map[string]any{"sessionId": session.ID, "cwd": cwd, "mcpServers": servers}, time.Minute)
		for _, r := range replies {
			if r.Error != nil {
				t.Fatal(r.Error)
			}
			if r.Method != "session/update" {
				continue
			}
			var p struct {
				Update struct {
					State  string `json:"state"`
					Reason string `json:"stopReason"`
				} `json:"update"`
			}
			_ = json.Unmarshal(r.Params, &p)
			if p.Update.State == "idle" {
				if p.Update.Reason != "end_turn" {
					t.Fatalf("stop=%s", p.Update.Reason)
				}
				idle = true
			}
		}
		if !idle {
			time.Sleep(100 * time.Millisecond)
		}
	}
	if !idle || terminalUpdates < 2 {
		t.Fatalf("idle=%v terminalUpdates=%d", idle, terminalUpdates)
	}
	assertRealCLIMCPRecord(t, record, "v2-mcp-smoke")
	c.Request(fmt.Sprint("close"), "session/close", map[string]any{"sessionId": session.ID}, time.Minute)
}
