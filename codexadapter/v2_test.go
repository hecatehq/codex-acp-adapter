package codexadapter_test

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/hecatehq/acp-adapter-kit/acptest"
	"github.com/hecatehq/acp-adapter-kit/commandbridge"
	adapterprocess "github.com/hecatehq/acp-adapter-kit/process"
	"github.com/hecatehq/codex-acp-adapter/codexadapter"
)

func TestExperimentalV2ProviderPrompt(t *testing.T) {
	calls := 0
	runner := commandbridge.RunnerFunc(func(ctx context.Context, s adapterprocess.Spec) (adapterprocess.Result, error) {
		calls++
		if s.Command == "" || s.Dir == "" {
			t.Error("missing fixed provider boundary")
		}
		return adapterprocess.Result{Stdout: []byte(`{"type":"item.completed","item":{"type":"agent_message","text":"v2 answer"}}` + "\n")}, nil
	})
	client := acptest.NewLiveClient(t, codexadapter.NewProtocolServerWithRunner("test", runner))
	replies := client.Request("init", "initialize", map[string]any{"protocolVersion": 2, "info": map[string]any{"name": "fixture", "version": "test"}}, time.Second)
	var init struct {
		ProtocolVersion int `json:"protocolVersion"`
	}
	replies[len(replies)-1].ResultInto(t, &init)
	if init.ProtocolVersion != 2 {
		t.Fatal("v2 not negotiated")
	}
	cwd := t.TempDir()
	replies = client.Request("new", "session/new", map[string]any{"cwd": cwd}, time.Second)
	var session struct {
		ID string `json:"sessionId"`
	}
	replies[len(replies)-1].ResultInto(t, &session)
	for i := 0; i < 2; i++ {
		all := client.Request(fmt.Sprint("prompt", i), "session/prompt", map[string]any{"sessionId": session.ID, "prompt": []any{map[string]any{"type": "text", "text": "hello"}}}, time.Second)
		idle := false
		for j := 0; j < 100 && !idle; j++ {
			replies = client.Request("state", "session/resume", map[string]any{"sessionId": session.ID, "cwd": cwd}, time.Second)
			all = append(all, replies...)
			for _, r := range replies {
				if r.Error != nil {
					t.Fatal(r.Error)
				}
				if r.Method == "session/update" {
					var p struct {
						Update struct {
							State      string `json:"state"`
							StopReason string `json:"stopReason"`
						} `json:"update"`
					}
					_ = json.Unmarshal(r.Params, &p)
					if p.Update.State == "idle" {
						if p.Update.StopReason != "end_turn" {
							t.Fatalf("stop=%s", p.Update.StopReason)
						}
						idle = true
					}
				}
			}
			time.Sleep(time.Millisecond)
		}
		found := false
		for _, r := range all {
			if r.Method == "session/update" && strings.Contains(string(r.Params), "v2 answer") {
				found = true
			}
		}
		if !idle || !found {
			t.Fatal("v2 output/completion missing")
		}
	}
	if calls != 2 {
		t.Fatalf("calls=%d", calls)
	}
	client.Request("close", "session/close", map[string]any{"sessionId": session.ID}, time.Second)
}
