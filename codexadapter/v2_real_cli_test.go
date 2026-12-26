//go:build real_cli

package codexadapter_test

import (
	"encoding/json"
	"fmt"
	"os"
	"testing"
	"time"

	"github.com/hecatehq/acp-adapter-kit/acptest"
	"github.com/hecatehq/codex-acp-adapter/codexadapter"
)

func TestRealV2CLISmoke(t *testing.T) {
	if os.Getenv("ACP_ADAPTER_REAL_CLI_SMOKE") != "1" {
		t.Skip("set ACP_ADAPTER_REAL_CLI_SMOKE=1")
	}
	client := acptest.NewLiveClient(t, codexadapter.NewProtocolServerWithRunner("v2-smoke", nil), acptest.WithLiveResponseHandler(func(c *acptest.LiveClient, r acptest.Response) {
		if r.Method == "session/request_permission" {
			c.Write(json.RawMessage(fmt.Sprintf(`{"jsonrpc":"2.0","id":%s,"result":{"outcome":{"outcome":"cancelled"}}}`, r.ID)))
		}
	}))
	replies := client.Request("init", "initialize", map[string]any{"protocolVersion": 2, "info": map[string]any{"name": "smoke", "version": "test"}}, time.Minute)
	if replies[len(replies)-1].Error != nil {
		t.Fatal(replies[len(replies)-1].Error)
	}
	cwd := t.TempDir()
	replies = client.Request("new", "session/new", map[string]any{"cwd": cwd}, time.Minute)
	var session struct {
		ID string `json:"sessionId"`
	}
	replies[len(replies)-1].ResultInto(t, &session)
	for i := 0; i < 2; i++ {
		replies = client.Request(fmt.Sprint("prompt", i), "session/prompt", map[string]any{"sessionId": session.ID, "prompt": []any{map[string]any{"type": "text", "text": "Reply with one brief sentence confirming this ACP v2 smoke test. Do not inspect files, use tools, or run commands."}}}, time.Minute)
		if replies[len(replies)-1].Error != nil {
			t.Fatal(replies[len(replies)-1].Error)
		}
		deadline := time.Now().Add(4 * time.Minute)
		idle, output := false, false
		for time.Now().Before(deadline) && !idle {
			replies = client.Request("state", "session/resume", map[string]any{"sessionId": session.ID, "cwd": cwd}, time.Minute)
			for _, r := range replies {
				if r.Error != nil {
					t.Fatal(r.Error)
				}
				if r.Method != "session/update" {
					continue
				}
				var p struct {
					Update struct {
						Kind       string `json:"sessionUpdate"`
						State      string `json:"state"`
						StopReason string `json:"stopReason"`
						Content    struct {
							Text string `json:"text"`
						} `json:"content"`
					} `json:"update"`
				}
				_ = json.Unmarshal(r.Params, &p)
				if p.Update.Kind == "agent_message_chunk" && p.Update.Content.Text != "" {
					output = true
				}
				if p.Update.State == "idle" {
					if p.Update.StopReason != "end_turn" {
						t.Fatalf("v2 smoke stop=%s", p.Update.StopReason)
					}
					idle = true
				}
			}
			if !idle {
				time.Sleep(100 * time.Millisecond)
			}
		}
		if !idle || !output {
			t.Fatalf("v2 smoke idle=%v output=%v", idle, output)
		}
	}
	client.Request("close", "session/close", map[string]any{"sessionId": session.ID}, time.Minute)
}
