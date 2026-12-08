// Package codexacp is the deliberately narrow ARTEX client for the maintained
// Baldaworks Codex ACP adapter. The adapter owns ACP/App Server translation and
// Codex session management; this package only owns process supervision and
// extraction of the structured ACP result.
package codexacp

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"sync"

	acp "github.com/coder/acp-go-sdk"
)

type Result struct {
	SessionID  string
	Text       string
	StopReason string
	Usage      *acp.Usage
}

type Client struct {
	Command    []string
	WorkingDir string
	Stderr     io.Writer
	SessionID  string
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

	client := &client{updates: make(chan acp.SessionNotification, 256)}
	conn := acp.NewClientSideConnection(client, stdin, stdout)
	closeProcess := func() error {
		_ = stdin.Close()
		if cmd.Process != nil {
			_ = cmd.Process.Kill()
		}
		return cmd.Wait()
	}
	defer closeProcess()

	if _, err := conn.Initialize(ctx, acp.InitializeRequest{ProtocolVersion: acp.ProtocolVersionNumber}); err != nil {
		return Result{}, fmt.Errorf("codex ACP initialize: %w", err)
	}
	sessionID := acp.SessionId(c.SessionID)
	if c.SessionID == "" {
		session, err := conn.NewSession(ctx, acp.NewSessionRequest{Cwd: c.WorkingDir, McpServers: []acp.McpServer{}})
		if err != nil {
			return Result{}, fmt.Errorf("codex ACP new session: %w", err)
		}
		sessionID = session.SessionId
	} else if _, err := conn.ResumeSession(ctx, acp.ResumeSessionRequest{SessionId: sessionID, Cwd: c.WorkingDir, McpServers: []acp.McpServer{}}); err != nil {
		// A persisted session can outlive the adapter/backend that created it.
		// Resume is attempted first for continuity; if the agent rejects the
		// session, create a fresh session before sending the prompt. This keeps a
		// restart from permanently wedging an ARTEX task while never replaying the
		// prompt after a successful resume.
		session, newErr := conn.NewSession(ctx, acp.NewSessionRequest{Cwd: c.WorkingDir, McpServers: []acp.McpServer{}})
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
	for update := range client.updates {
		if update.Update.AgentMessageChunk != nil && update.Update.AgentMessageChunk.Content.Text != nil {
			text += update.Update.AgentMessageChunk.Content.Text.Text
		}
	}
	return Result{SessionID: string(sessionID), Text: text, StopReason: string(promptResult.StopReason), Usage: usage}, nil
}

type client struct {
	updates chan acp.SessionNotification
	mu      sync.Mutex
	closed  bool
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
func (c *client) CreateTerminal(context.Context, acp.CreateTerminalRequest) (acp.CreateTerminalResponse, error) {
	return acp.CreateTerminalResponse{}, os.ErrPermission
}
func (c *client) KillTerminal(context.Context, acp.KillTerminalRequest) (acp.KillTerminalResponse, error) {
	return acp.KillTerminalResponse{}, os.ErrPermission
}
func (c *client) TerminalOutput(context.Context, acp.TerminalOutputRequest) (acp.TerminalOutputResponse, error) {
	return acp.TerminalOutputResponse{}, os.ErrPermission
}
func (c *client) ReleaseTerminal(context.Context, acp.ReleaseTerminalRequest) (acp.ReleaseTerminalResponse, error) {
	return acp.ReleaseTerminalResponse{}, os.ErrPermission
}
func (c *client) WaitForTerminalExit(context.Context, acp.WaitForTerminalExitRequest) (acp.WaitForTerminalExitResponse, error) {
	return acp.WaitForTerminalExitResponse{}, os.ErrPermission
}
