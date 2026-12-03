package main

import (
	"log"

	"github.com/gin-gonic/gin"
	"github.com/namansahu2606/notes-api/internal/config"
	"github.com/namansahu2606/notes-api/internal/database"
	"github.com/namansahu2606/notes-api/internal/handler"
	"github.com/namansahu2606/notes-api/internal/model"
	"github.com/namansahu2606/notes-api/internal/repository"
	"github.com/namansahu2606/notes-api/internal/service"
)

const (
	globalRateLimit = 100
	loginRateLimit  = 5
)

func main() {
	cfg, err := config.Load()
	if err != nil {
		log.Fatalf("invalid configuration:\n%v", err)
	}

	if cfg.LogLevel != "debug" {
		gin.SetMode(gin.ReleaseMode)
	}

	db, err := database.Connect(cfg.DatabaseURL)
	if err != nil {
		log.Fatal(err)
	}
	log.Println("connected to database")

	if err := db.AutoMigrate(&model.User{}, &model.Note{}, &model.RefreshToken{}); err != nil {
		log.Fatalf("migrate: %v", err)
	}
	log.Println("migrated users, notes and refresh_tokens tables")

	userRepo := repository.NewGormUserRepository(db)

	r, err := handler.NewRouter(handler.RouterConfig{
		Notes:              service.NewNoteService(repository.NewGormNoteRepository(db)),
		Auth:               service.NewAuthService(userRepo, repository.NewGormRefreshTokenRepository(db), cfg.JWTSecret, service.BcryptCost),
		Users:              service.NewUserService(userRepo),
		CORSAllowedOrigins: cfg.CORSAllowedOrigins,
		TrustedProxies:     cfg.TrustedProxies,
		GlobalRateLimit:    globalRateLimit,
		LoginRateLimit:     loginRateLimit,
		RequestLogging:     true,
	})
	if err != nil {
		log.Fatalf("router: %v", err)
	}

	log.Printf("listening on :%s", cfg.Port)
	if err := r.Run(":" + cfg.Port); err != nil {
		log.Fatal(err)
	}
}
