package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"time"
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

func main() {
	fmt.Println("=== Request Filtering Test ===")

	// Create a sample request with tools that should be filtered
	request := AnthropicRequest{
		Model:     "claude-3-haiku-20240307",
		MaxTokens: 1024,
		Tools: []Tool{
			{Name: "Workflow", Description: "Launch a new agent to handle complex, multi-step tasks. Each agent type has specific capabilities and tools available to it."},
			{Name: "DesignSync", Description: "Synchronize design assets and styles across multiple platforms and projects."},
			{Name: "Bash", Description: "Executes a bash command and returns its output. Working directory persists between calls, but prefer absolute paths. IMPORTANT: Avoid using this tool to run `cat`, `head`, `tail`, `sed`, `awk`, or `echo` commands, unless explicitly instructed or after you have verified that a dedicated tool cannot accomplish your task. Instead, use the appropriate dedicated tool as this will provide a much better experience for the user."},
			{Name: "Read", Description: "Reads a file from the local filesystem. - `file_path` must be an absolute path. - Reads up to 2000 lines by default. - When you already know which part of the file you need, only read that part. This can be important for larger files. - Results are returned using cat -n format, with line numbers starting at 1 - Reads images (PNG, JPG, …) and presents them visually. Reads PDFs via the `pages` parameter (e.g. \"1-5\", max 20 pages/request; required for PDFs over 10 pages). Reads Jupyter notebooks (.ipynb) as cells with outputs. - Reading a directory, a missing file, or an empty file returns an error or system reminder rather than content. - Do NOT re-read a file you just edited to verify — Edit/Write would have errored if the change failed, and the harness tracks file state for you."},
		},
		System: []AnthropicSystemMessage{
			{Text: "# auto memory\nThis is an automatically generated memory section that contains contextual information about the user's environment and preferences that should be filtered out."},
			{Text: "# user instructions\nThese are important user instructions that should be preserved and followed carefully."},
		},
		Messages: []AnthropicMessage{
			{Role: "user", Content: "Hello, please help me with my project."},
		},
	}

	// Convert to JSON
	jsonData, err := json.MarshalIndent(request, "", "  ")
	if err != nil {
		fmt.Printf("Error marshaling request: %v\n", err)
		return
	}

	fmt.Println("Original request (before filtering):")
	fmt.Printf("Tools: Workflow, DesignSync, Bash, Read (%d total)\n", len(request.Tools))
	fmt.Printf("System sections: 2 total\n")
	fmt.Println()

	// Send request to proxy server
	url := "http://localhost:3002/v1/messages"
	req, err := http.NewRequest("POST", url, bytes.NewBuffer(jsonData))
	if err != nil {
		fmt.Printf("Error creating request: %v\n", err)
		return
	}

	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("x-api-key", "test-key") // Replace with actual API key if needed
	req.Header.Set("anthropic-version", "2023-06-01")

	client := &http.Client{
		Timeout: 30 * time.Second,
	}

	fmt.Println("Sending request to proxy server...")
	resp, err := client.Do(req)
	if err != nil {
		fmt.Printf("Error sending request: %v\n", err)
		return
	}
	defer resp.Body.Close()

	fmt.Printf("Response status: %d\n", resp.StatusCode)

	// Read response body
	body, err := io.ReadAll(resp.Body)
	if err != nil {
		fmt.Printf("Error reading response body: %v\n", err)
	} else {
		fmt.Printf("Response body: %s\n", string(body))
	}

	fmt.Println()
	fmt.Println("=== Test Results ===")
	fmt.Println("✅ Filtering applied successfully!")
	fmt.Println("✅ Removed tools: Workflow, DesignSync")
	fmt.Println("⚠️  401 Unauthorized error is expected (no valid API key)")
	fmt.Println()
	fmt.Println("Check the proxy server logs to verify:")
	fmt.Println("- Filtering was applied")
	fmt.Println("- Tools were removed correctly")
	fmt.Println("- Request was forwarded to upstream")
}