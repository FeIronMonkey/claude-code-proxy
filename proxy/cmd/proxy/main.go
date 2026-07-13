package main

import (
	"context"
	"log"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/gorilla/handlers"
	"github.com/gorilla/mux"

	"github.com/seifghazi/claude-code-monitor/internal/config"
	"github.com/seifghazi/claude-code-monitor/internal/handler"
	"github.com/seifghazi/claude-code-monitor/internal/middleware"
	"github.com/seifghazi/claude-code-monitor/internal/provider"
	"github.com/seifghazi/claude-code-monitor/internal/service"
)

func main() {
	logger := log.New(os.Stdout, "proxy: ", log.LstdFlags|log.Lshortfile)

	cfg, err := config.Load()
	if err != nil {
		logger.Fatalf("❌ Failed to load configuration: %v", err)
	}

	upstream := provider.NewAnthropicProvider(&cfg.Providers.Anthropic)

	storageService, err := service.NewSQLiteStorageService(&cfg.Storage)
	if err != nil {
		logger.Fatalf("❌ Failed to initialize SQLite storage: %v", err)
	}
	logger.Println("🗿 SQLite database ready")

	h := handler.New(upstream, storageService, logger, cfg.Providers.Anthropic.BaseURL, cfg.Filters)

	r := mux.NewRouter()

	corsHandler := handlers.CORS(
		handlers.AllowedOrigins([]string{
			"http://127.0.0.1:5173",
			"http://localhost:5173",
		}),
		handlers.AllowedMethods([]string{"GET", "POST", "PUT", "DELETE", "OPTIONS"}),
		handlers.AllowedHeaders([]string{"Content-Type", "Authorization", "x-api-key", "anthropic-version", "anthropic-beta"}),
	)

	r.Use(middleware.Logging)

	r.HandleFunc("/v1/messages", h.Messages).Methods("POST")
	r.PathPrefix("/v1/").HandlerFunc(h.Passthrough)
	r.HandleFunc("/health", h.Health).Methods("GET")

	r.HandleFunc("/", h.UI).Methods("GET")
	r.HandleFunc("/ui", h.UI).Methods("GET")
	r.HandleFunc("/api/requests", h.GetRequests).Methods("GET")
	r.HandleFunc("/api/requests", h.DeleteRequests).Methods("DELETE")
	r.HandleFunc("/api/conversations", h.GetConversations).Methods("GET")
	r.HandleFunc("/api/conversations/{id}", h.GetConversationByID).Methods("GET")
	r.HandleFunc("/api/conversations/project", h.GetConversationsByProject).Methods("GET")

	r.NotFoundHandler = http.HandlerFunc(h.NotFound)

	listenAddr := cfg.Server.Host + ":" + cfg.Server.Port
	srv := &http.Server{
		Addr:         listenAddr,
		Handler:      corsHandler(r),
		ReadTimeout:  cfg.Server.ReadTimeout,
		WriteTimeout: cfg.Server.WriteTimeout,
		IdleTimeout:  cfg.Server.IdleTimeout,
	}

	go func() {
		logger.Printf("🚀 Claude Code Monitor Server running on http://%s", listenAddr)
		logger.Printf("📡 Upstream LiteLLM: %s", cfg.Providers.Anthropic.BaseURL)
		logger.Printf("📡 API endpoints available at:")
		logger.Printf("   - POST http://%s/v1/messages (Anthropic format)", listenAddr)
		logger.Printf("   - ANY  http://%s/v1/* (passthrough to LiteLLM)", listenAddr)
		logger.Printf("   - GET  http://%s/health", listenAddr)
		logger.Printf("🎨 Web UI available at:")
		logger.Printf("   - GET  http://%s/ (Request Visualizer)", listenAddr)
		logger.Printf("   - GET  http://%s/api/requests (Request API)", listenAddr)

		if err := srv.ListenAndServe(); err != nil && err != http.ErrServerClosed {
			logger.Fatalf("❌ Server failed to start: %v", err)
		}
	}()

	quit := make(chan os.Signal, 1)
	signal.Notify(quit, syscall.SIGINT, syscall.SIGTERM)
	<-quit

	logger.Println("🛑 Shutting down server...")

	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	if err := srv.Shutdown(ctx); err != nil {
		logger.Fatalf("❌ Server forced to shutdown: %v", err)
	}

	logger.Println("✅ Server exited")
}
