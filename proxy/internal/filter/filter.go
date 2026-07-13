package filter

import (
	"strings"

	"github.com/seifghazi/claude-code-monitor/internal/config"
	"github.com/seifghazi/claude-code-monitor/internal/model"
)

// Apply applies the configured filters to an AnthropicRequest and returns a new filtered request
func Apply(req *model.AnthropicRequest, cfg *config.FiltersConfig) *model.AnthropicRequest {
	// Handle nil config case
	if cfg == nil {
		return req
	}

	// Create a deep copy of the request to avoid modifying the original
	out := *req

	// Deep copy tools slice
	out.Tools = make([]model.Tool, len(req.Tools))
	copy(out.Tools, req.Tools)

	// Deep copy system slice
	out.System = make([]model.AnthropicSystemMessage, len(req.System))
	copy(out.System, req.System)

	// Deep copy messages slice - need to handle potential nil values
	out.Messages = make([]model.AnthropicMessage, len(req.Messages))
	copy(out.Messages, req.Messages)

	// Apply tool filtering if configured
	if len(cfg.Tools.Remove) > 0 || len(cfg.Tools.TrimDescription) > 0 {
		out.Tools = applyToolFilters(out.Tools, cfg.Tools)
	}

	// Apply system filtering if configured
	if len(cfg.System.RemoveSections) > 0 {
		out.System = applySystemFilters(out.System, cfg.System)
	}

	// Apply message cache control if configured
	if cfg.Messages.AddCacheControl {
		out.Messages = applyMessageFilters(out.Messages)
	}

	return &out
}

// applyToolFilters applies tool removal and description trimming
func applyToolFilters(tools []model.Tool, cfg config.ToolsFilterConfig) []model.Tool {
	// Create a set of tools to remove for efficient lookup
	removeSet := make(map[string]bool)
	for _, name := range cfg.Remove {
		removeSet[name] = true
	}

	// Create a map of tools to trim for efficient lookup
	trimMap := make(map[string]int)
	for _, trimCfg := range cfg.TrimDescription {
		trimMap[trimCfg.Name] = trimCfg.MaxChars
	}

	// Filter and modify tools
	filtered := make([]model.Tool, 0, len(tools))
	for _, tool := range tools {
		// Skip tools that should be removed
		if removeSet[tool.Name] {
			continue
		}

		// Modify tool if it should be trimmed
		if maxChars, shouldTrim := trimMap[tool.Name]; shouldTrim {
			modifiedTool := tool
			if len(modifiedTool.Description) > maxChars {
				// Truncate description and add ellipsis
				if len(modifiedTool.Description) > maxChars {
					if maxChars > 3 {
						modifiedTool.Description = modifiedTool.Description[:maxChars-3] + "..."
					} else if maxChars > 0 {
						modifiedTool.Description = "..."
					} else {
						modifiedTool.Description = "..."
					}
				}
			}
			filtered = append(filtered, modifiedTool)
		} else {
			// Keep tool as is
			filtered = append(filtered, tool)
		}
	}

	return filtered
}

// applySystemFilters applies system section removal
func applySystemFilters(system []model.AnthropicSystemMessage, cfg config.SystemFilterConfig) []model.AnthropicSystemMessage {
	// Filter system messages
	filtered := make([]model.AnthropicSystemMessage, 0, len(system))
	for _, msg := range system {
		// Check if any removal pattern matches
		shouldRemove := false
		for _, pattern := range cfg.RemoveSections {
			if strings.Contains(msg.Text, pattern) {
				shouldRemove = true
				break
			}
		}

		// Keep message if it doesn't match any removal pattern
		if !shouldRemove {
			filtered = append(filtered, msg)
		}
	}

	return filtered
}

// applyMessageFilters applies cache control to messages
func applyMessageFilters(messages []model.AnthropicMessage) []model.AnthropicMessage {
	// Create a copy of messages to avoid modifying the original
	out := make([]model.AnthropicMessage, len(messages))
	copy(out, messages)

	// Process each message
	for msgIdx, msg := range out {
		// Check if content is a slice of interfaces
		if blocks, ok := msg.Content.([]interface{}); ok {
			// Find the last system-reminder block
			lastIdx := -1
			for i, b := range blocks {
				m, ok := b.(map[string]interface{})
				if !ok {
					continue
				}
				if typ, _ := m["type"].(string); typ != "text" {
					continue
				}
				if txt, _ := m["text"].(string); strings.Contains(txt, "<system-reminder") {
					lastIdx = i
				}
			}

			// Apply cache control to the last system-reminder block
			if lastIdx >= 0 {
				// Create a deep copy of blocks to avoid modifying the original
				newBlocks := make([]interface{}, len(blocks))
				copy(newBlocks, blocks)

				// Get the block to modify
				if m, ok := newBlocks[lastIdx].(map[string]interface{}); ok {
					// Create a new map with cache_control added
					newMap := make(map[string]interface{}, len(m)+1)
					for k, v := range m {
						newMap[k] = v
					}
					newMap["cache_control"] = map[string]string{"type": "ephemeral"}
					newBlocks[lastIdx] = newMap

					// Update the message content
					out[msgIdx].Content = newBlocks
				}
			}
		}
	}

	return out
}