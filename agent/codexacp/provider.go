package codexacp

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"iter"
	"os"
	"path/filepath"
	"strings"
	"sync"

	"github.com/Autumn-27/norma/llm"
	acp "github.com/coder/acp-go-sdk"
)

// Provider adapts the maintained Codex ACP client to Norma's provider contract.
// ACP/MCP owns tool execution; this adapter only renders provider-neutral
// messages into one ACP turn and converts the returned assistant text back into
// normalized provider events.
type Provider struct {
	Command           []string
	WorkingDir        string
	SessionFile       string
	TaskID            string
	ExplorationID     int64
	MCPCommand        []string
	MCPAgent          string
	MCPDataDir        string
	MCPMode           string
	MCPSkillDir       string
	MCPSessionID      string
	MCPConversationID int64
	AllowCommands     []string
	Stderr            io.Writer
	OnResult          func(Result)

	mu      sync.Mutex
	session string
	loaded  bool
}

func (p *Provider) Stream(ctx context.Context, req llm.CompletionRequest) iter.Seq2[llm.StreamEvent, error] {
	return func(yield func(llm.StreamEvent, error) bool) {
		result, err := p.execute(ctx, req)
		if err != nil {
			yield(llm.StreamEvent{}, err)
			return
		}
		yield(llm.StreamEvent{Type: llm.SEMessageStart}, nil)
		if result.Text != "" {
			yield(llm.StreamEvent{Type: llm.SETextDelta, Text: result.Text}, nil)
		}
		yield(llm.StreamEvent{Type: llm.SEMessageDelta, StopReason: result.StopReason}, nil)
		yield(llm.StreamEvent{Type: llm.SEMessageStop}, nil)
	}
}

func (p *Provider) Complete(ctx context.Context, req llm.CompletionRequest) (llm.Message, string, llm.Usage, error) {
	result, err := p.execute(ctx, req)
	if err != nil {
		return llm.Message{}, "", llm.Usage{}, err
	}
	return llm.Message{Role: llm.RoleAssistant, Content: []llm.ContentBlock{{Type: llm.BlockText, Text: result.Text}}}, result.StopReason, llm.Usage{}, nil
}

func (p *Provider) execute(ctx context.Context, req llm.CompletionRequest) (Result, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if !p.loaded {
		p.session = readSessionFile(p.SessionFile)
		p.loaded = true
	}
	client := Client{
		Command:       p.Command,
		WorkingDir:    p.WorkingDir,
		SessionID:     p.session,
		AllowCommands: p.AllowCommands,
		MCPServers:    p.mcpServers(),
		Stderr:        p.Stderr,
	}
	result, err := client.Execute(ctx, renderRequest(req))
	if err != nil {
		return Result{}, err
	}
	p.session = result.SessionID
	writeSessionFile(p.SessionFile, p.session)
	if p.OnResult != nil {
		p.OnResult(result)
	}
	return result, nil
}

func (p *Provider) mcpServers() []acp.McpServer {
	if p.MCPAgent == "" || len(p.MCPCommand) == 0 {
		return nil
	}
	env := []acp.EnvVariable{
		{Name: "ARTEX_ACP_MCP_TASK_ID", Value: p.TaskID},
		{Name: "ARTEX_ACP_MCP_EXPLORATION_ID", Value: fmt.Sprintf("%d", p.ExplorationID)},
		{Name: "ARTEX_ACP_MCP_DATA_DIR", Value: p.MCPDataDir},
		{Name: "ARTEX_ACP_MCP_AGENT", Value: p.MCPAgent},
		{Name: "ARTEX_ACP_MCP_MODE", Value: p.MCPMode},
		{Name: "ARTEX_ACP_MCP_SKILL_DIR", Value: p.MCPSkillDir},
		{Name: "ARTEX_ACP_MCP_SESSION_ID", Value: p.MCPSessionID},
		{Name: "ARTEX_ACP_MCP_CONVERSATION_ID", Value: fmt.Sprintf("%d", p.MCPConversationID)},
	}
	if dsn := os.Getenv("ARTEX_PG_DSN"); dsn != "" {
		env = append(env, acp.EnvVariable{Name: "ARTEX_PG_DSN", Value: dsn})
	}
	if os.Getenv("ARTEX_CODEX_ACP_DEBUG") == "1" {
		env = append(env, acp.EnvVariable{Name: "ARTEX_ACP_MCP_DEBUG", Value: "1"})
	}
	name := "artex-" + p.MCPAgent + "-tools"
	if p.MCPMode == "chat" {
		name = "artex-chat-tools"
	}
	return []acp.McpServer{{Stdio: &acp.McpServerStdio{
		Name:    name,
		Command: p.MCPCommand[0],
		Args:    p.MCPCommand[1:],
		Env:     env,
	}}}
}

func renderRequest(req llm.CompletionRequest) string {
	var b strings.Builder
	for _, segment := range req.System {
		if strings.TrimSpace(segment) == "" {
			continue
		}
		b.WriteString("[SYSTEM]\n")
		b.WriteString(segment)
		b.WriteString("\n\n")
	}
	for _, message := range req.Messages {
		b.WriteString("[")
		b.WriteString(string(message.Role))
		b.WriteString("]\n")
		b.WriteString(message.Text())
		b.WriteString("\n\n")
	}
	return strings.TrimSpace(b.String())
}

func readSessionFile(path string) string {
	if path == "" {
		return ""
	}
	b, err := os.ReadFile(path)
	if err != nil {
		return ""
	}
	var state struct {
		SessionID string `json:"session_id"`
	}
	if json.Unmarshal(b, &state) != nil {
		return ""
	}
	return state.SessionID
}

func writeSessionFile(path, session string) {
	if path == "" || session == "" {
		return
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return
	}
	b, _ := json.Marshal(struct {
		SessionID string `json:"session_id"`
	}{SessionID: session})
	_ = os.WriteFile(path, b, 0o600)
}

var _ llm.Provider = (*Provider)(nil)
