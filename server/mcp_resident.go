package server

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"strings"
	"sync"

	"github.com/Autumn-27/norma/permission"
	actool "github.com/Autumn-27/norma/tool"
	"github.com/neouks/series/agent"
)

// residentMCPTool keeps the native MCP name visible with a small, stable
// declaration. The first call returns the complete contract before execution.
type residentMCPTool struct {
	actool.CoreTool
	mu    sync.Mutex
	shown bool
	token string
}

func newResidentMCPTool(t actool.CoreTool) actool.CoreTool {
	var random [16]byte
	if _, err := rand.Read(random[:]); err != nil {
		panic(err)
	}
	return &residentMCPTool{CoreTool: t, token: hex.EncodeToString(random[:])}
}

func (t *residentMCPTool) Description() string {
	brief := []rune(strings.Join(strings.Fields(t.CoreTool.Description()), " "))
	if len(brief) > 120 {
		brief = append(brief[:120], '…')
	}
	return string(brief) + "。首次调用只返回完整说明与参数 Schema；阅读后再以 mode=execute、params=实际参数执行。"
}

func (t *residentMCPTool) Prompt() string { return "" }

func (t *residentMCPTool) InputSchema() map[string]any {
	return map[string]any{"type": "object", "properties": map[string]any{
		"mode":           map[string]any{"type": "string", "enum": []string{"help", "execute"}, "description": "首次调用使用 help；阅读返回的完整说明后使用 execute"},
		"params":         map[string]any{"type": "object", "description": "execute 时传入，结构以 help 返回的 Schema 为准"},
		"contract_token": map[string]any{"type": "string", "description": "execute 时传入 help 返回的 contract_token"},
	}, "required": []string{"mode"}}
}

type residentMCPInput struct {
	Mode   string          `json:"mode"`
	Params json.RawMessage `json:"params"`
	Token  string          `json:"contract_token"`
}

func (t *residentMCPTool) contractReady(in residentMCPInput) bool {
	t.mu.Lock()
	defer t.mu.Unlock()
	return t.shown && in.Token == t.token
}

func (t *residentMCPTool) IsReadOnly(raw json.RawMessage) bool {
	var in residentMCPInput
	if json.Unmarshal(raw, &in) != nil || in.Mode != "execute" {
		return true
	}
	return !t.contractReady(in) || t.CoreTool.IsReadOnly(in.Params)
}

func (t *residentMCPTool) IsConcurrencySafe(raw json.RawMessage) bool {
	var in residentMCPInput
	return json.Unmarshal(raw, &in) == nil && in.Mode == "execute" && t.contractReady(in) && t.CoreTool.IsConcurrencySafe(in.Params)
}

func (t *residentMCPTool) CheckPermissions(ctx context.Context, raw json.RawMessage, pc permission.Context) permission.Decision {
	var in residentMCPInput
	if json.Unmarshal(raw, &in) != nil || in.Mode != "execute" {
		return permission.Allowed()
	}
	if !t.contractReady(in) {
		return permission.Allowed()
	}
	return t.CoreTool.CheckPermissions(ctx, in.Params, pc)
}

func (t *residentMCPTool) Call(ctx context.Context, raw json.RawMessage, tc *actool.ToolContext) (actool.Result, error) {
	var in residentMCPInput
	if err := json.Unmarshal(raw, &in); err != nil {
		return actool.Errorf("invalid MCP call: " + err.Error()), nil
	}
	if in.Mode != "help" && in.Mode != "execute" {
		return actool.Errorf("mode must be help or execute"), nil
	}
	if in.Mode == "help" || !t.contractReady(in) {
		t.mu.Lock()
		t.shown = true
		t.mu.Unlock()
		body, _ := json.Marshal(map[string]any{"name": t.Name(), "description": t.CoreTool.Description(), "schema": t.CoreTool.InputSchema(), "contract_token": t.token, "next": "使用 mode=execute、contract_token 和按 schema 填写的 params；本次未执行工具"})
		return actool.Text(string(body)), nil
	}
	if len(in.Params) == 0 {
		in.Params = json.RawMessage(`{}`)
	}
	var schema map[string]any
	encoded, _ := json.Marshal(t.CoreTool.InputSchema())
	_ = json.Unmarshal(encoded, &schema)
	if err := actool.ValidateInput(schema, in.Params); err != nil {
		return actool.Errorf("invalid MCP params: " + err.Error()), nil
	}
	params, err := agent.PrepareToolInput(t.CoreTool, in.Params)
	if err != nil {
		return actool.Errorf("invalid MCP params: " + err.Error()), nil
	}
	return t.CoreTool.Call(ctx, params, tc)
}
