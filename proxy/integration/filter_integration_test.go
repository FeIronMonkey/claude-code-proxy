package integration

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/seifghazi/claude-code-monitor/internal/config"
	"github.com/seifghazi/claude-code-monitor/internal/handler"
	"github.com/seifghazi/claude-code-monitor/internal/model"
	"github.com/seifghazi/claude-code-monitor/internal/provider"
	"github.com/seifghazi/claude-code-monitor/internal/service"
)

// mockProvider implements provider.Provider for testing
type mockProvider struct {
	response *http.Response
	err      error
}

func (m *mockProvider) ForwardRequest(ctx context.Context, r *http.Request) (*http.Response, error) {
	if m.err != nil {
		return nil, m.err
	}
	return m.response, nil
}

// createMockResponse creates a mock HTTP response for testing
func createMockResponse(body string, statusCode int) *http.Response {
	return &http.Response{
		StatusCode: statusCode,
		Body:       io.NopCloser(strings.NewReader(body)),
		Header:     http.Header{"Content-Type": []string{"application/json"}},
	}
}

// createTestRequest creates a sample AnthropicRequest for testing
func createTestRequest() model.AnthropicRequest {
	return model.AnthropicRequest{
		Model:     "claude-3-opus-20240229",
		MaxTokens: 1000,
		Messages: []model.AnthropicMessage{
			{
				Role:    "user",
				Content: "Hello, world!",
			},
		},
		Tools: []model.Tool{
			{
				Name:        "Workflow",
				Description: "A very large tool with a long description that takes up many tokens",
				InputSchema: model.InputSchema{
					Type:       "object",
					Properties: map[string]interface{}{"param": "value"},
				},
			},
			{
				Name:        "DesignSync",
				Description: "Another large tool with a lengthy description",
				InputSchema: model.InputSchema{
					Type:       "object",
					Properties: map[string]interface{}{"param": "value"},
				},
			},
			{
				Name:        "Bash",
				Description: "Execute bash commands with a very long description that should be trimmed to save tokens",
				InputSchema: model.InputSchema{
					Type:       "object",
					Properties: map[string]interface{}{"param": "value"},
				},
			},
			{
				Name:        "Monitor",
				Description: "Monitor processes with a detailed description that exceeds the trim limit",
				InputSchema: model.InputSchema{
					Type:       "object",
					Properties: map[string]interface{}{"param": "value"},
				},
			},
		},
		System: []model.AnthropicSystemMessage{
			{
				Text: "# auto memory\nThis is auto-generated memory content that should be removed",
			},
			{
				Text: "# user instructions\nThese are important user instructions that should be preserved",
			},
		},
	}
}

// TestFullPipeline_FilteringDisabled tests that requests pass through unchanged when filtering is disabled
func TestFullPipeline_FilteringDisabled(t *testing.T) {
	// Create test request
	originalReq := createTestRequest()
	reqBytes, err := json.Marshal(originalReq)
	if err != nil {
		t.Fatalf("Failed to marshal request: %v", err)
	}

	// Create mock provider that echoes the request back
	mockResp := createMockResponse(string(reqBytes), http.StatusOK)
	mockProvider := &mockProvider{response: mockResp}

	// Create handler with nil filters (disabled)
	logger := newLogger()
	storageService := createTestStorage(t)
	h := handler.New(mockProvider, storageService, logger, "http://test", nil)

	// Create HTTP request
	httpReq := httptest.NewRequest("POST", "/v1/messages", bytes.NewReader(reqBytes))
	httpReq.Header.Set("Content-Type", "application/json")

	// Create response recorder
	recorder := httptest.NewRecorder()

	// Execute request
	h.Messages(recorder, httpReq)

	// Check response
	if status := recorder.Code; status != http.StatusOK {
		t.Errorf("Expected status %d, got %d", http.StatusOK, status)
	}

	// Parse response to verify it matches original request
	var responseReq model.AnthropicRequest
	if err := json.Unmarshal(recorder.Body.Bytes(), &responseReq); err != nil {
		t.Fatalf("Failed to unmarshal response: %v", err)
	}

	// Verify tools are unchanged
	if len(responseReq.Tools) != len(originalReq.Tools) {
		t.Errorf("Expected %d tools, got %d", len(originalReq.Tools), len(responseReq.Tools))
	}

	// Verify system messages are unchanged
	if len(responseReq.System) != len(originalReq.System) {
		t.Errorf("Expected %d system messages, got %d", len(originalReq.System), len(responseReq.System))
	}
}

// TestFullPipeline_ToolRemoval tests that tools are properly removed when filtering is enabled
func TestFullPipeline_ToolRemoval(t *testing.T) {
	// Create test request
	originalReq := createTestRequest()
	reqBytes, err := json.Marshal(originalReq)
	if err != nil {
		t.Fatalf("Failed to marshal request: %v", err)
	}

	// Create mock provider that echoes the request back
	mockResp := createMockResponse(string(reqBytes), http.StatusOK)
	mockProvider := &mockProvider{response: mockResp}

	// Create filter config
	filterConfig := &config.FiltersConfig{
		Tools: config.ToolsFilterConfig{
			Remove: []string{"Workflow", "DesignSync"},
		},
	}

	// Create handler with filters
	logger := newLogger()
	storageService := createTestStorage(t)
	h := handler.New(mockProvider, storageService, logger, "http://test", filterConfig)

	// Create HTTP request
	httpReq := httptest.NewRequest("POST", "/v1/messages", bytes.NewReader(reqBytes))
	httpReq.Header.Set("Content-Type", "application/json")

	// Add body bytes to context (simulating middleware)
	ctx := context.WithValue(httpReq.Context(), model.BodyBytesKey, reqBytes)
	httpReq = httpReq.WithContext(ctx)

	// Create response recorder
	recorder := httptest.NewRecorder()

	// Execute request
	h.Messages(recorder, httpReq)

	// Check response
	if status := recorder.Code; status != http.StatusOK {
		t.Errorf("Expected status %d, got %d", http.StatusOK, status)
		t.Logf("Response body: %s", recorder.Body.String())
	}

	// Parse response to verify filtering
	var responseReq model.AnthropicRequest
	if err := json.Unmarshal(recorder.Body.Bytes(), &responseReq); err != nil {
		t.Fatalf("Failed to unmarshal response: %v", err)
	}

	// Verify tools were filtered correctly
	expectedTools := []string{"Bash", "Monitor"}
	if len(responseReq.Tools) != len(expectedTools) {
		t.Errorf("Expected %d tools after filtering, got %d", len(expectedTools), len(responseReq.Tools))
		t.Logf("Remaining tools: %+v", getToolNames(responseReq.Tools))
	}

	// Verify correct tools remain
	remainingToolNames := getToolNames(responseReq.Tools)
	for _, expectedTool := range expectedTools {
		if !contains(remainingToolNames, expectedTool) {
			t.Errorf("Expected tool %s to remain after filtering", expectedTool)
		}
	}

	// Verify removed tools are gone
	removedTools := []string{"Workflow", "DesignSync"}
	for _, removedTool := range removedTools {
		if contains(remainingToolNames, removedTool) {
			t.Errorf("Expected tool %s to be removed", removedTool)
		}
	}
}

// TestFullPipeline_ToolDescriptionTrimming tests that tool descriptions are properly trimmed
func TestFullPipeline_ToolDescriptionTrimming(t *testing.T) {
	// Create test request
	originalReq := createTestRequest()
	reqBytes, err := json.Marshal(originalReq)
	if err != nil {
		t.Fatalf("Failed to marshal request: %v", err)
	}

	// Create mock provider that echoes the request back
	mockResp := createMockResponse(string(reqBytes), http.StatusOK)
	mockProvider := &mockProvider{response: mockResp}

	// Create filter config
	filterConfig := &config.FiltersConfig{
		Tools: config.ToolsFilterConfig{
			TrimDescription: []config.ToolTrimConfig{
				{Name: "Bash", MaxChars: 20},
				{Name: "Monitor", MaxChars: 15},
			},
		},
	}

	// Create handler with filters
	logger := newLogger()
	storageService := createTestStorage(t)
	h := handler.New(mockProvider, storageService, logger, "http://test", filterConfig)

	// Create HTTP request
	httpReq := httptest.NewRequest("POST", "/v1/messages", bytes.NewReader(reqBytes))
	httpReq.Header.Set("Content-Type", "application/json")

	// Add body bytes to context (simulating middleware)
	ctx := context.WithValue(httpReq.Context(), model.BodyBytesKey, reqBytes)
	httpReq = httpReq.WithContext(ctx)

	// Create response recorder
	recorder := httptest.NewRecorder()

	// Execute request
	h.Messages(recorder, httpReq)

	// Check response
	if status := recorder.Code; status != http.StatusOK {
		t.Errorf("Expected status %d, got %d", http.StatusOK, status)
		t.Logf("Response body: %s", recorder.Body.String())
	}

	// Parse response to verify filtering
	var responseReq model.AnthropicRequest
	if err := json.Unmarshal(recorder.Body.Bytes(), &responseReq); err != nil {
		t.Fatalf("Failed to unmarshal response: %v", err)
	}

	// Verify tool descriptions were trimmed correctly
	for _, tool := range responseReq.Tools {
		switch tool.Name {
		case "Bash":
			if len(tool.Description) > 23 { // 20 chars + "..."
				t.Errorf("Expected Bash description to be trimmed to ~23 chars, got %d", len(tool.Description))
			}
			if !strings.HasSuffix(tool.Description, "...") {
				t.Errorf("Expected Bash description to end with '...', got '%s'", tool.Description)
			}
		case "Monitor":
			if len(tool.Description) > 18 { // 15 chars + "..."
				t.Errorf("Expected Monitor description to be trimmed to ~18 chars, got %d", len(tool.Description))
			}
			if !strings.HasSuffix(tool.Description, "...") {
				t.Errorf("Expected Monitor description to end with '...', got '%s'", tool.Description)
			}
		}
	}
}

// TestFullPipeline_SystemSectionRemoval tests that system sections are properly removed
func TestFullPipeline_SystemSectionRemoval(t *testing.T) {
	// Create test request
	originalReq := createTestRequest()
	reqBytes, err := json.Marshal(originalReq)
	if err != nil {
		t.Fatalf("Failed to marshal request: %v", err)
	}

	// Create mock provider that echoes the request back
	mockResp := createMockResponse(string(reqBytes), http.StatusOK)
	mockProvider := &mockProvider{response: mockResp}

	// Create filter config
	filterConfig := &config.FiltersConfig{
		System: config.SystemFilterConfig{
			RemoveSections: []string{"# auto memory"},
		},
	}

	// Create handler with filters
	logger := newLogger()
	storageService := createTestStorage(t)
	h := handler.New(mockProvider, storageService, logger, "http://test", filterConfig)

	// Create HTTP request
	httpReq := httptest.NewRequest("POST", "/v1/messages", bytes.NewReader(reqBytes))
	httpReq.Header.Set("Content-Type", "application/json")

	// Add body bytes to context (simulating middleware)
	ctx := context.WithValue(httpReq.Context(), model.BodyBytesKey, reqBytes)
	httpReq = httpReq.WithContext(ctx)

	// Create response recorder
	recorder := httptest.NewRecorder()

	// Execute request
	h.Messages(recorder, httpReq)

	// Check response
	if status := recorder.Code; status != http.StatusOK {
		t.Errorf("Expected status %d, got %d", http.StatusOK, status)
		t.Logf("Response body: %s", recorder.Body.String())
	}

	// Parse response to verify filtering
	var responseReq model.AnthropicRequest
	if err := json.Unmarshal(recorder.Body.Bytes(), &responseReq); err != nil {
		t.Fatalf("Failed to unmarshal response: %v", err)
	}

	// Verify system sections were filtered correctly
	expectedSections := []string{"# user instructions"}
	if len(responseReq.System) != len(expectedSections) {
		t.Errorf("Expected %d system sections after filtering, got %d", len(expectedSections), len(responseReq.System))
		t.Logf("Remaining sections: %+v", getSystemSectionHeaders(responseReq.System))
	}

	// Verify correct sections remain
	remainingSectionHeaders := getSystemSectionHeaders(responseReq.System)
	for _, expectedSection := range expectedSections {
		if !contains(remainingSectionHeaders, expectedSection) {
			t.Errorf("Expected section %s to remain after filtering", expectedSection)
		}
	}

	// Verify removed sections are gone
	removedSections := []string{"# auto memory"}
	for _, removedSection := range removedSections {
		if contains(remainingSectionHeaders, removedSection) {
			t.Errorf("Expected section %s to be removed", removedSection)
		}
	}
}

// TestFullPipeline_CombinedFiltering tests multiple filter types working together
func TestFullPipeline_CombinedFiltering(t *testing.T) {
	// Create test request
	originalReq := createTestRequest()
	reqBytes, err := json.Marshal(originalReq)
	if err != nil {
		t.Fatalf("Failed to marshal request: %v", err)
	}

	// Create mock provider that echoes the request back
	mockResp := createMockResponse(string(reqBytes), http.StatusOK)
	mockProvider := &mockProvider{response: mockResp}

	// Create filter config with multiple filter types
	filterConfig := &config.FiltersConfig{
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

	// Create handler with filters
	logger := newLogger()
	storageService := createTestStorage(t)
	h := handler.New(mockProvider, storageService, logger, "http://test", filterConfig)

	// Create HTTP request
	httpReq := httptest.NewRequest("POST", "/v1/messages", bytes.NewReader(reqBytes))
	httpReq.Header.Set("Content-Type", "application/json")

	// Add body bytes to context (simulating middleware)
	ctx := context.WithValue(httpReq.Context(), model.BodyBytesKey, reqBytes)
	httpReq = httpReq.WithContext(ctx)

	// Create response recorder
	recorder := httptest.NewRecorder()

	// Execute request
	h.Messages(recorder, httpReq)

	// Check response
	if status := recorder.Code; status != http.StatusOK {
		t.Errorf("Expected status %d, got %d", http.StatusOK, status)
		t.Logf("Response body: %s", recorder.Body.String())
	}

	// Parse response to verify filtering
	var responseReq model.AnthropicRequest
	if err := json.Unmarshal(recorder.Body.Bytes(), &responseReq); err != nil {
		t.Fatalf("Failed to unmarshal response: %v", err)
	}

	// Verify tools were filtered correctly
	expectedTools := []string{"DesignSync", "Bash", "Monitor"}
	if len(responseReq.Tools) != len(expectedTools) {
		t.Errorf("Expected %d tools after combined filtering, got %d", len(expectedTools), len(responseReq.Tools))
		t.Logf("Remaining tools: %+v", getToolNames(responseReq.Tools))
	}

	// Verify tool descriptions were trimmed correctly
	for _, tool := range responseReq.Tools {
		if tool.Name == "Bash" {
			if len(tool.Description) > 23 { // 20 chars + "..."
				t.Errorf("Expected Bash description to be trimmed to ~23 chars, got %d", len(tool.Description))
			}
			if !strings.HasSuffix(tool.Description, "...") {
				t.Errorf("Expected Bash description to end with '...', got '%s'", tool.Description)
			}
		}
	}

	// Verify system sections were filtered correctly
	expectedSections := []string{"# user instructions"}
	if len(responseReq.System) != len(expectedSections) {
		t.Errorf("Expected %d system sections after combined filtering, got %d", len(expectedSections), len(responseReq.System))
		t.Logf("Remaining sections: %+v", getSystemSectionHeaders(responseReq.System))
	}
}

// TestFullPipeline_ErrorHandling tests error handling in the filtering pipeline
func TestFullPipeline_ErrorHandling(t *testing.T) {
	// Create malformed request
	malformedReq := `{"invalid": json,,,}`

	// Create mock provider
	mockProvider := &mockProvider{}

	// Create handler with filters
	filterConfig := &config.FiltersConfig{
		Tools: config.ToolsFilterConfig{
			Remove: []string{"Workflow"},
		},
	}

	logger := newLogger()
	storageService := createTestStorage(t)
	h := handler.New(mockProvider, storageService, logger, "http://test", filterConfig)

	// Create HTTP request with malformed JSON
	httpReq := httptest.NewRequest("POST", "/v1/messages", strings.NewReader(malformedReq))
	httpReq.Header.Set("Content-Type", "application/json")

	// Add body bytes to context (simulating middleware)
	ctx := context.WithValue(httpReq.Context(), model.BodyBytesKey, []byte(malformedReq))
	httpReq = httpReq.WithContext(ctx)

	// Create response recorder
	recorder := httptest.NewRecorder()

	// Execute request
	h.Messages(recorder, httpReq)

	// Check response - should be a bad request error
	if status := recorder.Code; status != http.StatusBadRequest {
		t.Errorf("Expected status %d for malformed JSON, got %d", http.StatusBadRequest, status)
		t.Logf("Response body: %s", recorder.Body.String())
	}
}

// Helper functions

func newLogger() *logger {
	return &logger{}
}

type logger struct{}

func (l *logger) Println(v ...interface{}) {
	fmt.Println(v...)
}

func createTestStorage(t *testing.T) service.StorageService {
	// Create in-memory storage for testing
	storage, err := service.NewSQLiteStorageService(&config.StorageConfig{
		DBPath: ":memory:",
	})
	if err != nil {
		t.Fatalf("Failed to create test storage: %v", err)
	}
	return storage
}

func getToolNames(tools []model.Tool) []string {
	names := make([]string, len(tools))
	for i, tool := range tools {
		names[i] = tool.Name
	}
	return names
}

func getSystemSectionHeaders(system []model.AnthropicSystemMessage) []string {
	headers := make([]string, len(system))
	for i, msg := range system {
		lines := strings.Split(msg.Text, "\n")
		if len(lines) > 0 {
			headers[i] = lines[0]
		} else {
			headers[i] = "unknown"
		}
	}
	return headers
}

func contains(slice []string, item string) bool {
	for _, s := range slice {
		if s == item {
			return true
		}
	}
	return false
}