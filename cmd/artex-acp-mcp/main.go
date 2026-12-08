// Command artex-acp-mcp exposes the existing ARTEX planner ToolSet as a
// task-scoped MCP stdio server for a Codex ACP session.
package main

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"strconv"

	"github.com/Autumn-27/artex/agent"
	"github.com/Autumn-27/artex/db"
	actool "github.com/Autumn-27/norma/tool"
	"github.com/mark3labs/mcp-go/mcp"
	"github.com/mark3labs/mcp-go/server"
)

func main() {
	if err := run(); err != nil {
		fmt.Fprintln(os.Stderr, "artex-acp-mcp:", err)
		os.Exit(1)
	}
}

func run() error {
	taskID, err := strconv.ParseInt(os.Getenv("ARTEX_ACP_MCP_TASK_ID"), 10, 64)
	if err != nil || taskID <= 0 {
		return fmt.Errorf("ARTEX_ACP_MCP_TASK_ID must be a positive integer")
	}
	explorationID, err := strconv.ParseInt(os.Getenv("ARTEX_ACP_MCP_EXPLORATION_ID"), 10, 64)
	if err != nil || explorationID <= 0 {
		return fmt.Errorf("ARTEX_ACP_MCP_EXPLORATION_ID must be a positive integer")
	}
	dsn, _, err := db.DSN()
	if err != nil {
		return err
	}
	d, err := db.Open(dsn)
	if err != nil {
		return err
	}
	defer d.Close()

	tools := agent.NewToolSet(d.Exploration(explorationID), "planner")
	tools.SetTaskID(taskID)
	assets := d.Assets()
	tools.SetAssetStore(assets, assets.Companies())
	mcpServer := server.NewMCPServer("artex-planner-tools", "0.1.0")
	toolSet := tools.PlannerTools()
	agentKey := os.Getenv("ARTEX_ACP_MCP_AGENT")
	switch agentKey {
	case "goals":
		toolSet = tools.GoalsTools()
	case "worker":
		toolSet = tools.WorkerTools()
	case "mainagent":
		toolSet = tools.MainAgentTools()
	case "", "planner":
		agentKey = "planner"
	default:
		return fmt.Errorf("unsupported ARTEX_ACP_MCP_AGENT %q", agentKey)
	}
	fmt.Fprintf(os.Stderr, "artex-acp-mcp: agent=%s task=%d exploration=%d tools=%d\n", agentKey, taskID, explorationID, len(toolSet))
	for _, tool := range toolSet {
		if err := addTool(mcpServer, tool); err != nil {
			return err
		}
	}
	return server.ServeStdio(mcpServer)
}

func addTool(mcpServer *server.MCPServer, tool actool.CoreTool) error {
	schema, err := json.Marshal(tool.InputSchema())
	if err != nil {
		return fmt.Errorf("marshal schema for %s: %w", tool.Name(), err)
	}
	mcpTool := mcp.NewToolWithRawSchema(tool.Name(), tool.Description(), schema)
	mcpServer.AddTool(mcpTool, func(ctx context.Context, request mcp.CallToolRequest) (*mcp.CallToolResult, error) {
		if os.Getenv("ARTEX_ACP_MCP_DEBUG") == "1" {
			fmt.Fprintf(os.Stderr, "artex-acp-mcp: call %s\n", tool.Name())
		}
		input, err := json.Marshal(request.GetRawArguments())
		if err != nil {
			return nil, err
		}
		result, err := tool.Call(ctx, input, &actool.ToolContext{
			WorkingDir: os.Getenv("ARTEX_ACP_MCP_DATA_DIR"),
			AgentID:    "codex-acp-planner",
			ToolUseID:  request.Params.Name,
		})
		if err != nil {
			return nil, err
		}
		if result.IsError {
			return mcp.NewToolResultError(result.Flatten()), nil
		}
		return mcp.NewToolResultText(result.Flatten()), nil
	})
	return nil
}
