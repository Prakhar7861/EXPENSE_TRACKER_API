package main

import (
	"context"
	"log"
	"net/http"
	"time"

	"github.com/Prakhar7861/expense-api/internal/config"
	"github.com/Prakhar7861/expense-api/internal/db"
	"github.com/Prakhar7861/expense-api/internal/handlers"
	"github.com/Prakhar7861/expense-api/internal/middleware"
)

func main() {
	cfg, err := config.Load()
	if err != nil {
		log.Fatalf("config error: %v", err)
	}

	pool, err := db.Connect(context.Background(), cfg.DatabaseURL)
	if err != nil {
		log.Fatalf("db error: %v", err)
	}
	defer pool.Close()

	store := db.NewStore(pool)
	authHandler := &handlers.AuthHandler{
		Store:     store,
		JWTSecret: cfg.JWTSecret,
	}
	expenseHandler := &handlers.ExpenseHandler{
		Store: store,
	}
	adminHandler := &handlers.AdminHandler{
		Store: store,
	}

	requireAuth := middleware.RequireAuth(cfg.JWTSecret)
	requireAdmin := func(h http.HandlerFunc) http.Handler {
		return middleware.Chain(h, requireAuth, middleware.RequireRole("admin"))
	}

	mux := http.NewServeMux()
	mux.HandleFunc("GET /health", func(w http.ResponseWriter, r *http.Request) {
		if err := pool.Ping(r.Context()); err != nil {
			http.Error(w, `{"status":"db unavailable"}`, http.StatusServiceUnavailable)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		w.Write([]byte(`{"status":"ok"}`))
	})
	mux.HandleFunc("POST /auth/register", authHandler.Register)
	mux.HandleFunc("POST /auth/login", authHandler.Login)
	mux.Handle("GET /me", requireAuth(http.HandlerFunc(authHandler.Me)))

	mux.Handle("POST /expenses", requireAuth(http.HandlerFunc(expenseHandler.Create)))
	mux.Handle("GET /expenses", requireAuth(http.HandlerFunc(expenseHandler.List)))
	mux.Handle("GET /expenses/summary", requireAuth(http.HandlerFunc(expenseHandler.Summary)))
	mux.Handle("GET /expenses/{id}", requireAuth(http.HandlerFunc(expenseHandler.Get)))
	mux.Handle("PUT /expenses/{id}", requireAuth(http.HandlerFunc(expenseHandler.Update)))
	mux.Handle("DELETE /expenses/{id}", requireAuth(http.HandlerFunc(expenseHandler.Delete)))

	mux.Handle("GET /admin/users", requireAdmin(adminHandler.ListUsers))

	rlCtx, rlCancel := context.WithCancel(context.Background())
	defer rlCancel()
	rl := middleware.NewRateLimiter(rlCtx, 2, 10)

	handler := middleware.Chain(
		mux,
		middleware.RequestID,
		middleware.Logging,
		middleware.Recover,
		rl.Middleware,
	)

	srv := &http.Server{
		Addr:         ":" + cfg.Port,
		Handler:      handler,
		ReadTimeout:  5 * time.Second,
		WriteTimeout: 10 * time.Second,
		IdleTimeout:  60 * time.Second,
	}

	log.Printf("server listening on :%s", cfg.Port)
	if err := srv.ListenAndServe(); err != nil {
		log.Fatalf("server error: %v", err)
	}
}
