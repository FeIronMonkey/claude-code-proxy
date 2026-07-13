package filter

import (
	"reflect"
	"testing"

	"github.com/seifghazi/claude-code-monitor/internal/config"
	"github.com/seifghazi/claude-code-monitor/internal/model"
)

func TestApply_NoFilters(t *testing.T) {
	req := &model.AnthropicRequest{
		Model: "test-model",
		Tools: []model.Tool{
			{Name: "TestTool", Description: "A test tool"},
		},
	}

	result := Apply(req, nil)

	if !reflect.DeepEqual(req, result) {
		t.Errorf("Expected unchanged request when no filters provided")
	}
}

func TestApply_RemoveTools(t *testing.T) {
	req := &model.AnthropicRequest{
		Model: "test-model",
		Tools: []model.Tool{
			{Name: "Workflow", Description: "Large tool"},
			{Name: "DesignSync", Description: "Another large tool"},
			{Name: "Bash", Description: "Small tool"},
		},
	}

	cfg := &config.FiltersConfig{
		Tools: config.ToolsFilterConfig{
			Remove: []string{"Workflow", "DesignSync"},
		},
	}

	result := Apply(req, cfg)

	expectedTools := []model.Tool{
		{Name: "Bash", Description: "Small tool"},
	}

	if !reflect.DeepEqual(result.Tools, expectedTools) {
		t.Errorf("Expected tools %v, got %v", expectedTools, result.Tools)
	}
}

func TestApply_TrimToolDescriptions(t *testing.T) {
	req := &model.AnthropicRequest{
		Model: "test-model",
		Tools: []model.Tool{
			{Name: "Bash", Description: "This is a very long description that should be trimmed"},
			{Name: "Monitor", Description: "Another long description to be trimmed"},
		},
	}

	cfg := &config.FiltersConfig{
		Tools: config.ToolsFilterConfig{
			TrimDescription: []config.ToolTrimConfig{
				{Name: "Bash", MaxChars: 20},
				{Name: "Monitor", MaxChars: 15},
			},
		},
	}

	result := Apply(req, cfg)

	expectedTools := []model.Tool{
		{Name: "Bash", Description: "This is a very lo..."},
		{Name: "Monitor", Description: "Another long..."},
	}

	if !reflect.DeepEqual(result.Tools, expectedTools) {
		t.Errorf("Expected tools %v, got %v", expectedTools, result.Tools)
	}
}

func TestApply_RemoveSystemSections(t *testing.T) {
	req := &model.AnthropicRequest{
		Model: "test-model",
		System: []model.AnthropicSystemMessage{
			{Text: "# auto memory\nSome memory content"},
			{Text: "# user instructions\nFollow these instructions"},
			{Text: "# tools\nAvailable tools list"},
		},
	}

	cfg := &config.FiltersConfig{
		System: config.SystemFilterConfig{
			RemoveSections: []string{"# auto memory"},
		},
	}

	result := Apply(req, cfg)

	expectedSystem := []model.AnthropicSystemMessage{
		{Text: "# user instructions\nFollow these instructions"},
		{Text: "# tools\nAvailable tools list"},
	}

	if !reflect.DeepEqual(result.System, expectedSystem) {
		t.Errorf("Expected system %v, got %v", expectedSystem, result.System)
	}
}

func TestApply_ComplexFiltering(t *testing.T) {
	req := &model.AnthropicRequest{
		Model: "test-model",
		Tools: []model.Tool{
			{Name: "Workflow", Description: "Large tool description"},
			{Name: "DesignSync", Description: "Another large tool"},
			{Name: "Bash", Description: "This is a very long description that should be trimmed"},
		},
		System: []model.AnthropicSystemMessage{
			{Text: "# auto memory\nSome memory content"},
			{Text: "# user instructions\nFollow these instructions"},
		},
	}

	cfg := &config.FiltersConfig{
		Tools: config.ToolsFilterConfig{
			Remove: []string{"Workflow"},
			TrimDescription: []config.ToolTrimConfig{
				{Name: "Bash", MaxChars: 20},
			},
		},
		System: config.SystemFilterConfig{
			RemoveSections: []string{"# auto memory"},
		},
	}

	result := Apply(req, cfg)

	expectedTools := []model.Tool{
		{Name: "DesignSync", Description: "Another large tool"},
		{Name: "Bash", Description: "This is a very lo..."},
	}

	expectedSystem := []model.AnthropicSystemMessage{
		{Text: "# user instructions\nFollow these instructions"},
	}

	if !reflect.DeepEqual(result.Tools, expectedTools) {
		t.Errorf("Expected tools %v, got %v", expectedTools, result.Tools)
	}

	if !reflect.DeepEqual(result.System, expectedSystem) {
		t.Errorf("Expected system %v, got %v", expectedSystem, result.System)
	}
}