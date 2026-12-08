package server

import (
	"strings"

	"github.com/Autumn-27/norma/skill"
	actool "github.com/Autumn-27/norma/tool"
)

type residentSkillTool struct {
	actool.CoreTool
	prompt string
}

func (t *residentSkillTool) Prompt() string { return t.prompt }

func compactSkillTool(reg *skill.Registry) actool.CoreTool {
	var b strings.Builder
	b.WriteString("Available skills (call Skill with name to read full instructions):")
	for _, s := range reg.List() {
		purpose := []rune(strings.Join(strings.Fields(s.Description), " "))
		if len(purpose) > 120 {
			purpose = append(purpose[:120], '…')
		}
		b.WriteString("\n- ")
		b.WriteString(s.Name)
		if len(purpose) > 0 {
			b.WriteString(": ")
			b.WriteString(string(purpose))
		}
	}
	return &residentSkillTool{CoreTool: reg.Tool(), prompt: b.String()}
}
