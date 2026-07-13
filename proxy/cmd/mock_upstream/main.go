package main

import (
	"encoding/json"
	"fmt"
	"io"
	"log"
	"net/http"
	"strings"
)

type Tool struct {
	Name        string      `json:"name"`
	Description string      `json:"description"`
	InputSchema InputSchema `json:"input_schema"`
}

type InputSchema struct {
	Type       string                 `json:"type"`
	Properties map[string]interface{} `json:"properties"`
	Required   []string               `json:"required,omitempty"`
}

type AnthropicSystemMessage struct {
	Text string `json:"text"`
}

type AnthropicMessage struct {
	Role    string      `json:"role"`
	Content interface{} `json:"content"`
}

type AnthropicRequest struct {
	Model     string                   `json:"model"`
	Messages  []AnthropicMessage       `json:"messages"`
	MaxTokens int                      `json:"max_tokens"`
	System    []AnthropicSystemMessage `json:"system,omitempty"`
	Tools     []Tool                   `json:"tools,omitempty"`
}

var capturedRequest *AnthropicRequest

func main() {
	http.HandleFunc("/v1/messages", func(w http.ResponseWriter, r *http.Request) {
		fmt.Printf("=== Mock Upstream Server Received Request ===\n")
		fmt.Printf("Method: %s\n", r.Method)
		fmt.Printf("Path: %s\n", r.URL.Path)

		// Read the request body
		body, err := io.ReadAll(r.Body)
		if err != nil {
			fmt.Printf("Error reading request body: %v\n", err)
			http.Error(w, "Error reading request body", http.StatusBadRequest)
			return
		}

		// Parse the request
		var req AnthropicRequest
		if err := json.Unmarshal(body, &req); err != nil {
			fmt.Printf("Error parsing request: %v\n", err)
			http.Error(w, "Error parsing request", http.StatusBadRequest)
			return
		}

		// Capture the request for verification
		capturedRequest = &req

		// Print details about the received request
		fmt.Printf("Model: %s\n", req.Model)
		fmt.Printf("Tools count: %d\n", len(req.Tools))
		for _, tool := range req.Tools {
			fmt.Printf("  - %s\n", tool.Name)
		}
		fmt.Printf("System sections count: %d\n", len(req.System))
		for i, sys := range req.System {
			lines := make([]string, 0)
			for _, line := range strings.Split(sys.Text, "\n") {
				if line != "" {
					lines = append(lines, line)
				}
			}
			if len(lines) > 0 {
				fmt.Printf("  - System[%d]: %s\n", i, lines[0])
			}
		}

		// Store verification results
		workflowRemoved := true
		designSyncRemoved := true
		autoMemoryRemoved := true

		for _, tool := range req.Tools {
			if tool.Name == "Workflow" {
				workflowRemoved = false
			}
			if tool.Name == "DesignSync" {
				designSyncRemoved = false
			}
		}

		for _, sys := range req.System {
			if strings.Contains(sys.Text, "# auto memory") {
				autoMemoryRemoved = false
			}
		}

		fmt.Printf("\n=== Filtering Verification ===\n")
		if workflowRemoved {
			fmt.Printf("✅ Workflow tool was removed\n")
		} else {
			fmt.Printf("❌ Workflow tool was NOT removed\n")
		}

		if designSyncRemoved {
			fmt.Printf("✅ DesignSync tool was removed\n")
		} else {
			fmt.Printf("❌ DesignSync tool was NOT removed\n")
		}

		if autoMemoryRemoved {
			fmt.Printf("✅ Auto memory system section was removed\n")
		} else {
			fmt.Printf("❌ Auto memory system section was NOT removed\n")
		}

		if workflowRemoved && designSyncRemoved {
			fmt.Printf("\n🎉 SUCCESS: Tool filtering is working correctly!\n")
		} else {
			fmt.Printf("\n💥 FAILURE: Tool filtering is NOT working correctly.\n")
		}

		if autoMemoryRemoved {
			fmt.Printf("🎉 SUCCESS: System section filtering is working correctly!\n")
		} else {
			fmt.Printf("💥 FAILURE: System section filtering is NOT working correctly.\n")
		}

		// Send a mock response
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusOK)
		response := `{
			"id": "mock-response-id",
			"type": "message",
			"role": "assistant",
			"model": "claude-3-haiku-20240307",
			"content": [
				{
					"type": "text",
					"text": "This is a mock response from the upstream server."
				}
			],
			"stop_reason": "end_turn",
			"stop_sequence": null,
			"usage": {
				"input_tokens": 25,
				"output_tokens": 15
			}
		}`
		w.Write([]byte(response))
	})

	fmt.Println("Mock upstream server starting on http://localhost:8000")
	log.Fatal(http.ListenAndServe(":8000", nil))
}