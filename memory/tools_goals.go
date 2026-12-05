// Copyright 2026 Kirill Scherba. All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

package memory

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"

	toolmcp "github.com/kirill-scherba/toolargs/mcp"
	"github.com/mark3labs/mcp-go/mcp"
	"github.com/mark3labs/mcp-go/server"
)

// ─── memory_goal_create ────────────────────────────────────────────────────────

// memoryGoalCreateTool creates a new tracked goal.
func memoryGoalCreateTool(s *Storage) server.ServerTool {
	opt := mcp.NewTool("memory_goal_create",
		mcp.WithDescription("Create a new tracked goal with title, description, priority and optional deadline."),
		mcp.WithString("title",
			mcp.Description("Goal title"),
			mcp.Required(),
		),
		mcp.WithString("description",
			mcp.Description("Goal description"),
		),
		mcp.WithNumber("priority",
			mcp.Description("Priority (0-10, default: 5)"),
		),
		mcp.WithString("deadline",
			mcp.Description("Deadline (ISO 8601 or empty)"),
		),
		mcp.WithString("labels",
			mcp.Description(`Labels as JSON array string (["bug","mcp"]) or comma-separated list (bug,mcp)`),
		),
	)

	return server.ServerTool{
		Tool: opt,
		Handler: func(ctx context.Context, request mcp.CallToolRequest) (*mcp.CallToolResult, error) {
			args := request.GetArguments()
			title, _ := args["title"].(string)
			description, _ := args["description"].(string)
			deadline, _ := args["deadline"].(string)
			labelsInput, _ := args["labels"].(string)

			priority := 5
			if v, ok := args["priority"].(float64); ok {
				priority = int(v)
			}
			if priority < 0 {
				priority = 0
			}
			if priority > 10 {
				priority = 10
			}

			if title == "" {
				return mcp.NewToolResultText("Error: title is required"), nil
			}
			labels, err := parseGoalLabelsArg(labelsInput)
			if err != nil {
				return mcp.NewToolResultText(fmt.Sprintf("Error parsing labels: %v", err)), nil
			}

			goal, err := s.CreateGoal(title, description, deadline, priority, labels)
			if err != nil {
				return mcp.NewToolResultText(fmt.Sprintf("Error creating goal: %v", err)), nil
			}

			data, _ := json.MarshalIndent(goal, "", "  ")
			return mcp.NewToolResultText(fmt.Sprintf("Goal created:\n%s", string(data))), nil
		},
	}
}

// ─── memory_goal_list ──────────────────────────────────────────────────────────

// memoryGoalListTool lists goals filtered by status.
func memoryGoalListTool(s *Storage) server.ServerTool {
	opt := mcp.NewTool("memory_goal_list",
		mcp.WithDescription(`List user's active goals and their progress.
ALWAYS call this when user asks about status, plans, "what do we have", or before suggesting work.
Shows what the user is actually trying to achieve.`),
		mcp.WithString("status",
			mcp.Description("Filter by status: active, completed, archived, or empty for all"),
		),
		mcp.WithString("labels",
			mcp.Description(`Filter by labels as JSON array string (["bug","mcp"]) or comma-separated list (bug,mcp)`),
		),
	)

	return server.ServerTool{
		Tool: opt,
		Handler: func(ctx context.Context, request mcp.CallToolRequest) (*mcp.CallToolResult, error) {
			args := request.GetArguments()
			status, _ := args["status"].(string)
			labelsInput, _ := args["labels"].(string)
			labels, err := parseGoalLabelsArg(labelsInput)
			if err != nil {
				return mcp.NewToolResultText(fmt.Sprintf("Error parsing labels: %v", err)), nil
			}

			goals, err := s.ListGoals(status, labels)
			if err != nil {
				return mcp.NewToolResultText(fmt.Sprintf("Error listing goals: %v", err)), nil
			}

			if len(goals) == 0 {
				return mcp.NewToolResultText("No goals found."), nil
			}

			data, _ := json.MarshalIndent(goals, "", "  ")
			return mcp.NewToolResultText(fmt.Sprintf("Found %d goals:\n%s", len(goals), string(data))), nil
		},
	}
}

// ─── memory_goal_update ────────────────────────────────────────────────────────

// memoryGoalUpdateTool updates an existing goal's fields.
func memoryGoalUpdateTool(s *Storage) server.ServerTool {
	opt := mcp.NewTool("memory_goal_update",
		mcp.WithDescription("Update an existing goal: title, description, status, deadline, priority, progress."),
		mcp.WithString("id",
			mcp.Description("Goal ID"),
			mcp.Required(),
		),
		mcp.WithString("title",
			mcp.Description("New title (leave empty to keep current)"),
		),
		mcp.WithString("description",
			mcp.Description("New description (leave empty to keep current)"),
		),
		mcp.WithString("status",
			mcp.Description("New status: active, completed, archived"),
		),
		mcp.WithString("deadline",
			mcp.Description("New deadline (ISO 8601)"),
		),
		mcp.WithNumber("priority",
			mcp.Description("New priority (0-10, -1 to keep current)"),
		),
		mcp.WithNumber("progress",
			mcp.Description("New progress (0-100, -1 to keep current)"),
		),
		mcp.WithString("labels",
			mcp.Description(`New labels as JSON array string (["bug","mcp"]) or comma-separated list (bug,mcp). Leave omitted to keep current; use [] to clear.`),
		),
	)

	return server.ServerTool{
		Tool: opt,
		Handler: func(ctx context.Context, request mcp.CallToolRequest) (*mcp.CallToolResult, error) {
			args := request.GetArguments()
			id, _ := args["id"].(string)
			title, _ := args["title"].(string)
			description, _ := args["description"].(string)
			status, _ := args["status"].(string)
			deadline, _ := args["deadline"].(string)
			labelsInput, labelsProvided := args["labels"].(string)

			priority := -1
			if v, ok := args["priority"].(float64); ok {
				priority = int(v)
			}
			progress := -1
			if v, ok := args["progress"].(float64); ok {
				progress = int(v)
			}

			if id == "" {
				return mcp.NewToolResultText("Error: id is required"), nil
			}

			var labels []string
			if labelsProvided {
				var err error
				labels, err = parseGoalLabelsArg(labelsInput)
				if err != nil {
					return mcp.NewToolResultText(fmt.Sprintf("Error parsing labels: %v", err)), nil
				}
			}

			goal, err := s.UpdateGoal(id, title, description, status, deadline, priority, progress, labels)
			if err != nil {
				return mcp.NewToolResultText(fmt.Sprintf("Error updating goal: %v", err)), nil
			}

			data, _ := json.MarshalIndent(goal, "", "  ")
			return mcp.NewToolResultText(fmt.Sprintf("Goal updated:\n%s", string(data))), nil
		},
	}
}

// ─── memory_goal_delete ────────────────────────────────────────────────────────

// memoryGoalDeleteTool deletes an existing goal.
func memoryGoalDeleteTool(s *Storage) server.ServerTool {
	opt := mcp.NewTool("memory_goal_delete",
		mcp.WithDescription("Delete an existing tracked goal by ID. Also removes its mirrored memory entry."),
		mcp.WithString("id",
			mcp.Description("Goal ID"),
			mcp.Required(),
		),
	)

	return server.ServerTool{
		Tool: opt,
		Handler: func(ctx context.Context, request mcp.CallToolRequest) (*mcp.CallToolResult, error) {
			args := request.GetArguments()
			id, _ := args["id"].(string)
			if id == "" {
				return mcp.NewToolResultText("Error: id is required"), nil
			}
			if err := s.DeleteGoal(id); err != nil {
				return mcp.NewToolResultText(fmt.Sprintf("Error deleting goal: %v", err)), nil
			}
			return mcp.NewToolResultText(fmt.Sprintf("Deleted goal: %s", id)), nil
		},
	}
}

func parseGoalLabelsArg(input string) ([]string, error) {
	input = strings.TrimSpace(input)
	if input == "" {
		return nil, nil
	}
	if strings.HasPrefix(input, "[") {
		var labels []string
		if err := json.Unmarshal([]byte(input), &labels); err != nil {
			return nil, err
		}
		return normalizeLabels(labels), nil
	}
	return normalizeLabels(strings.Split(input, ",")), nil
}

// ─── memory_timeline ───────────────────────────────────────────────────────────

// memoryTimelineTool returns timeline events for a period.
func memoryTimelineTool(s *Storage) server.ServerTool {
	opt := mcp.NewTool("memory_timeline",
		mcp.WithDescription("Get timeline of memory events for a date range. Shows what happened and when."),
		mcp.WithString("from",
			mcp.Description("Start date (ISO 8601 or YYYY-MM-DD). Empty for beginning."),
		),
		mcp.WithString("to",
			mcp.Description("End date (ISO 8601 or YYYY-MM-DD). Empty for now."),
		),
		mcp.WithNumber("limit",
			mcp.Description("Maximum number of entries (default: 20, max: 100)"),
		),
	)

	return toolmcp.Tool(opt, func(ctx context.Context, in memoryTimelineArgs) (string, error) {
		limit := in.Limit
		if limit <= 0 {
			limit = 20
		}
		if limit > 100 {
			limit = 100
		}

		entries, err := s.GetTimeline(in.From, in.To, limit)
		if err != nil {
			return "", fmt.Errorf("getting timeline: %w", err)
		}
		if len(entries) == 0 {
			return "No timeline entries found.", nil
		}

		data, _ := json.MarshalIndent(entries, "", "  ")
		return fmt.Sprintf("Found %d timeline entries:\n%s", len(entries), string(data)), nil
	})
}

// memoryTimelineArgs is the argument set of memory_timeline. Limit stays 0 when
// the client omits it, and the body turns that into the default.
type memoryTimelineArgs struct {
	From  string `arg:"from"`
	To    string `arg:"to"`
	Limit int    `arg:"limit"`
}
