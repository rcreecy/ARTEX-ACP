package server

import (
	"context"
	"fmt"
	"os"
	"strings"

	"github.com/Autumn-27/artex/agent/codexacp"
	"github.com/Autumn-27/artex/db"
)

// ExecuteCodexACP is the initial alternative worker path. It is intentionally
// explicit and opt-in: planner and Norma workers continue to use their current
// provider path. The terminal result is persisted by the same activity funnel
// used by every existing ARTEX execution path.
func (e *Engine) ExecuteCodexACP(ctx context.Context, t *Task, prompt, workingDir string) (db.Activity, error) {
	if t == nil || t.Store == nil {
		return db.Activity{}, fmt.Errorf("codex ACP task is not attached to an exploration")
	}
	command := strings.Fields(os.Getenv("ARTEX_CODEX_ACP_COMMAND"))
	if len(command) == 0 {
		command = []string{"codex-acp", "--sandbox=read-only"}
	}
	result, err := (codexacp.Client{Command: command, WorkingDir: workingDir}).Execute(ctx, prompt)
	if err != nil {
		activity := e.emitActivity(t, db.Activity{Worker: "codex-acp", Kind: "result", IsError: true, Summary: err.Error(), Detail: err.Error()})
		return activity, err
	}
	text := strings.TrimSpace(result.Text)
	if text == "" {
		text = "(Codex ACP completed without text output)"
	}
	activity := e.emitActivity(t, db.Activity{Worker: "codex-acp", Kind: "result", Summary: text, Detail: text})
	return activity, nil
}
