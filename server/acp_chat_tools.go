package server

import (
	"context"
	"fmt"

	"github.com/Autumn-27/artex/agent"
	"github.com/Autumn-27/artex/db"
	"github.com/Autumn-27/artex/guard"
	"github.com/Autumn-27/artex/intercept"
	actool "github.com/Autumn-27/norma/tool"
)

// ACPChatToolset is the process-side bridge for a generic ACP conversation.
// Tools are assembled through the same Norma/ARTEX visibility path as the
// legacy ChatAgent; ACP only changes where the model invokes them.
type ACPChatToolset struct {
	Tools       []actool.CoreTool
	PreToolUse  func(context.Context, string, []byte) (bool, string, []byte)
	PostToolUse func(context.Context, string, []byte, []byte, bool)
	Cleanup     func()
}

// BuildACPChatToolset assembles the generic conversation tools for the stdio
// ACP MCP bridge. It intentionally reuses ToolAugment and ToolResolve rather
// than maintaining a second visibility or skill implementation in the helper
// process. The returned hooks are the same Guard hooks used by ChatAgent.
func BuildACPChatToolset(ctx context.Context, d *db.DB, dataDir, skillDir, agentKey string, conversationID int64, sessionID string) (ACPChatToolset, error) {
	if d == nil {
		return ACPChatToolset{}, fmt.Errorf("ACP chat tool bridge requires PostgreSQL")
	}
	if agentKey == "" {
		return ACPChatToolset{}, fmt.Errorf("ACP chat tool bridge requires an agent key")
	}
	if ctx == nil {
		ctx = context.Background()
	}
	ctx = intercept.WithConvID(ctx, conversationID)
	ctx = agent.WithRunInfo(ctx, agent.RunInfo{SessionID: sessionID})

	m := &Manager{dir: dataDir, pg: d, assets: d.Assets(), tasks: map[string]*Task{}, interceptor: intercept.New(d)}
	// The helper is a short-lived ARTEX process, so these process-global hooks are
	// isolated from the main server and can use the exact existing assembly path.
	host := &Server{m: m, engine: NewEngine(m), ctx: ctx, skillDir: skillDir}
	wireTools(m.pg, buildDomainReg(m.Assets()))
	wireAgentAugment(m.pg, skillDir, host.hostTools)

	tools, def, cleanup := agent.AugmentTools(ctx, agentKey, actool.DefaultTools())
	if len(def.Deferred) > 0 {
		// Keep Norma's deferred-tool contract at the ACP boundary too: the
		// underlying tools remain in the registry, but their schemas are exposed
		// only through the existing discovery/invocation wrappers. Skill-gated
		// tools therefore stay locked until the Skill tool unlocks them.
		registry := actool.NewRegistry(tools...)
		deferred := make(map[string]bool, len(def.Deferred))
		for _, name := range def.Deferred {
			deferred[name] = true
		}
		visible := make([]actool.CoreTool, 0, len(tools)+2)
		for _, tool := range tools {
			if !deferred[tool.Name()] {
				visible = append(visible, tool)
			}
		}
		visible = append(visible,
			actool.NewSearchExtraTools(registry, def.Deferred),
			actool.NewExecuteExtraTool(registry, def.Unlock),
		)
		tools = visible
	}
	g := guard.NewWithInterceptor(m.interceptor)
	return ACPChatToolset{
		Tools: tools,
		PreToolUse: func(callCtx context.Context, name string, input []byte) (bool, string, []byte) {
			if callCtx == nil {
				callCtx = context.Background()
			}
			return g.Hooks().PreToolUse(intercept.WithConvID(callCtx, conversationID), name, input)
		},
		PostToolUse: func(callCtx context.Context, name string, input, result []byte, isErr bool) {
			if callCtx == nil {
				callCtx = context.Background()
			}
			g.Hooks().PostToolUse(intercept.WithConvID(callCtx, conversationID), name, input, result, isErr)
		},
		Cleanup: cleanup,
	}, nil
}
