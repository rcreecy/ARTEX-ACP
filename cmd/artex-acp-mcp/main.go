// Command artex-acp-mcp exposes existing ARTEX tool assemblies as MCP stdio
// servers for Codex ACP sessions.
package main

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"strconv"

	"github.com/Autumn-27/artex/agent"
	"github.com/Autumn-27/artex/db"
	artexserver "github.com/Autumn-27/artex/server"
	actool "github.com/Autumn-27/norma/tool"
	"github.com/mark3labs/mcp-go/mcp"
	mcpserver "github.com/mark3labs/mcp-go/server"
)

func main() {
	if err := run(); err != nil {
		fmt.Fprintln(os.Stderr, "artex-acp-mcp:", err)
		os.Exit(1)
	}
}

func run() error {
	dsn, _, err := db.DSN()
	if err != nil {
		return err
	}
	d, err := db.Open(dsn)
	if err != nil {
		return err
	}
	defer d.Close()

	if os.Getenv("ARTEX_ACP_MCP_MODE") == "chat" {
		return runChat(d)
	}

	taskID, err := strconv.ParseInt(os.Getenv("ARTEX_ACP_MCP_TASK_ID"), 10, 64)
	if err != nil || taskID <= 0 {
		return fmt.Errorf("ARTEX_ACP_MCP_TASK_ID must be a positive integer")
	}
	explorationID, err := strconv.ParseInt(os.Getenv("ARTEX_ACP_MCP_EXPLORATION_ID"), 10, 64)
	if err != nil || explorationID <= 0 {
		return fmt.Errorf("ARTEX_ACP_MCP_EXPLORATION_ID must be a positive integer")
	}
	tools := agent.NewToolSet(d.Exploration(explorationID), "planner")
	tools.SetTaskID(taskID)
	assets := d.Assets()
	tools.SetAssetStore(assets, assets.Companies())
	mcpServer := mcpserver.NewMCPServer("artex-planner-tools", "0.1.0")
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
	return mcpserver.ServeStdio(mcpServer)
}

func runChat(d *db.DB) error {
	conversationID, err := strconv.ParseInt(os.Getenv("ARTEX_ACP_MCP_CONVERSATION_ID"), 10, 64)
	if err != nil || conversationID <= 0 {
		return fmt.Errorf("ARTEX_ACP_MCP_CONVERSATION_ID must be a positive integer")
	}
	dataDir := os.Getenv("ARTEX_ACP_MCP_DATA_DIR")
	if dataDir == "" {
		return fmt.Errorf("ARTEX_ACP_MCP_DATA_DIR is required for chat mode")
	}
	agentKey := os.Getenv("ARTEX_ACP_MCP_AGENT")
	if agentKey == "" {
		agentKey = "mainagent"
	}
	toolset, err := artexserver.BuildACPChatToolset(context.Background(), d, dataDir,
		os.Getenv("ARTEX_ACP_MCP_SKILL_DIR"), agentKey, conversationID,
		os.Getenv("ARTEX_ACP_MCP_SESSION_ID"))
	if err != nil {
		return err
	}
	if toolset.Cleanup != nil {
		defer toolset.Cleanup()
	}
	mcpServer := mcpserver.NewMCPServer("artex-chat-tools", "0.1.0")
	fmt.Fprintf(os.Stderr, "artex-acp-mcp: mode=chat agent=%s conversation=%d tools=%d\n", agentKey, conversationID, len(toolset.Tools))
	for _, tool := range toolset.Tools {
		if err := addToolWithHooks(mcpServer, tool, toolset.PreToolUse, toolset.PostToolUse); err != nil {
			return err
		}
	}
	return mcpserver.ServeStdio(mcpServer)
}

func addTool(mcpServer *mcpserver.MCPServer, tool actool.CoreTool) error {
	return addToolWithHooks(mcpServer, tool, nil, nil)
}

func addToolWithHooks(mcpServer *mcpserver.MCPServer, tool actool.CoreTool,
	pre func(context.Context, string, []byte) (bool, string, []byte),
	post func(context.Context, string, []byte, []byte, bool)) error {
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
		if pre != nil {
			blocked, message, updated := pre(ctx, tool.Name(), input)
			if blocked {
				if message == "" {
					message = "ARTEX blocked this tool call"
				}
				return mcp.NewToolResultError(message), nil
			}
			if len(updated) > 0 {
				input = updated
			}
		}
		result, err := tool.Call(ctx, input, &actool.ToolContext{
			WorkingDir: os.Getenv("ARTEX_ACP_MCP_DATA_DIR"),
			AgentID:    os.Getenv("ARTEX_ACP_MCP_AGENT"),
			ToolUseID:  request.Params.Name,
		})
		if err != nil {
			if post != nil {
				post(ctx, tool.Name(), input, nil, true)
			}
			return nil, err
		}
		text := flattenResult(result)
		if post != nil {
			post(ctx, tool.Name(), input, []byte(text), result.IsError)
		}
		if result.IsError {
			return mcp.NewToolResultError(text), nil
		}
		return mcp.NewToolResultText(text), nil
	})
	return nil
}

func flattenResult(result actool.Result) string {
	text := result.Flatten()
	for _, message := range result.Extra {
		if extra := message.Text(); extra != "" {
			if text != "" {
				text += "\n\n"
			}
			text += extra
		}
	}
	return text
}
