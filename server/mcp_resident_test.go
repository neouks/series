package server

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"github.com/Autumn-27/norma/permission"
	"github.com/Autumn-27/norma/skill"
	actool "github.com/Autumn-27/norma/tool"
)

func TestResidentMCPShowsContractBeforeExecution(t *testing.T) {
	calls := 0
	full := "MCP tool purpose. " + strings.Repeat("private parameter guidance ", 25)
	base := actool.Build(actool.Spec{
		Name: "mcp__fixture__run", Description: full,
		Schema: map[string]any{"type": "object", "properties": map[string]any{"target": map[string]any{"type": "string"}}, "required": []string{"target"}},
		Permissions: func(context.Context, json.RawMessage, permission.Context) permission.Decision {
			return permission.AskUser("run?")
		},
		Run: func(_ context.Context, in json.RawMessage, _ *actool.ToolContext) (actool.Result, error) {
			calls++
			return actool.Text(string(in)), nil
		},
	})
	resident := newResidentMCPTool(base)
	if resident.Name() != base.Name() || strings.Contains(resident.Description(), full) || resident.Prompt() != "" {
		t.Fatal("resident declaration contains the full MCP contract")
	}
	if strings.Contains(string(mustResidentJSON(t, resident.InputSchema())), "target") {
		t.Fatal("full MCP parameters leaked into resident schema")
	}
	fullBytes := len(mustResidentJSON(t, map[string]any{"name": base.Name(), "description": base.Description(), "parameters": base.InputSchema()}))
	residentBytes := len(mustResidentJSON(t, map[string]any{"name": resident.Name(), "description": resident.Description(), "parameters": resident.InputSchema()}))
	if residentBytes >= fullBytes {
		t.Fatalf("resident declaration did not reduce context: %d >= %d", residentBytes, fullBytes)
	}
	first, err := resident.Call(t.Context(), json.RawMessage(`{"mode":"execute","params":{"target":"example.test"}}`), nil)
	if err != nil || first.IsError || calls != 0 || !strings.Contains(first.Flatten(), full) || !strings.Contains(first.Flatten(), `"target"`) {
		t.Fatalf("first call must return complete help without execution: calls=%d result=%s err=%v", calls, first.Flatten(), err)
	}
	var help struct {
		Token string `json:"contract_token"`
	}
	if err := json.Unmarshal([]byte(first.Flatten()), &help); err != nil || help.Token == "" {
		t.Fatal("help did not return a session contract token", err)
	}
	bad, err := resident.Call(t.Context(), mustResidentJSON(t, map[string]any{"mode": "execute", "params": map[string]any{}, "contract_token": help.Token}), nil)
	if err != nil || !bad.IsError || calls != 0 {
		t.Fatal("invalid parameters reached MCP handler")
	}
	valid := mustResidentJSON(t, map[string]any{"mode": "execute", "params": map[string]any{"target": "example.test"}, "contract_token": help.Token})
	if decision := resident.CheckPermissions(t.Context(), valid, permission.Context{}); decision.Behavior != permission.Ask {
		t.Fatal("execution lost the underlying permission decision")
	}
	got, err := resident.Call(t.Context(), valid, nil)
	if err != nil || got.IsError || calls != 1 || !strings.Contains(got.Flatten(), "example.test") {
		t.Fatalf("valid second call did not execute: calls=%d result=%s err=%v", calls, got.Flatten(), err)
	}
}

func TestResidentSkillListsBrieflyAndLoadsFullBody(t *testing.T) {
	reg := skill.NewRegistry()
	reg.Add(skill.Skill{Name: "fixture", Description: strings.Repeat("brief purpose ", 30), Instructions: "FULL_SKILL_INSTRUCTIONS"})
	tool := compactSkillTool(reg)
	if !strings.Contains(tool.Prompt(), "fixture") || len(tool.Prompt()) > 240 || strings.Contains(tool.Prompt(), "FULL_SKILL_INSTRUCTIONS") {
		t.Fatal("skill catalog is not concise")
	}
	result, err := tool.Call(t.Context(), json.RawMessage(`{"name":"fixture"}`), nil)
	if err != nil || result.IsError || len(result.Extra) == 0 || !strings.Contains(result.Extra[0].Content[0].Text, "FULL_SKILL_INSTRUCTIONS") {
		t.Fatal("invocation did not load full skill instructions", err)
	}
}

func mustResidentJSON(t *testing.T, value any) []byte {
	t.Helper()
	raw, err := json.Marshal(value)
	if err != nil {
		t.Fatal(err)
	}
	return raw
}
