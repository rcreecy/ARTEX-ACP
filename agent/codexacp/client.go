// Package codexacp is the deliberately narrow ARTEX client for the maintained
// Baldaworks Codex ACP adapter. The adapter owns ACP/App Server translation and
// Codex session management; this package only owns process supervision and
// extraction of the structured ACP result.
package codexacp

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"

	acp "github.com/coder/acp-go-sdk"
)

type Result struct {
	SessionID   string
	Text        string
	StopReason  string
	Usage       *acp.Usage
	ToolUses    []string
	ToolResults []string
}

type Client struct {
	Command       []string
	WorkingDir    string
	Stderr        io.Writer
	SessionID     string
	AllowCommands []string
	MCPServers    []acp.McpServer
}

func (c Client) Execute(ctx context.Context, prompt string) (Result, error) {
	if len(c.Command) == 0 {
		return Result{}, errors.New("codex ACP command is required")
	}
	if ctx == nil {
		ctx = context.Background()
	}
	cmd := exec.CommandContext(ctx, c.Command[0], c.Command[1:]...)
	cmd.Dir = c.WorkingDir
	if c.Stderr != nil {
		cmd.Stderr = c.Stderr
	} else if os.Getenv("ARTEX_CODEX_ACP_DEBUG") == "1" {
		cmd.Stderr = os.Stderr
	} else {
		cmd.Stderr = io.Discard
	}
	stdin, err := cmd.StdinPipe()
	if err != nil {
		return Result{}, fmt.Errorf("codex ACP stdin: %w", err)
	}
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		_ = stdin.Close()
		return Result{}, fmt.Errorf("codex ACP stdout: %w", err)
	}
	if err := cmd.Start(); err != nil {
		_ = stdin.Close()
		return Result{}, fmt.Errorf("start codex ACP adapter: %w", err)
	}

	client := &client{updates: make(chan acp.SessionNotification, 256), workingDir: c.WorkingDir, allowCommands: c.AllowCommands, terminals: map[acp.TerminalId]*terminal{}}
	conn := acp.NewClientSideConnection(client, stdin, stdout)
	closeProcess := func() error {
		_ = stdin.Close()
		if cmd.Process != nil {
			_ = cmd.Process.Kill()
		}
		return cmd.Wait()
	}
	defer closeProcess()

	if _, err := conn.Initialize(ctx, acp.InitializeRequest{
		ProtocolVersion:    acp.ProtocolVersionNumber,
		ClientCapabilities: acp.ClientCapabilities{Terminal: len(c.AllowCommands) > 0},
	}); err != nil {
		return Result{}, fmt.Errorf("codex ACP initialize: %w", err)
	}
	sessionID := acp.SessionId(c.SessionID)
	if c.SessionID == "" {
		session, err := conn.NewSession(ctx, acp.NewSessionRequest{Cwd: c.WorkingDir, McpServers: c.MCPServers})
		if err != nil {
			return Result{}, fmt.Errorf("codex ACP new session: %w", err)
		}
		sessionID = session.SessionId
	} else if _, err := conn.ResumeSession(ctx, acp.ResumeSessionRequest{SessionId: sessionID, Cwd: c.WorkingDir, McpServers: c.MCPServers}); err != nil {
		// A persisted session can outlive the adapter/backend that created it.
		// Resume is attempted first for continuity; if the agent rejects the
		// session, create a fresh session before sending the prompt. This keeps a
		// restart from permanently wedging an ARTEX task while never replaying the
		// prompt after a successful resume.
		session, newErr := conn.NewSession(ctx, acp.NewSessionRequest{Cwd: c.WorkingDir, McpServers: c.MCPServers})
		if newErr != nil {
			return Result{}, fmt.Errorf("codex ACP resume session %s: %w (fresh session: %v)", c.SessionID, err, newErr)
		}
		sessionID = session.SessionId
	}
	promptResult, err := conn.Prompt(ctx, acp.PromptRequest{SessionId: sessionID, Prompt: []acp.ContentBlock{acp.TextBlock(prompt)}})
	if err != nil {
		return Result{}, fmt.Errorf("codex ACP prompt: %w", err)
	}
	client.closeUpdates()

	var text string
	var usage *acp.Usage
	var toolUses []string
	var toolResults []string
	for update := range client.updates {
		if update.Update.AgentMessageChunk != nil && update.Update.AgentMessageChunk.Content.Text != nil {
			text += update.Update.AgentMessageChunk.Content.Text.Text
		}
		if update.Update.ToolCall != nil {
			if encoded, marshalErr := json.Marshal(update.Update.ToolCall); marshalErr == nil {
				toolUses = append(toolUses, string(encoded))
			}
		}
		if update.Update.ToolCallUpdate != nil {
			if encoded, marshalErr := json.Marshal(update.Update.ToolCallUpdate); marshalErr == nil {
				toolResults = append(toolResults, string(encoded))
			}
		}
	}
	return Result{SessionID: string(sessionID), Text: text, StopReason: string(promptResult.StopReason), Usage: usage, ToolUses: toolUses, ToolResults: toolResults}, nil
}

type client struct {
	updates       chan acp.SessionNotification
	workingDir    string
	allowCommands []string
	terminals     map[acp.TerminalId]*terminal
	mu            sync.Mutex
	closed        bool
}

type terminal struct {
	cmd      *exec.Cmd
	output   bytes.Buffer
	exitCode *int64
	done     chan struct{}
	mu       sync.Mutex
}

var _ acp.Client = (*client)(nil)

func (c *client) SessionUpdate(_ context.Context, p acp.SessionNotification) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	if !c.closed {
		c.updates <- p
	}
	return nil
}

func (c *client) closeUpdates() {
	c.mu.Lock()
	defer c.mu.Unlock()
	if !c.closed {
		c.closed = true
		close(c.updates)
	}
}
func (c *client) ReadTextFile(context.Context, acp.ReadTextFileRequest) (acp.ReadTextFileResponse, error) {
	return acp.ReadTextFileResponse{}, os.ErrPermission
}
func (c *client) WriteTextFile(context.Context, acp.WriteTextFileRequest) (acp.WriteTextFileResponse, error) {
	return acp.WriteTextFileResponse{}, os.ErrPermission
}
func (c *client) RequestPermission(context.Context, acp.RequestPermissionRequest) (acp.RequestPermissionResponse, error) {
	return acp.RequestPermissionResponse{Outcome: acp.NewRequestPermissionOutcomeCancelled()}, nil
}
func (c *client) CompleteElicitation(context.Context, acp.CompleteElicitationNotification) error {
	return acp.NewMethodNotFound(acp.ClientMethodElicitationComplete)
}
func (c *client) CreateElicitation(context.Context, acp.CreateElicitationRequest) (acp.CreateElicitationResponse, error) {
	return acp.CreateElicitationResponse{}, acp.NewMethodNotFound(acp.ClientMethodElicitationCreate)
}
func (c *client) CreateTerminal(_ context.Context, req acp.CreateTerminalRequest) (acp.CreateTerminalResponse, error) {
	name := filepath.Base(req.Command)
	allowed := false
	for _, candidate := range c.allowCommands {
		if name == candidate {
			allowed = true
			break
		}
	}
	if !allowed || name == "." || name == ".." || strings.Contains(req.Command, "/") {
		return acp.CreateTerminalResponse{}, fmt.Errorf("command %q is not allowed by the ARTEX synthetic tool policy", req.Command)
	}
	cwd := c.workingDir
	if req.Cwd != nil && *req.Cwd != "" {
		cwd = *req.Cwd
	}
	root, err := filepath.Abs(c.workingDir)
	if err != nil {
		return acp.CreateTerminalResponse{}, err
	}
	absCwd, err := filepath.Abs(cwd)
	if err != nil {
		return acp.CreateTerminalResponse{}, err
	}
	rel, err := filepath.Rel(root, absCwd)
	if err != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
		return acp.CreateTerminalResponse{}, fmt.Errorf("terminal cwd is outside the ARTEX working directory")
	}
	cmd := exec.Command(name, req.Args...)
	cmd.Dir = absCwd
	cmd.Env = []string{"PATH=/usr/bin:/bin"}
	term := &terminal{cmd: cmd, done: make(chan struct{})}
	cmd.Stdout = &term.output
	cmd.Stderr = &term.output
	if err := cmd.Start(); err != nil {
		return acp.CreateTerminalResponse{}, err
	}
	id := acp.TerminalId(fmt.Sprintf("artex-terminal-%d", cmd.Process.Pid))
	c.mu.Lock()
	c.terminals[id] = term
	c.mu.Unlock()
	go func() {
		err := cmd.Wait()
		term.mu.Lock()
		code := int64(0)
		if err != nil {
			if exitErr, ok := err.(*exec.ExitError); ok {
				code = int64(exitErr.ExitCode())
			} else {
				code = -1
			}
		}
		term.exitCode = &code
		term.mu.Unlock()
		close(term.done)
	}()
	return acp.CreateTerminalResponse{TerminalId: id}, nil
}
func (c *client) KillTerminal(_ context.Context, req acp.KillTerminalRequest) (acp.KillTerminalResponse, error) {
	c.mu.Lock()
	term := c.terminals[req.TerminalId]
	c.mu.Unlock()
	if term == nil {
		return acp.KillTerminalResponse{}, os.ErrNotExist
	}
	if term.cmd.Process != nil {
		_ = term.cmd.Process.Kill()
	}
	return acp.KillTerminalResponse{}, nil
}
func (c *client) TerminalOutput(_ context.Context, req acp.TerminalOutputRequest) (acp.TerminalOutputResponse, error) {
	c.mu.Lock()
	term := c.terminals[req.TerminalId]
	c.mu.Unlock()
	if term == nil {
		return acp.TerminalOutputResponse{}, os.ErrNotExist
	}
	term.mu.Lock()
	defer term.mu.Unlock()
	resp := acp.TerminalOutputResponse{Output: term.output.String()}
	if term.exitCode != nil {
		resp.ExitStatus = &acp.TerminalExitStatus{ExitCode: term.exitCode}
	}
	return resp, nil
}
func (c *client) ReleaseTerminal(_ context.Context, req acp.ReleaseTerminalRequest) (acp.ReleaseTerminalResponse, error) {
	c.mu.Lock()
	delete(c.terminals, req.TerminalId)
	c.mu.Unlock()
	return acp.ReleaseTerminalResponse{}, nil
}
func (c *client) WaitForTerminalExit(_ context.Context, req acp.WaitForTerminalExitRequest) (acp.WaitForTerminalExitResponse, error) {
	c.mu.Lock()
	term := c.terminals[req.TerminalId]
	c.mu.Unlock()
	if term == nil {
		return acp.WaitForTerminalExitResponse{}, os.ErrNotExist
	}
	<-term.done
	term.mu.Lock()
	defer term.mu.Unlock()
	return acp.WaitForTerminalExitResponse{ExitCode: term.exitCode}, nil
}
