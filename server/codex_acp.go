package server

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"strings"

	"github.com/Autumn-27/artex/agent/codexacp"
	"github.com/Autumn-27/artex/db"
	acp "github.com/coder/acp-go-sdk"
)

// ExecuteCodexACP is the initial alternative worker path. It is intentionally
// explicit and opt-in: planner and Norma workers continue to use their current
// provider path. The terminal result is persisted by the same activity funnel
// used by every existing ARTEX execution path.
func (e *Engine) ExecuteCodexACP(ctx context.Context, t *Task, prompt, workingDir string) (db.Activity, error) {
	if t == nil || t.Store == nil {
		return db.Activity{}, fmt.Errorf("codex ACP task is not attached to an exploration")
	}
	if err := os.MkdirAll(workingDir, 0o700); err != nil {
		return db.Activity{}, fmt.Errorf("codex ACP working directory: %w", err)
	}
	command := strings.Fields(os.Getenv("ARTEX_CODEX_ACP_COMMAND"))
	if len(command) == 0 {
		command = []string{"codex-acp", "--sandbox=read-only"}
	}
	var allowCommands []string
	for _, name := range strings.Split(os.Getenv("ARTEX_CODEX_ACP_ALLOW_COMMANDS"), ",") {
		if name = strings.TrimSpace(name); name != "" {
			allowCommands = append(allowCommands, name)
		}
	}
	var sessionID string
	if activities, _, listErr := t.Store.ActivityList(nil, 0, 1000); listErr == nil {
		for i := len(activities) - 1; i >= 0; i-- {
			if activities[i].Worker != "codex-acp" || len(activities[i].Metadata) == 0 {
				continue
			}
			var meta struct {
				SessionID string `json:"codex_session_id"`
			}
			if json.Unmarshal(activities[i].Metadata, &meta) == nil && meta.SessionID != "" {
				sessionID = meta.SessionID
				break
			}
		}
	}
	var mcpServers []acp.McpServer
	if os.Getenv("ARTEX_CODEX_ACP_MCP") == "1" {
		mcpCommand := strings.Fields(os.Getenv("ARTEX_CODEX_ACP_MCP_COMMAND"))
		if len(mcpCommand) == 0 {
			mcpCommand = []string{"artex-acp-mcp"}
		}
		mcpEnv := []acp.EnvVariable{
			{Name: "ARTEX_ACP_MCP_TASK_ID", Value: t.ID},
			{Name: "ARTEX_ACP_MCP_EXPLORATION_ID", Value: fmt.Sprintf("%d", t.ExpID)},
			{Name: "ARTEX_ACP_MCP_DATA_DIR", Value: workingDir},
		}
		if dsn := os.Getenv("ARTEX_PG_DSN"); dsn != "" {
			mcpEnv = append(mcpEnv, acp.EnvVariable{Name: "ARTEX_PG_DSN", Value: dsn})
		}
		mcpServers = append(mcpServers, acp.McpServer{Stdio: &acp.McpServerStdio{
			Name:    "artex-planner-tools",
			Command: mcpCommand[0],
			Args:    mcpCommand[1:],
			Env:     mcpEnv,
		}})
	}
	result, err := (codexacp.Client{Command: command, WorkingDir: workingDir, SessionID: sessionID, AllowCommands: allowCommands, MCPServers: mcpServers}).Execute(ctx, prompt)
	if err != nil {
		activity := e.emitActivity(t, db.Activity{Worker: "codex-acp", Kind: "result", IsError: true, Summary: err.Error(), Detail: err.Error()})
		return activity, err
	}
	text := strings.TrimSpace(result.Text)
	if text == "" {
		text = "(Codex ACP completed without text output)"
	}
	metadata := func(kind string) []byte {
		encoded, _ := json.Marshal(map[string]string{
			"execution_backend": "codex-acp",
			"task_id":           t.ID,
			"codex_session_id":  result.SessionID,
			"stop_reason":       result.StopReason,
			"evidence_kind":     kind,
		})
		return encoded
	}
	for _, detail := range result.ToolUses {
		e.emitActivity(t, db.Activity{Worker: "codex-acp", Kind: "tool_use", Summary: "ACP tool call", Detail: detail, Metadata: metadata("tool_use")})
	}
	for _, detail := range result.ToolResults {
		e.emitActivity(t, db.Activity{Worker: "codex-acp", Kind: "tool_result", Summary: "ACP tool update", Detail: detail, Metadata: metadata("tool_result")})
	}
	activity := e.emitActivity(t, db.Activity{Worker: "codex-acp", Kind: "result", Summary: text, Detail: text, Metadata: metadata("result")})
	return activity, nil
}
