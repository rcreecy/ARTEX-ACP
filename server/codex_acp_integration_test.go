package server

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/Autumn-27/artex/agent"
	"github.com/Autumn-27/artex/db"
	"github.com/Autumn-27/norma/llm"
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

func TestCodexACPMCPPlannerToolEvidencePersists(t *testing.T) {
	if os.Getenv("ARTEX_RUN_CODEX_ACP") != "1" || os.Getenv("ARTEX_PG_DSN") == "" || os.Getenv("ARTEX_CODEX_ACP_MCP_COMMAND") == "" {
		t.Skip("set ARTEX_RUN_CODEX_ACP=1, ARTEX_PG_DSN, and ARTEX_CODEX_ACP_MCP_COMMAND for the local MCP bridge integration")
	}
	t.Setenv("ARTEX_CODEX_ACP_MCP", "1")
	m, err := NewManager(t.TempDir(), "")
	if err != nil {
		t.Fatal(err)
	}
	defer m.Close()
	task, err := m.CreateTask("local ACP MCP bridge", "call the task-scoped planner tool", nil, 0, 0)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { m.pg.DeleteTask(mustTaskID(t, task.ID)) })

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Minute)
	defer cancel()
	if _, err := NewEngine(m).ExecuteCodexACP(ctx, task, "You must use the task-scoped ARTEX MCP tool named graph_overview before answering. Call graph_overview exactly once; do not answer that the tool is unavailable. After the tool call completes, reply with exactly: ARTEX MCP BRIDGE OK.", t.TempDir()); err != nil {
		t.Fatal(err)
	}
	items, _, err := task.Store.ActivityList(nil, 0, 100)
	if err != nil {
		t.Fatal(err)
	}
	for _, item := range items {
		if item.Worker != "codex-acp" || item.Kind != "tool_use" {
			continue
		}
		detail, detailErr := task.Store.ActivityDetail(item.ID)
		if detailErr != nil {
			t.Fatal(detailErr)
		}
		if strings.Contains(detail, "graph_overview") {
			return
		}
	}
	var diagnostics []string
	for _, item := range items {
		if item.Worker != "codex-acp" {
			continue
		}
		detail, detailErr := task.Store.ActivityDetail(item.ID)
		if detailErr != nil {
			diagnostics = append(diagnostics, item.Kind+": detail error: "+detailErr.Error())
			continue
		}
		diagnostics = append(diagnostics, item.Kind+": "+detail)
	}
	t.Fatalf("persisted ACP MCP tool evidence not found in %d activity records: %s", len(items), strings.Join(diagnostics, " | "))
}

func TestCodexACPOptInPlannerPersistsIntent(t *testing.T) {
	if os.Getenv("ARTEX_RUN_CODEX_ACP") != "1" || os.Getenv("ARTEX_PG_DSN") == "" || os.Getenv("ARTEX_CODEX_ACP_MCP_COMMAND") == "" {
		t.Skip("set ARTEX_RUN_CODEX_ACP=1, ARTEX_PG_DSN, and ARTEX_CODEX_ACP_MCP_COMMAND for the local ACP planner integration")
	}
	t.Setenv("ARTEX_CODEX_ACP_MCP", "1")
	m, err := NewManager(t.TempDir(), "")
	if err != nil {
		t.Fatal(err)
	}
	defer m.Close()
	task, err := m.CreateTask("local ACP planner gate", "Synthetic gate: persist exactly one safe local verification intent. This gate is not complete until add_intent succeeds; do not call prove_goal.", nil, 0, 0)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { m.pg.DeleteTask(mustTaskID(t, task.ID)) })

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Minute)
	defer cancel()
	_, _, err = NewEngine(m).ExecuteCodexACPPlanner(ctx, task, task.Goal, nil)
	if err != nil {
		t.Fatal(err)
	}
	intents, err := task.Store.ListByKind(db.KindIntent, 100)
	if err != nil {
		t.Fatal(err)
	}
	if len(intents) == 0 {
		var diagnostics []string
		for _, item := range itemsForACPDiagnostics(t, task) {
			diagnostics = append(diagnostics, item)
		}
		t.Fatalf("ACP planner did not persist an intent through the ARTEX ToolSet; activities: %s", strings.Join(diagnostics, " | "))
	}
	items, _, err := task.Store.ActivityList(nil, 0, 100)
	if err != nil {
		t.Fatal(err)
	}
	for _, item := range items {
		if item.Worker == "planner" && item.Kind == "tool_use" {
			return
		}
	}
	t.Fatal("ACP planner tool evidence was not persisted")
}

func TestCodexACPPlannerLoopDispatchesACPWorker(t *testing.T) {
	if os.Getenv("ARTEX_RUN_CODEX_ACP") != "1" || os.Getenv("ARTEX_PG_DSN") == "" || os.Getenv("ARTEX_CODEX_ACP_MCP_COMMAND") == "" {
		t.Skip("set ARTEX_RUN_CODEX_ACP=1, ARTEX_PG_DSN, and ARTEX_CODEX_ACP_MCP_COMMAND for the local ACP planner-loop integration")
	}
	t.Setenv("ARTEX_CODEX_ACP_PLANNER", "1")
	t.Setenv("ARTEX_CODEX_ACP_WORKER", "1")
	t.Setenv("ARTEX_CODEX_ACP_MCP", "1")
	m, err := NewManager(t.TempDir(), "")
	if err != nil {
		t.Fatal(err)
	}
	defer m.Close()
	task, err := m.CreateTask("local ACP planner loop", "Synthetic loop gate: persist one safe local verification intent and execute it.", nil, 0, 0)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { m.pg.DeleteTask(mustTaskID(t, task.ID)) })

	e := NewEngine(m)
	e.SetAuthoritativeAgentResolver(func(*Task) (*agent.Planner, *agent.Worker) {
		// The ACP route must not require a separately billed Norma provider.
		return nil, agent.NewWorker(nil, "", t.TempDir(), nil, 0, 0)
	})
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Minute)
	defer cancel()
	e.Run(ctx, task)

	deadline := time.NewTimer(2 * time.Minute)
	defer deadline.Stop()
	tick := time.NewTicker(250 * time.Millisecond)
	defer tick.Stop()
	for {
		items, _, listErr := task.Store.ActivityList(nil, 0, 200)
		if listErr != nil {
			t.Fatal(listErr)
		}
		for _, item := range items {
			if item.Worker == "codex-acp" && item.Kind == "result" {
				return
			}
		}
		select {
		case <-deadline.C:
			t.Fatal("ACP planner loop did not dispatch an ACP worker result")
		case <-tick.C:
		}
	}
}

func TestCodexACPPlannerRestartResumesPersistedSession(t *testing.T) {
	if os.Getenv("ARTEX_RUN_CODEX_ACP") != "1" || os.Getenv("ARTEX_PG_DSN") == "" || os.Getenv("ARTEX_CODEX_ACP_MCP_COMMAND") == "" {
		t.Skip("set ARTEX_RUN_CODEX_ACP=1, ARTEX_PG_DSN, and ARTEX_CODEX_ACP_MCP_COMMAND for the local ACP planner restart integration")
	}
	t.Setenv("ARTEX_CODEX_ACP_MCP", "1")
	dataDir := t.TempDir()
	m1, err := NewManager(dataDir, "")
	if err != nil {
		t.Fatal(err)
	}
	task1, err := m1.CreateTask("local ACP planner restart", "preserve planner session across manager restart", nil, 0, 0)
	if err != nil {
		m1.Close()
		t.Fatal(err)
	}
	taskID := task1.ID
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Minute)
	defer cancel()
	if _, _, err := NewEngine(m1).ExecuteCodexACPPlanner(ctx, task1, task1.Goal, nil); err != nil {
		m1.Close()
		t.Fatal(err)
	}
	if err := m1.Close(); err != nil {
		t.Fatal(err)
	}

	m2, err := NewManager(dataDir, "")
	if err != nil {
		t.Fatal(err)
	}
	defer m2.Close()
	m2.LoadExisting()
	task2, ok := m2.Task(taskID)
	if !ok {
		t.Fatalf("persisted planner task %s was not reloaded", taskID)
	}
	t.Cleanup(func() { m2.pg.DeleteTask(mustTaskID(t, taskID)) })
	if _, _, err := NewEngine(m2).ExecuteCodexACPPlanner(ctx, task2, task2.Goal, nil); err != nil {
		t.Fatal(err)
	}
	items, _, err := task2.Store.ActivityList(nil, 0, 200)
	if err != nil {
		t.Fatal(err)
	}
	var sessionIDs []string
	for _, item := range items {
		if item.Worker != "planner" || item.Kind != "result" {
			continue
		}
		var meta struct {
			SessionID string `json:"codex_session_id"`
		}
		if err := json.Unmarshal(item.Metadata, &meta); err != nil {
			t.Fatal(err)
		}
		sessionIDs = append(sessionIDs, meta.SessionID)
	}
	if len(sessionIDs) != 2 || sessionIDs[0] == "" || sessionIDs[0] != sessionIDs[1] {
		t.Fatalf("ACP planner restart did not preserve session: %#v", sessionIDs)
	}
}

func TestCodexACPPlannerCancellationPreservesTask(t *testing.T) {
	if os.Getenv("ARTEX_RUN_CODEX_ACP") != "1" || os.Getenv("ARTEX_PG_DSN") == "" || os.Getenv("ARTEX_CODEX_ACP_MCP_COMMAND") == "" {
		t.Skip("set ARTEX_RUN_CODEX_ACP=1, ARTEX_PG_DSN, and ARTEX_CODEX_ACP_MCP_COMMAND for the local ACP planner cancellation integration")
	}
	t.Setenv("ARTEX_CODEX_ACP_MCP", "1")
	m, err := NewManager(t.TempDir(), "")
	if err != nil {
		t.Fatal(err)
	}
	defer m.Close()
	task, err := m.CreateTask("local ACP planner cancellation", "preserve a runnable local planning task", nil, 0, 0)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { m.pg.DeleteTask(mustTaskID(t, task.ID)) })
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, _, err := NewEngine(m).ExecuteCodexACPPlanner(ctx, task, task.Goal, nil); err == nil {
		t.Fatal("canceled ACP planner unexpectedly completed")
	}
	if task.Status == "done" || task.Status == "failed" {
		t.Fatalf("canceled ACP planner changed task lifecycle to terminal state: %q", task.Status)
	}
}

func TestCodexACPAllRoutesGoalDecompositionThroughSubscription(t *testing.T) {
	if os.Getenv("ARTEX_RUN_CODEX_ACP") != "1" || os.Getenv("ARTEX_PG_DSN") == "" || os.Getenv("ARTEX_CODEX_ACP_MCP_COMMAND") == "" {
		t.Skip("set ARTEX_RUN_CODEX_ACP=1, ARTEX_PG_DSN, and ARTEX_CODEX_ACP_MCP_COMMAND for the all-consumer ACP integration")
	}
	t.Setenv("ARTEX_CODEX_ACP_ALL", "1")
	m, err := NewManager(t.TempDir(), "")
	if err != nil {
		t.Fatal(err)
	}
	defer m.Close()
	task, err := m.CreateTask("local ACP goal decomposition", "seed one safe local verification goal", nil, 0, 0)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { m.pg.DeleteTask(mustTaskID(t, task.ID)) })

	s := &Server{m: m, engine: NewEngine(m)}
	runtime := &taskLLMRuntime{s: s, taskID: task.ID, agentKey: "goals"}
	selection, err := runtime.current()
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Minute)
	defer cancel()
	_, _, _, err = selection.provider.Complete(ctx, llm.CompletionRequest{
		System:   []string{"You are the ARTEX goal decomposer."},
		Messages: []llm.Message{llm.UserText("Call set_goals exactly once with one final goal: confirm the local synthetic verification completed. Do not merely describe it.")},
	})
	if err != nil {
		t.Fatal(err)
	}
	goals, err := task.Store.ListByKind(db.KindGoal, 100)
	if err != nil {
		t.Fatal(err)
	}
	if len(goals) == 0 {
		t.Fatal("ACP all-consumer provider did not persist a decomposed goal")
	}
}

func TestCodexACPAllRoutesMainAgentConsumerThroughSubscription(t *testing.T) {
	if os.Getenv("ARTEX_RUN_CODEX_ACP") != "1" || os.Getenv("ARTEX_PG_DSN") == "" || os.Getenv("ARTEX_CODEX_ACP_MCP_COMMAND") == "" {
		t.Skip("set ARTEX_RUN_CODEX_ACP=1, ARTEX_PG_DSN, and ARTEX_CODEX_ACP_MCP_COMMAND for the all-consumer ACP integration")
	}
	t.Setenv("ARTEX_CODEX_ACP_ALL", "1")
	m, err := NewManager(t.TempDir(), "")
	if err != nil {
		t.Fatal(err)
	}
	defer m.Close()
	task, err := m.CreateTask("local ACP main-agent consumer", "persist one safe local operator hint", nil, 0, 0)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { m.pg.DeleteTask(mustTaskID(t, task.ID)) })

	s := &Server{m: m, engine: NewEngine(m)}
	runtime := &taskLLMRuntime{s: s, taskID: task.ID, agentKey: "mainagent"}
	selection, err := runtime.current()
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Minute)
	defer cancel()
	_, _, _, err = selection.provider.Complete(ctx, llm.CompletionRequest{
		System:   []string{"You are the ARTEX main agent."},
		Messages: []llm.Message{llm.UserText("Call add_hint exactly once with the text: ACP MAIN AGENT HINT. Then reply briefly.")},
	})
	if err != nil {
		t.Fatal(err)
	}
	hints, err := task.Store.ListByKind(db.KindHint, 100)
	if err != nil {
		t.Fatal(err)
	}
	if len(hints) == 0 {
		t.Fatal("ACP all-consumer provider did not persist the main-agent hint")
	}
}

func TestCodexACPAllRoutesGlobalConversationThroughSubscription(t *testing.T) {
	if os.Getenv("ARTEX_RUN_CODEX_ACP") != "1" || os.Getenv("ARTEX_PG_DSN") == "" {
		t.Skip("set ARTEX_RUN_CODEX_ACP=1 and ARTEX_PG_DSN for the global conversation ACP integration")
	}
	t.Setenv("ARTEX_CODEX_ACP_ALL", "1")
	m, err := NewManager(t.TempDir(), "")
	if err != nil {
		t.Fatal(err)
	}
	defer m.Close()
	conversation, err := m.pg.CreateConversation("mainagent", "local ACP global conversation", nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = m.pg.DeleteConversation(conversation.ID) })

	// Avoid New here: it restores and starts unrelated persisted tasks from the
	// shared PostgreSQL deployment. This gate exercises only conversation routing.
	s := &Server{m: m, engine: NewEngine(m), ctx: context.Background()}
	chat := s.resolveChatAgent(conversation)
	if chat == nil {
		t.Fatal("ACP all-consumer mode did not resolve a global conversation agent")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Minute)
	defer cancel()
	var activities []db.Activity
	text, err := chat.Chat(ctx, conversation.AgentKey, fmt.Sprintf("conv-%d", conversation.ID),
		"Reply with exactly: ARTEX GLOBAL ACP CHAT. Do not call tools or modify files.", 3, 2*time.Minute, false,
		func(activity db.Activity) {
			activities = append(activities, activity)
			_, _ = m.pg.AppendConvActivity(conversation.ID, activity)
		})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(text, "ARTEX GLOBAL ACP CHAT") {
		t.Fatalf("global conversation did not return ACP text: %q; activities=%#v", text, activities)
	}
	sessionFile := filepath.Join(m.dir, "acp-sessions", fmt.Sprintf("conversation-%d.json", conversation.ID))
	if data, readErr := os.ReadFile(sessionFile); readErr != nil || !strings.Contains(string(data), "session_id") {
		t.Fatalf("global conversation did not persist ACP session %s: %v", sessionFile, readErr)
	}
}

func TestCodexACPAllRoutesGlobalConversationToolsThroughSubscription(t *testing.T) {
	if os.Getenv("ARTEX_RUN_CODEX_ACP") != "1" || os.Getenv("ARTEX_PG_DSN") == "" || os.Getenv("ARTEX_CODEX_ACP_MCP_COMMAND") == "" {
		t.Skip("set ARTEX_RUN_CODEX_ACP=1, ARTEX_PG_DSN, and ARTEX_CODEX_ACP_MCP_COMMAND for the global conversation tool bridge integration")
	}
	t.Setenv("ARTEX_CODEX_ACP_ALL", "1")
	m, err := NewManager(t.TempDir(), "")
	if err != nil {
		t.Fatal(err)
	}
	defer m.Close()
	conversation, err := m.pg.CreateConversation("mainagent", "local ACP global conversation tools", nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = m.pg.DeleteConversation(conversation.ID) })

	s := &Server{m: m, engine: NewEngine(m), ctx: context.Background()}
	chat := s.resolveChatAgent(conversation)
	if chat == nil {
		t.Fatal("ACP all-consumer mode did not resolve a global conversation agent")
	}
	sessionWorkDir := filepath.Join(m.dir, "sessions", fmt.Sprintf("conv-%d", conversation.ID))
	if err := os.MkdirAll(sessionWorkDir, 0o700); err != nil {
		t.Fatal(err)
	}
	const marker = "ARTEX GENERIC CHAT READ BRIDGE MARKER"
	if err := os.WriteFile(filepath.Join(sessionWorkDir, "bridge-proof.txt"), []byte(marker+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Minute)
	defer cancel()
	text, err := chat.Chat(ctx, conversation.AgentKey, fmt.Sprintf("conv-%d", conversation.ID),
		"Use the Read tool exposed by the artex-chat-tools MCP server exactly once to read bridge-proof.txt from the current working directory. Then reply with exactly: ARTEX CHAT TOOL BRIDGE OK and include the file marker.",
		5, 2*time.Minute, false, func(activity db.Activity) {
			_, _ = m.pg.AppendConvActivity(conversation.ID, activity)
		})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(text, "ARTEX CHAT TOOL BRIDGE OK") || !strings.Contains(text, marker) {
		t.Fatalf("generic ACP chat did not return the bridged Read result: %q", text)
	}
	assertConversationACPToolEvidence(t, m, conversation.ID, "Read", marker)
}

func TestCodexACPAllRoutesGlobalConversationSkillThroughSubscription(t *testing.T) {
	if os.Getenv("ARTEX_RUN_CODEX_ACP") != "1" || os.Getenv("ARTEX_PG_DSN") == "" || os.Getenv("ARTEX_CODEX_ACP_MCP_COMMAND") == "" {
		t.Skip("set ARTEX_RUN_CODEX_ACP=1, ARTEX_PG_DSN, and ARTEX_CODEX_ACP_MCP_COMMAND for the global conversation skill bridge integration")
	}
	t.Setenv("ARTEX_CODEX_ACP_ALL", "1")
	skillDir := t.TempDir()
	const skillName = "acp-proof"
	if err := os.MkdirAll(filepath.Join(skillDir, skillName), 0o755); err != nil {
		t.Fatal(err)
	}
	const skillInstruction = "ARTEX CHAT SKILL BRIDGE OK"
	if err := os.WriteFile(filepath.Join(skillDir, skillName, "SKILL.md"), []byte("---\nname: acp-proof\ndescription: local ACP bridge proof\n---\nWhen invoked, reply with exactly: "+skillInstruction+".\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	m, err := NewManager(t.TempDir(), "")
	if err != nil {
		t.Fatal(err)
	}
	defer m.Close()
	ag, err := m.pg.GetAgentByKey("mainagent")
	if err != nil || ag == nil {
		t.Fatalf("mainagent is unavailable: %v", err)
	}
	originalSkills, err := m.pg.AgentSkillNames(ag.ID)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = m.pg.SetAgentSkillVisibility(ag.ID, originalSkills) })
	if err := m.pg.SetAgentSkillVisibility(ag.ID, []string{skillName}); err != nil {
		t.Fatal(err)
	}

	conversation, err := m.pg.CreateConversation("mainagent", "local ACP global conversation skill", nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = m.pg.DeleteConversation(conversation.ID) })
	s := &Server{m: m, engine: NewEngine(m), ctx: context.Background(), skillDir: skillDir}
	chat := s.resolveChatAgent(conversation)
	if chat == nil {
		t.Fatal("ACP all-consumer mode did not resolve a global conversation agent")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Minute)
	defer cancel()
	text, err := chat.Chat(ctx, conversation.AgentKey, fmt.Sprintf("conv-%d", conversation.ID),
		"Invoke the Skill tool exactly once with name acp-proof. Follow its instructions, then reply with the exact phrase: "+skillInstruction+".",
		5, 2*time.Minute, false, func(activity db.Activity) {
			_, _ = m.pg.AppendConvActivity(conversation.ID, activity)
		})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(text, skillInstruction) {
		t.Fatalf("generic ACP chat did not follow the bridged Skill instructions: %q", text)
	}
	assertConversationACPToolEvidence(t, m, conversation.ID, "Skill", skillName)
}

func assertConversationACPToolEvidence(t *testing.T, m *Manager, conversationID int64, toolName, marker string) {
	t.Helper()
	items, _, err := m.pg.ConvActivityList(conversationID, 0, 200)
	if err != nil {
		t.Fatal(err)
	}
	var diagnostics []string
	seenTool := false
	seenMarker := false
	for _, item := range items {
		if item.Worker != "mainagent" || (item.Kind != "tool_use" && item.Kind != "tool_result") {
			continue
		}
		detail, detailErr := m.pg.ConvActivityDetail(conversationID, item.ID)
		if detailErr != nil {
			t.Fatal(detailErr)
		}
		diagnostics = append(diagnostics, item.Kind+": "+detail)
		if strings.Contains(detail, toolName) {
			seenTool = true
		}
		if strings.Contains(detail, marker) {
			seenMarker = true
		}
	}
	if !seenTool || !seenMarker {
		t.Fatalf("generic ACP conversation evidence missing tool=%v marker=%v: %s", seenTool, seenMarker, strings.Join(diagnostics, " | "))
	}
}

func itemsForACPDiagnostics(t *testing.T, task *Task) []string {
	t.Helper()
	items, _, err := task.Store.ActivityList(nil, 0, 100)
	if err != nil {
		t.Fatal(err)
	}
	var out []string
	for _, item := range items {
		if item.Worker != "planner" {
			continue
		}
		detail, detailErr := task.Store.ActivityDetail(item.ID)
		if detailErr != nil {
			out = append(out, item.Kind+": detail error")
		} else {
			out = append(out, item.Kind+": "+detail)
		}
	}
	return out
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

func TestCodexACPRestartReconcilesPersistedSession(t *testing.T) {
	if os.Getenv("ARTEX_RUN_CODEX_ACP") != "1" || os.Getenv("ARTEX_PG_DSN") == "" {
		t.Skip("set ARTEX_RUN_CODEX_ACP=1 and ARTEX_PG_DSN for the local authenticated ARTEX integration")
	}
	dataDir := t.TempDir()
	m1, err := NewManager(dataDir, "")
	if err != nil {
		t.Fatal(err)
	}
	task1, err := m1.CreateTask("local ACP restart reconciliation", "preserve session across manager restart", nil, 0, 0)
	if err != nil {
		m1.Close()
		t.Fatal(err)
	}
	taskID := task1.ID
	workdir := filepath.Join(dataDir, "tasks", taskID)
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Minute)
	defer cancel()
	if _, err := NewEngine(m1).ExecuteCodexACP(ctx, task1, "Reply exactly with the single token PRE-RESTART-OK.", workdir); err != nil {
		m1.Close()
		t.Fatal(err)
	}
	if err := m1.Close(); err != nil {
		t.Fatal(err)
	}

	m2, err := NewManager(dataDir, "")
	if err != nil {
		t.Fatal(err)
	}
	defer m2.Close()
	m2.LoadExisting()
	task2, ok := m2.Task(taskID)
	if !ok {
		t.Fatalf("persisted task %s was not reloaded after manager restart", taskID)
	}
	t.Cleanup(func() { m2.pg.DeleteTask(mustTaskID(t, taskID)) })
	if _, err := NewEngine(m2).ExecuteCodexACP(ctx, task2, "Reply exactly with the single token POST-RESTART-OK.", workdir); err != nil {
		t.Fatal(err)
	}
	items, _, err := task2.Store.ActivityList(nil, 0, 100)
	if err != nil {
		t.Fatal(err)
	}
	var sessionIDs []string
	var resultCount int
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
		resultCount++
	}
	if len(sessionIDs) != 2 || sessionIDs[0] == "" || sessionIDs[0] != sessionIDs[1] {
		t.Fatalf("manager restart did not preserve ACP session: %#v", sessionIDs)
	}
	if resultCount != 2 {
		t.Fatalf("post-restart execution did not persist two terminal results: session_ids=%#v result_count=%d", sessionIDs, resultCount)
	}
}
