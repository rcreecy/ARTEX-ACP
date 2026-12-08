package server

import (
	"context"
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
