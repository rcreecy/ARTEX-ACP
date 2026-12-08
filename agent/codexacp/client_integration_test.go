package codexacp

import (
	"context"
	"os"
	"strings"
	"testing"
	"time"

	acp "github.com/coder/acp-go-sdk"
)

func TestSubscriptionBackedCodexACP(t *testing.T) {
	if os.Getenv("ARTEX_RUN_CODEX_ACP") != "1" {
		t.Skip("set ARTEX_RUN_CODEX_ACP=1 for the local authenticated Codex integration")
	}
	workdir := t.TempDir()
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Minute)
	defer cancel()
	result, err := (Client{
		Command:    []string{"/home/ryanc/.local/bin/codex-acp", "--sandbox=read-only"},
		WorkingDir: workdir,
	}).Execute(ctx, "Reply with exactly: ARTEX ACP VERTICAL SLICE OK. Do not call tools and do not modify files.")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(result.Text, "ARTEX ACP VERTICAL SLICE OK") {
		t.Fatalf("unexpected structured ACP result: %q", result.Text)
	}
	if result.SessionID == "" {
		t.Fatal("ACP result did not include a session id")
	}
	if result.StopReason == "" {
		t.Fatal("ACP result did not include a stop reason")
	}
}

func TestSubscriptionBackedCodexACPResumesSession(t *testing.T) {
	if os.Getenv("ARTEX_RUN_CODEX_ACP") != "1" {
		t.Skip("set ARTEX_RUN_CODEX_ACP=1 for the local authenticated Codex integration")
	}
	workdir := t.TempDir()
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Minute)
	defer cancel()
	first, err := (Client{Command: []string{"/home/ryanc/.local/bin/codex-acp", "--sandbox=read-only"}, WorkingDir: workdir}).Execute(ctx, "Remember the token ARTEX SESSION CONTINUATION. Reply exactly: SESSION ONE OK.")
	if err != nil {
		t.Fatal(err)
	}
	second, err := (Client{Command: []string{"/home/ryanc/.local/bin/codex-acp", "--sandbox=read-only"}, WorkingDir: workdir, SessionID: first.SessionID}).Execute(ctx, "Reply exactly: SESSION TWO OK, followed by the remembered token.")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(second.Text, "SESSION TWO OK") || !strings.Contains(second.Text, "ARTEX SESSION CONTINUATION") {
		t.Fatalf("session resume did not preserve context: %q", second.Text)
	}
}

func TestSubscriptionBackedCodexACPCancellation(t *testing.T) {
	if os.Getenv("ARTEX_RUN_CODEX_ACP") != "1" {
		t.Skip("set ARTEX_RUN_CODEX_ACP=1 for the local authenticated Codex integration")
	}
	ctx, cancel := context.WithCancel(context.Background())
	resultCh := make(chan error, 1)
	go func() {
		_, err := (Client{
			Command:    []string{"/home/ryanc/.local/bin/codex-acp", "--sandbox=read-only"},
			WorkingDir: t.TempDir(),
		}).Execute(ctx, "Work for a while and do not answer until you are explicitly cancelled. Do not call tools.")
		resultCh <- err
	}()
	time.Sleep(750 * time.Millisecond)
	cancel()
	select {
	case err := <-resultCh:
		if err == nil {
			t.Fatal("cancellation unexpectedly completed successfully")
		}
	case <-time.After(15 * time.Second):
		t.Fatal("cancelled ACP execution did not terminate")
	}
}

func TestSubscriptionBackedCodexACPRecoversStaleSession(t *testing.T) {
	if os.Getenv("ARTEX_RUN_CODEX_ACP") != "1" {
		t.Skip("set ARTEX_RUN_CODEX_ACP=1 for the local authenticated Codex integration")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Minute)
	defer cancel()
	result, err := (Client{
		Command:    []string{"/home/ryanc/.local/bin/codex-acp", "--sandbox=read-only"},
		WorkingDir: t.TempDir(),
		SessionID:  "00000000-0000-0000-0000-000000000000",
	}).Execute(ctx, "Reply exactly: STALE SESSION RECOVERED.")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(result.Text, "STALE SESSION RECOVERED") || result.SessionID == "00000000-0000-0000-0000-000000000000" {
		t.Fatalf("stale session did not recover: session=%q text=%q", result.SessionID, result.Text)
	}
}

func TestSubscriptionBackedCodexACPAllowsOnlySyntheticCommand(t *testing.T) {
	if os.Getenv("ARTEX_RUN_CODEX_ACP") != "1" {
		t.Skip("set ARTEX_RUN_CODEX_ACP=1 for the local authenticated Codex integration")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Minute)
	defer cancel()
	workdir := t.TempDir()
	result, err := (Client{
		Command:       []string{"/home/ryanc/.local/bin/codex-acp", "--sandbox=read-only"},
		WorkingDir:    workdir,
		AllowCommands: []string{"printf"},
	}).Execute(ctx, "Use the terminal exactly once to run printf 'ARTEX SYNTHETIC TOOL OK'. Then reply with the command output.")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(result.Text, "ARTEX SYNTHETIC TOOL OK") {
		t.Fatalf("synthetic terminal output was not returned: %q", result.Text)
	}
	if len(result.ToolUses) == 0 || len(result.ToolResults) == 0 {
		t.Fatalf("ACP tool evidence was not captured: uses=%d results=%d", len(result.ToolUses), len(result.ToolResults))
	}
}

func TestSyntheticToolPolicyRejectsUnapprovedCommand(t *testing.T) {
	c := &client{workingDir: t.TempDir(), allowCommands: []string{"printf"}, terminals: map[acp.TerminalId]*terminal{}}
	if _, err := c.CreateTerminal(context.Background(), acp.CreateTerminalRequest{Command: "sh", Args: []string{"-c", "echo forbidden"}}); err == nil {
		t.Fatal("unapproved terminal command was accepted")
	}
}
