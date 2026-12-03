package main

import (
	"log"
	"net/http"
	"time"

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

	noteRepo := repository.NewGormNoteRepository(db)
	userRepo := repository.NewGormUserRepository(db)
	refreshRepo := repository.NewGormRefreshTokenRepository(db)

	noteSvc := service.NewNoteService(noteRepo)
	authSvc := service.NewAuthService(userRepo, refreshRepo, cfg.JWTSecret)
	userSvc := service.NewUserService(userRepo)

	notes := handler.NewNoteHandler(noteSvc)
	auth := handler.NewAuthHandler(authSvc, userSvc)
	admin := handler.NewAdminHandler(userSvc)

	r := gin.New()
	if err := r.SetTrustedProxies(cfg.TrustedProxies); err != nil {
		log.Fatalf("trusted proxies: %v", err)
	}
	r.Use(gin.Logger(), handler.Recovery(), handler.SecurityHeaders(), handler.ErrorHandler())
	if len(cfg.CORSAllowedOrigins) > 0 {
		r.Use(handler.CORS(cfg.CORSAllowedOrigins))
	}
	r.Use(handler.NewRateLimiter(globalRateLimit, time.Minute).Middleware())
	loginLimiter := handler.NewRateLimiter(loginRateLimit, time.Minute)

	r.Match([]string{http.MethodGet, http.MethodHead}, "/health", func(c *gin.Context) {
		c.JSON(http.StatusOK, gin.H{"status": "ok"})
	})

	v1 := r.Group("/api/v1")
	{
		v1.POST("/auth/register", auth.Register)
		v1.POST("/auth/login", loginLimiter.Middleware(), auth.Login)
		v1.POST("/auth/refresh", auth.Refresh)
		v1.POST("/auth/logout", auth.Logout)

		protected := v1.Group("", handler.AuthRequired(authSvc))
		{
			protected.GET("/auth/me", auth.Me)

			protected.POST("/notes", notes.Create)
			protected.GET("/notes", notes.List)
			protected.GET("/notes/:id", notes.Get)
			protected.PUT("/notes/:id", notes.Update)
			protected.DELETE("/notes/:id", notes.Delete)

			adminGroup := protected.Group("/admin", handler.RequireRole(service.RoleAdmin))
			{
				adminGroup.GET("/users", admin.ListUsers)
			}
		}
	}

	log.Printf("listening on :%s", cfg.Port)
	if err := r.Run(":" + cfg.Port); err != nil {
		log.Fatal(err)
	}
}
