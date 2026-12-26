package codexadapter_test

import (
	"context"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/hecatehq/acp-adapter-kit/acptest"
	"github.com/hecatehq/acp-adapter-kit/commandbridge"
	adapterprocess "github.com/hecatehq/acp-adapter-kit/process"
	"github.com/hecatehq/codex-acp-adapter/codexadapter"
)

func TestV2MCPConfigAndTerminalForwarding(t *testing.T) {
	captured := make(chan []string, 1)
	terminalUpdates := 0
	runner := commandbridge.RunnerFunc(func(ctx context.Context, s adapterprocess.Spec) (adapterprocess.Result, error) {
		captured <- s.Args
		return adapterprocess.Result{Stdout: []byte(`{"type":"item.completed","item":{"type":"agent_message","text":"controls ok"}}` + "\n")}, nil
	})
	c := acptest.NewLiveClient(t, codexadapter.NewProtocolServerWithRunner("controls", runner), acptest.WithLiveResponseHandler(func(c *acptest.LiveClient, r acptest.Response) {
		if r.Method == "session/update" && strings.Contains(string(r.Params), `"sessionUpdate":"terminal_update"`) {
			terminalUpdates++
		}
	}))
	c.Request("init", "initialize", map[string]any{"protocolVersion": 2, "info": map[string]any{"name": "fixture", "version": "test"}}, time.Second)
	cwd := t.TempDir()
	executable := filepath.Join(cwd, "mcp-server")
	servers := []any{map[string]any{"type": "stdio", "name": "local", "command": executable}, map[string]any{"type": "http", "name": "remote", "url": "https://mcp.example.test", "headers": []any{map[string]string{"name": "Authorization", "value": "fixture-secret"}}}}
	replies := c.Request("new", "session/new", map[string]any{"cwd": cwd, "mcpServers": servers, "configOptions": []any{map[string]any{"configId": "model", "type": "id", "value": "gpt-5"}}}, time.Second)
	if replies[len(replies)-1].Error != nil {
		t.Fatal(replies[len(replies)-1].Error)
	}
	var session struct {
		ID     string `json:"sessionId"`
		Config []any  `json:"configOptions"`
	}
	replies[len(replies)-1].ResultInto(t, &session)
	if len(session.Config) == 0 {
		t.Fatal("no config options")
	}
	c.Request("prompt", "session/prompt", map[string]any{"sessionId": session.ID, "prompt": []any{map[string]any{"type": "text", "text": "hello"}}}, time.Second)
	args := strings.Join(<-captured, "\n")
	for _, want := range []string{"gpt-5", filepath.Base(executable), "mcp.example.test", "fixture-secret"} {
		if !strings.Contains(args, want) {
			t.Fatalf("provider argv missing %q", want)
		}
	}
	idle := false
	for i := 0; i < 100 && !idle; i++ {
		replies = c.Request("state", "session/resume", map[string]any{"sessionId": session.ID, "cwd": cwd, "mcpServers": servers}, time.Second)
		for _, r := range replies {
			if r.Method == "session/update" && strings.Contains(string(r.Params), `"state":"idle"`) {
				idle = true
			}
		}
		time.Sleep(time.Millisecond)
	}
	if !idle || terminalUpdates < 2 {
		t.Fatalf("idle=%v terminalUpdates=%d", idle, terminalUpdates)
	}
}
