package filter_test

import (
	"encoding/json"
	"testing"

	"github.com/seifghazi/claude-code-monitor/internal/config"
	"github.com/seifghazi/claude-code-monitor/internal/filter"
	"github.com/seifghazi/claude-code-monitor/internal/model"
)

func TestIntegration_FilteringPipeline(t *testing.T) {
	// Create a sample Anthropic request with all filterable elements
	req := &model.AnthropicRequest{
		Model: "test-model",
		Tools: []model.Tool{
			{Name: "Workflow", Description: "Large tool with many parameters and options that consume significant tokens"},
			{Name: "DesignSync", Description: "Design system synchronization tool with extensive documentation"},
			{Name: "Bash", Description: "Executes a bash command and returns its output. Working directory persists between calls, but prefer absolute paths"},
			{Name: "Monitor", Description: "Start a background monitor that streams events from a long-running script"},
			{Name: "Read", Description: "Reads a file from the local filesystem with various options and parameters"},
		},
		System: []model.AnthropicSystemMessage{
			{Text: "# auto memory\nThis is an automatically generated memory section that should be removed"},
			{Text: "# user instructions\nThese are important user instructions that should be preserved"},
			{Text: "# tools\nAvailable tools documentation"},
		},
		Messages: []model.AnthropicMessage{
			{Role: "user", Content: "Hello, this is a test message"},
			{Role: "assistant", Content: []interface{}{
				map[string]interface{}{
					"type": "text",
					"text": "Response with <system-reminder> tags",
				},
				map[string]interface{}{
					"type": "text",
					"text": "<system-reminder>Important system reminder that should get cache control</system-reminder>",
				},
			}},
		},
	}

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
	result := filter.Apply(req, cfg)

	// Verify tools filtering
	expectedToolNames := []string{"Bash", "Monitor", "Read"}
	if len(result.Tools) != len(expectedToolNames) {
		t.Errorf("Expected %d tools, got %d", len(expectedToolNames), len(result.Tools))
	}
	for i, expectedName := range expectedToolNames {
		if result.Tools[i].Name != expectedName {
			t.Errorf("Expected tool name %s, got %s", expectedName, result.Tools[i].Name)
		}
	}

	// Verify tool description trimming
	for _, tool := range result.Tools {
		switch tool.Name {
		case "Bash":
			if len(tool.Description) > 53 { // 50 chars + "..."
				t.Errorf("Bash tool description should be trimmed to 50 chars + '...', got %d chars", len(tool.Description))
			}
		case "Monitor":
			if len(tool.Description) > 53 { // 50 chars + "..."
				t.Errorf("Monitor tool description should be trimmed to 50 chars + '...', got %d chars", len(tool.Description))
			}
		}
	}

	// Verify system section removal
	expectedSystemSections := 2
	if len(result.System) != expectedSystemSections {
		t.Errorf("Expected %d system sections, got %d", expectedSystemSections, len(result.System))
	}
	for _, sys := range result.System {
		if sys.Text == "# auto memory\nThis is an automatically generated memory section that should be removed" {
			t.Error("Auto memory section should have been removed")
		}
	}

	// Verify message cache control
	if len(result.Messages) != 2 {
		t.Errorf("Expected 2 messages, got %d", len(result.Messages))
	}

	// Check that cache control was added to the system-reminder block
	assistantMsg := result.Messages[1]
	if blocks, ok := assistantMsg.Content.([]interface{}); ok {
		foundCacheControl := false
		for _, b := range blocks {
			if m, ok := b.(map[string]interface{}); ok {
				if txt, ok := m["text"].(string); ok && txt == "<system-reminder>Important system reminder that should get cache control</system-reminder>" {
					if _, hasCache := m["cache_control"]; hasCache {
						foundCacheControl = true
						break
					}
				}
			}
		}
		if !foundCacheControl {
			t.Error("Cache control should have been added to system-reminder block")
		}
	}

	// Verify original request is unchanged
	originalToolNames := []string{"Workflow", "DesignSync", "Bash", "Monitor", "Read"}
	if len(req.Tools) != len(originalToolNames) {
		t.Errorf("Original request should be unchanged, expected %d tools, got %d", len(originalToolNames), len(req.Tools))
	}

	originalSystemSections := 3
	if len(req.System) != originalSystemSections {
		t.Errorf("Original request should be unchanged, expected %d system sections, got %d", originalSystemSections, len(req.System))
	}

	hasAutoMemorySection := false
	for _, sys := range req.System {
		if sys.Text == "# auto memory\nThis is an automatically generated memory section that should be removed" {
			hasAutoMemorySection = true
			break
		}
	}
	if !hasAutoMemorySection {
		t.Error("Original request should still contain the auto memory section")
	}
}

func TestIntegration_JSONSerialization(t *testing.T) {
	// Create a sample request
	req := &model.AnthropicRequest{
		Model: "test-model",
		Tools: []model.Tool{
			{Name: "Workflow", Description: "Large tool"},
			{Name: "Bash", Description: "Executes a bash command and returns its output"},
		},
		System: []model.AnthropicSystemMessage{
			{Text: "# auto memory\nThis should be removed"},
			{Text: "# user instructions\nKeep this"},
		},
		Messages: []model.AnthropicMessage{
			{Role: "user", Content: "Test message"},
		},
	}

	// Apply filters
	cfg := &config.FiltersConfig{
		Tools: config.ToolsFilterConfig{
			Remove: []string{"Workflow"},
		},
		System: config.SystemFilterConfig{
			RemoveSections: []string{"# auto memory"},
		},
	}

	filtered := filter.Apply(req, cfg)

	// Serialize to JSON
	filteredBytes, err := json.Marshal(filtered)
	if err != nil {
		t.Fatalf("Failed to marshal filtered request: %v", err)
	}

	// Deserialize back
	var deserialized model.AnthropicRequest
	err = json.Unmarshal(filteredBytes, &deserialized)
	if err != nil {
		t.Fatalf("Failed to unmarshal filtered request: %v", err)
	}

	// Verify structure
	expectedTools := 1
	if len(deserialized.Tools) != expectedTools {
		t.Errorf("Expected %d tools after serialization/deserialization, got %d", expectedTools, len(deserialized.Tools))
	}

	expectedSystemSections := 1
	if len(deserialized.System) != expectedSystemSections {
		t.Errorf("Expected %d system sections after serialization/deserialization, got %d", expectedSystemSections, len(deserialized.System))
	}
}