package main

import (
	"fmt"
	"strings"

	"github.com/seifghazi/claude-code-monitor/internal/config"
	"github.com/seifghazi/claude-code-monitor/internal/filter"
	"github.com/seifghazi/claude-code-monitor/internal/model"
)

func main() {
	// Create a sample Anthropic request with all filterable elements
	req := &model.AnthropicRequest{
		Model: "claude-3-opus-20240229",
		Tools: []model.Tool{
			{Name: "Workflow", Description: "Launch a new agent to handle complex, multi-step tasks. Each agent type has specific capabilities and tools available to it."},
			{Name: "DesignSync", Description: "Synchronize design assets and styles across multiple platforms and projects."},
			{Name: "Bash", Description: "Executes a bash command and returns its output. Working directory persists between calls, but prefer absolute paths"},
			{Name: "Monitor", Description: "Start a background monitor that streams events from a long-running script"},
			{Name: "Read", Description: "Reads a file from the local filesystem. When to use: creating a new file, or fully replacing one you've already Read"},
		},
		System: []model.AnthropicSystemMessage{
			{Text: "# auto memory\nThis is an automatically generated memory section that contains contextual information about the user's environment and preferences."},
			{Text: "# user instructions\nThese are important user instructions that should be preserved and followed carefully."},
			{Text: "# tools\nAvailable tools documentation and usage guidelines."},
		},
		Messages: []model.AnthropicMessage{
			{Role: "user", Content: "Hello, please help me with my project."},
			{Role: "assistant", Content: []interface{}{
				map[string]interface{}{
					"type": "text",
					"text": "I'll help you with your project. Here's some context:",
				},
				map[string]interface{}{
					"type": "text",
					"text": "<system-reminder>You are Claude Code, Anthropic's official CLI for Claude.</system-reminder>",
				},
			}},
		},
	}

	// Print original request
	fmt.Println("=== ORIGINAL REQUEST ===")
	printRequestSummary(req)

	// Define filter configuration
	cfg := &config.FiltersConfig{
		Tools: config.ToolsFilterConfig{
			Remove: []string{"Workflow", "DesignSync"},
			TrimDescription: []config.ToolTrimConfig{
				{Name: "Bash", MaxChars: 50},
				{Name: "Monitor", MaxChars: 50},
			},
		},
		System: config.SystemFilterConfig{
			RemoveSections: []string{"# auto memory"},
		},
		Messages: config.MessagesFilterConfig{
			AddCacheControl: true,
		},
	}

	// Apply filters
	fmt.Println("\n=== APPLYING FILTERS ===")
	filtered := filter.Apply(req, cfg)

	// Print filtered request
	fmt.Println("\n=== FILTERED REQUEST ===")
	printRequestSummary(filtered)

	// Verify original request is unchanged
	fmt.Println("\n=== VERIFYING ORIGINAL UNCHANGED ===")
	fmt.Printf("Original tools count: %d\n", len(req.Tools))
	fmt.Printf("Original system sections count: %d\n", len(req.System))
}

func printRequestSummary(req *model.AnthropicRequest) {
	fmt.Printf("Model: %s\n", req.Model)
	fmt.Printf("Tools count: %d\n", len(req.Tools))
	for _, tool := range req.Tools {
		fmt.Printf("  - %s: %s...\n", tool.Name, trimString(tool.Description, 50))
	}
	fmt.Printf("System sections count: %d\n", len(req.System))
	for i, sys := range req.System {
		lines := strings.Split(sys.Text, "\n")
		if len(lines) > 0 {
			fmt.Printf("  - System[%d]: %s\n", i, trimString(lines[0], 50))
		}
	}
	fmt.Printf("Messages count: %d\n", len(req.Messages))

	// Check for cache control in messages
	for i, msg := range req.Messages {
		if blocks, ok := msg.Content.([]interface{}); ok {
			for j, b := range blocks {
				if m, ok := b.(map[string]interface{}); ok {
					if _, hasCache := m["cache_control"]; hasCache {
						fmt.Printf("  - Message[%d] Block[%d] has cache_control\n", i, j)
					}
				}
			}
		}
	}
}

func trimString(s string, maxLen int) string {
	if len(s) <= maxLen {
		return s
	}
	if maxLen > 3 {
		return s[:maxLen-3] + "..."
	}
	return "..."
}