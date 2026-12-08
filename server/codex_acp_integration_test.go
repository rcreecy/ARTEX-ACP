package server

import (
	"context"
	"encoding/json"
	"os"
	"strings"
	"testing"
	"time"
)

func TestCodexACPSyntheticTaskPersistsResult(t *testing.T) {
	if os.Getenv("ARTEX_RUN_CODEX_ACP") != "1" || os.Getenv("ARTEX_PG_DSN") == "" {
		t.Skip("set ARTEX_RUN_CODEX_ACP=1 and ARTEX_PG_DSN for the local authenticated ARTEX integration")
	}
	m, err := NewManager(t.TempDir(), "")
	if err != nil {
		t.Fatal(err)
	}
	defer m.Close()
	task, err := m.CreateTask("local ACP vertical slice", "return a fixed local confirmation", nil, 0, 0)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { m.pg.DeleteTask(mustTaskID(t, task.ID)) })

	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Minute)
	defer cancel()
	_, err = NewEngine(m).ExecuteCodexACP(ctx, task, "Reply with exactly: ARTEX PERSISTED ACP RESULT. Do not call tools and do not modify files.", t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	items, _, err := task.Store.ActivityList(nil, 0, 100)
	if err != nil {
		t.Fatal(err)
	}
	for _, item := range items {
		if item.Worker != "codex-acp" || item.Kind != "result" {
			continue
		}
		detail, detailErr := task.Store.ActivityDetail(item.ID)
		if detailErr != nil {
			t.Fatal(detailErr)
		}
		if strings.Contains(detail, "ARTEX PERSISTED ACP RESULT") {
			return
		}
	}
	t.Fatalf("persisted ACP result not found in %d activity records", len(items))
}

func TestCodexACPSequentialDispatchResumesPersistedSession(t *testing.T) {
	if os.Getenv("ARTEX_RUN_CODEX_ACP") != "1" || os.Getenv("ARTEX_PG_DSN") == "" {
		t.Skip("set ARTEX_RUN_CODEX_ACP=1 and ARTEX_PG_DSN for the local authenticated ARTEX integration")
	}
	m, err := NewManager(t.TempDir(), "")
	if err != nil {
		t.Fatal(err)
	}
	defer m.Close()
	task, err := m.CreateTask("local ACP sequential dispatch", "preserve a local session marker", nil, 0, 0)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { m.pg.DeleteTask(mustTaskID(t, task.ID)) })

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Minute)
	defer cancel()
	workdir := t.TempDir()
	if _, err := NewEngine(m).ExecuteCodexACP(ctx, task, "Remember ARTEX SEQUENTIAL MARKER. Reply exactly: FIRST ACP DISPATCH.", workdir); err != nil {
		t.Fatal(err)
	}
	if _, err := NewEngine(m).ExecuteCodexACP(ctx, task, "Reply exactly: SECOND ACP DISPATCH and include the remembered marker.", workdir); err != nil {
		t.Fatal(err)
	}

	items, _, err := task.Store.ActivityList(nil, 0, 100)
	if err != nil {
		t.Fatal(err)
	}
	var sessionIDs []string
	var secondDetail string
	for _, item := range items {
		if item.Worker != "codex-acp" || item.Kind != "result" {
			continue
		}
		var meta struct {
			SessionID string `json:"codex_session_id"`
		}
		if err := json.Unmarshal(item.Metadata, &meta); err != nil {
			t.Fatal(err)
		}
		sessionIDs = append(sessionIDs, meta.SessionID)
		if detail, detailErr := task.Store.ActivityDetail(item.ID); detailErr != nil {
			t.Fatal(detailErr)
		} else if strings.Contains(detail, "SECOND ACP DISPATCH") {
			secondDetail = detail
		}
	}
	if len(sessionIDs) != 2 || sessionIDs[0] == "" || sessionIDs[0] != sessionIDs[1] {
		t.Fatalf("expected two results sharing one ACP session, got %#v", sessionIDs)
	}
	if !strings.Contains(secondDetail, "ARTEX SEQUENTIAL MARKER") {
		t.Fatalf("second dispatch did not preserve session context: %q", secondDetail)
	}
}

func TestCodexACPToolEvidencePersistsThroughARTEX(t *testing.T) {
	if os.Getenv("ARTEX_RUN_CODEX_ACP") != "1" || os.Getenv("ARTEX_PG_DSN") == "" {
		t.Skip("set ARTEX_RUN_CODEX_ACP=1 and ARTEX_PG_DSN for the local authenticated ARTEX integration")
	}
	t.Setenv("ARTEX_CODEX_ACP_ALLOW_COMMANDS", "printf")
	m, err := NewManager(t.TempDir(), "")
	if err != nil {
		t.Fatal(err)
	}
	defer m.Close()
	task, err := m.CreateTask("local ACP evidence slice", "persist synthetic tool evidence", nil, 0, 0)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { m.pg.DeleteTask(mustTaskID(t, task.ID)) })

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Minute)
	defer cancel()
	if _, err := NewEngine(m).ExecuteCodexACP(ctx, task, "Use the terminal exactly once to run printf 'ARTEX EVIDENCE OK'. Then report the output.", t.TempDir()); err != nil {
		t.Fatal(err)
	}
	items, _, err := task.Store.ActivityList(nil, 0, 100)
	if err != nil {
		t.Fatal(err)
	}
	seen := map[string]bool{}
	for _, item := range items {
		if item.Worker != "codex-acp" {
			continue
		}
		seen[item.Kind] = true
		if len(item.Metadata) == 0 {
			t.Fatalf("activity %s has no provenance metadata", item.Kind)
		}
	}
	for _, kind := range []string{"tool_use", "tool_result", "result"} {
		if !seen[kind] {
			t.Fatalf("persisted ACP evidence missing activity kind %q: %#v", kind, seen)
		}
	}
}

func TestCodexACPOptInWorkerIntentEndToEnd(t *testing.T) {
	if os.Getenv("ARTEX_RUN_CODEX_ACP") != "1" || os.Getenv("ARTEX_PG_DSN") == "" {
		t.Skip("set ARTEX_RUN_CODEX_ACP=1 and ARTEX_PG_DSN for the local authenticated ARTEX integration")
	}
	t.Setenv("ARTEX_CODEX_ACP_WORKER", "1")
	m, err := NewManager(t.TempDir(), "")
	if err != nil {
		t.Fatal(err)
	}
	defer m.Close()
	task, err := m.CreateTask("local ACP worker route", "complete one synthetic intent", nil, 0, 0)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { m.pg.DeleteTask(mustTaskID(t, task.ID)) })
	intentID, err := task.Store.AddIntent(map[string]any{
		"text": "Reply exactly: ARTEX OPT-IN WORKER OK. This is a local non-destructive synthetic intent.",
	}, 1, nil, "test")
	if err != nil {
		t.Fatal(err)
	}

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Minute)
	defer cancel()
	if !NewEngine(m).runWorkerStep(ctx, task, "codex-acp-test-worker", nil) {
		t.Fatal("worker step did not claim the synthetic intent")
	}
	intent, err := task.Store.GetNode(intentID)
	if err != nil {
		t.Fatal(err)
	}
	if intent == nil || intent.State != "done" {
		t.Fatalf("ACP worker intent did not complete: %#v", intent)
	}
	items, _, err := task.Store.ActivityList(nil, 0, 100)
	if err != nil {
		t.Fatal(err)
	}
	for _, item := range items {
		if item.Worker == "codex-acp" && item.Kind == "result" {
			return
		}
	}
	t.Fatal("ACP worker result activity was not persisted")
}
