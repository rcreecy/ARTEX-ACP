package server

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/Autumn-27/artex/agent"
	"github.com/Autumn-27/artex/agent/codexacp"
	"github.com/Autumn-27/artex/db"
	"github.com/Autumn-27/norma/transcript"
	acp "github.com/coder/acp-go-sdk"
)

// ExecuteCodexACP is the initial alternative worker path. It is intentionally
// explicit and opt-in: planner and Norma workers continue to use their current
// provider path. The terminal result is persisted by the same activity funnel
// used by every existing ARTEX execution path.
func (e *Engine) ExecuteCodexACP(ctx context.Context, t *Task, prompt, workingDir string) (db.Activity, error) {
	return e.executeCodexACPFor(ctx, t, prompt, workingDir, "codex-acp")
}

// codexACPCommand returns the configured maintained adapter command. The
// default adapter is headless, so MCP-backed routes use the non-interactive
// approval policy; authorization remains enforced by the ARTEX MCP handlers.
func codexACPCommand(mcp bool) []string {
	command := strings.Fields(os.Getenv("ARTEX_CODEX_ACP_COMMAND"))
	if len(command) > 0 {
		return command
	}
	sandbox := os.Getenv("ARTEX_CODEX_ACP_SANDBOX")
	if sandbox == "" {
		sandbox = "read-only"
	}
	command = []string{"codex-acp", "--sandbox=" + sandbox}
	if mcp || codexACPAllEnabled() {
		command = append(command, "--mcp-approval-policy=allow")
	}
	return command
}

// ExecuteCodexACPPlanner is the opt-in planner gate. The existing ARTEX
// planner remains the default; this route gives Codex the same task-scoped
// planner tools over MCP and derives terminal state from the persisted goal
// store rather than trusting free-form model text.
func (e *Engine) ExecuteCodexACPPlanner(ctx context.Context, t *Task, goal string, triggers []agent.TriggerEvent) (bool, string, error) {
	triggerJSON, _ := json.Marshal(triggers)
	prompt := fmt.Sprintf("You are the ARTEX planner for one planning round.\nGoal: %s\nTrigger events: %s\n\nCall the task-scoped ARTEX MCP tool graph_overview first. Then inspect the current state and either add one or more non-duplicate intents with add_intent, or prove goals with prove_goal only when the goal is truly achieved. Do not use terminal tools, do not target external systems, and do not merely describe what should be done: persist the planning decision through the ARTEX tools. After completing the tool calls, reply briefly.", goal, triggerJSON)
	_, err := e.executeCodexACPFor(ctx, t, prompt, filepath.Join(e.m.dir, "tasks", t.ID), "planner")
	if err != nil {
		return false, "", err
	}
	open, err := t.Store.HasOpenGoal()
	if err != nil {
		return false, "", err
	}
	if !open {
		return true, "all goals are persisted as complete", nil
	}
	return false, "ACP planner completed", nil
}

func (e *Engine) executeCodexACPFor(ctx context.Context, t *Task, prompt, workingDir, workerName string) (db.Activity, error) {
	if t == nil || t.Store == nil {
		return db.Activity{}, fmt.Errorf("codex ACP task is not attached to an exploration")
	}
	if err := os.MkdirAll(workingDir, 0o700); err != nil {
		return db.Activity{}, fmt.Errorf("codex ACP working directory: %w", err)
	}
	useMCP := os.Getenv("ARTEX_CODEX_ACP_MCP") == "1" || codexACPAllEnabled()
	command := codexACPCommand(useMCP)
	var allowCommands []string
	for _, name := range strings.Split(os.Getenv("ARTEX_CODEX_ACP_ALLOW_COMMANDS"), ",") {
		if name = strings.TrimSpace(name); name != "" {
			allowCommands = append(allowCommands, name)
		}
	}
	var sessionID string
	if activities, _, listErr := t.Store.ActivityList(nil, 0, 1000); listErr == nil {
		for i := len(activities) - 1; i >= 0; i-- {
			if activities[i].Worker != workerName || len(activities[i].Metadata) == 0 {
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
	if useMCP {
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
		if os.Getenv("ARTEX_CODEX_ACP_DEBUG") == "1" {
			mcpEnv = append(mcpEnv, acp.EnvVariable{Name: "ARTEX_ACP_MCP_DEBUG", Value: "1"})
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
		activity := e.emitActivity(t, db.Activity{Worker: workerName, Kind: "result", IsError: true, Summary: err.Error(), Detail: err.Error()})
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
		e.emitActivity(t, db.Activity{Worker: workerName, Kind: "tool_use", Summary: "ACP tool call", Detail: detail, Metadata: metadata("tool_use")})
	}
	for _, detail := range result.ToolResults {
		e.emitActivity(t, db.Activity{Worker: workerName, Kind: "tool_result", Summary: "ACP tool update", Detail: detail, Metadata: metadata("tool_result")})
	}
	activity := e.emitActivity(t, db.Activity{Worker: workerName, Kind: "result", Summary: text, Detail: text, Metadata: metadata("result")})
	return activity, nil
}

// codexACPChatAgent is the process-global conversation route for
// ARTEX_CODEX_ACP_ALL. Each conversation gets its own ACP session file and
// working directory; this preserves multi-turn continuity without sharing one
// Codex session across unrelated chat threads. The existing ChatAgent remains
// the default when the all-consumer switch is absent.
func (s *Server) codexACPChatAgent(c *db.Conversation) *agent.ChatAgent {
	if !codexACPAllEnabled() || c == nil {
		return nil
	}
	key := fmt.Sprintf("conversation-%d", c.ID)
	workDir := filepath.Join(s.m.dir, "acp-conversations", key)
	if err := os.MkdirAll(workDir, 0o700); err != nil {
		return nil
	}
	sessionID := fmt.Sprintf("conv-%d", c.ID)
	sessionWorkDir := filepath.Join(s.m.dir, "sessions", sessionID)
	if err := os.MkdirAll(sessionWorkDir, 0o700); err != nil {
		return nil
	}
	mcpCommand := strings.Fields(os.Getenv("ARTEX_CODEX_ACP_MCP_COMMAND"))
	if len(mcpCommand) == 0 {
		mcpCommand = []string{"artex-acp-mcp"}
	}
	provider := &codexacp.Provider{
		Command:           codexACPCommand(true),
		WorkingDir:        sessionWorkDir,
		SessionFile:       filepath.Join(s.m.dir, "acp-sessions", key+".json"),
		MCPCommand:        mcpCommand,
		MCPAgent:          c.AgentKey,
		MCPDataDir:        sessionWorkDir,
		MCPMode:           "chat",
		MCPSkillDir:       s.skillDir,
		MCPSessionID:      sessionID,
		MCPConversationID: c.ID,
		OnResult: func(result codexacp.Result) {
			meta := func(kind string) []byte {
				encoded, _ := json.Marshal(map[string]string{
					"execution_backend": "codex-acp",
					"conversation_id":   fmt.Sprintf("%d", c.ID),
					"codex_session_id":  result.SessionID,
					"evidence_kind":     kind,
				})
				return encoded
			}
			for _, detail := range result.ToolUses {
				_, _ = s.m.pg.AppendConvActivity(c.ID, db.Activity{Worker: c.AgentKey, Kind: "tool_use", Summary: "ACP provider tool call", Detail: detail, Metadata: meta("tool_use")})
			}
			for _, detail := range result.ToolResults {
				_, _ = s.m.pg.AppendConvActivity(c.ID, db.Activity{Worker: c.AgentKey, Kind: "tool_result", Summary: "ACP provider tool result", Detail: detail, Metadata: meta("tool_result")})
			}
		},
	}
	chat := agent.NewChatAgent(provider, "codex-acp", s.m.dir,
		transcript.NewStore(filepath.Join(s.m.dir, "transcripts")), agent.Config{}.CompactionWindow())
	chat.SetACPToolBridge(true)
	chat.SetProxy(s.m.ProxyAddr(), s.m.ProxyCACert())
	chat.SetWebSearch(s.m.WebSearchOpts())
	chat.SetGuard(s.chatGuard())
	chat.SetNonStreaming(func() bool { return false })
	chat.SetMaxTokens(func() int { return 0 })
	chat.SetNoaEnabled(s.m.NoaCompactionEnabled)
	return chat
}
