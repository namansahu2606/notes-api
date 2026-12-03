package main

import (
	"context"
	"errors"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/namansahu2606/notes-api/internal/config"
	"github.com/namansahu2606/notes-api/internal/database"
	"github.com/namansahu2606/notes-api/internal/handler"
	"github.com/namansahu2606/notes-api/internal/logger"
	"github.com/namansahu2606/notes-api/internal/model"
	"github.com/namansahu2606/notes-api/internal/repository"
	"github.com/namansahu2606/notes-api/internal/service"
	"go.uber.org/zap"
)

const (
	globalRateLimit = 100
	loginRateLimit  = 5
	shutdownTimeout = 10 * time.Second
)

func main() {
	cfg, cfgErr := config.Load()

	log, err := logger.New(cfg.AppEnv, cfg.LogLevel)
	if err != nil {
		log = zap.NewExample()
		log.Fatal("build logger", zap.Error(err))
	}
	defer func() { _ = log.Sync() }()

	if cfgErr != nil {
		log.Fatal("invalid configuration", zap.Error(cfgErr))
	}
	log = log.With(zap.String("env", cfg.AppEnv))

	if cfg.LogLevel != "debug" {
		gin.SetMode(gin.ReleaseMode)
	}
	gin.DebugPrintFunc = func(format string, values ...any) {
		log.Sugar().Named("gin").Debugf(format, values...)
	}

	db, err := database.Connect(cfg.DatabaseURL, log)
	if err != nil {
		log.Fatal("connect to database", zap.Error(err))
	}
	log.Info("connected to database")

	if err := db.AutoMigrate(&model.User{}, &model.Note{}, &model.RefreshToken{}); err != nil {
		log.Fatal("migrate", zap.Error(err))
	}
	log.Info("migrated tables", zap.Strings("tables", []string{"users", "notes", "refresh_tokens"}))

	sqlDB, err := db.DB()
	if err != nil {
		log.Fatal("get database handle", zap.Error(err))
	}
	defer sqlDB.Close()

	userRepo := repository.NewGormUserRepository(db)

	r, err := handler.NewRouter(handler.RouterConfig{
		Notes:              service.NewNoteService(repository.NewGormNoteRepository(db)),
		Auth:               service.NewAuthService(userRepo, repository.NewGormRefreshTokenRepository(db), cfg.JWTSecret, service.BcryptCost),
		Users:              service.NewUserService(userRepo),
		Logger:             log,
		Ready:              sqlDB.PingContext,
		CORSAllowedOrigins: cfg.CORSAllowedOrigins,
		TrustedProxies:     cfg.TrustedProxies,
		GlobalRateLimit:    globalRateLimit,
		LoginRateLimit:     loginRateLimit,
	})
	if err != nil {
		log.Fatal("build router", zap.Error(err))
	}

	srv := &http.Server{
		Addr:              ":" + cfg.Port,
		Handler:           r,
		ReadHeaderTimeout: 10 * time.Second,
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	serverErr := make(chan error, 1)
	go func() {
		log.Info("listening", zap.String("addr", srv.Addr))
		if err := srv.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
			serverErr <- err
		}
		close(serverErr)
	}()

	select {
	case err := <-serverErr:
		if err != nil {
			log.Fatal("server failed", zap.Error(err))
		}
	case <-ctx.Done():
	}
	stop()

	log.Info("shutting down", zap.Duration("timeout", shutdownTimeout))
	shutdownCtx, cancel := context.WithTimeout(context.Background(), shutdownTimeout)
	defer cancel()
	if err := srv.Shutdown(shutdownCtx); err != nil {
		log.Error("graceful shutdown failed, closing connections", zap.Error(err))
		_ = srv.Close()
		return
	}
	log.Info("shutdown complete")
}
