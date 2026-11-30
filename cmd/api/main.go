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

	if err := db.AutoMigrate(&model.User{}, &model.Note{}); err != nil {
		log.Fatalf("migrate: %v", err)
	}
	log.Println("migrated users and notes tables")

	noteRepo := repository.NewGormNoteRepository(db)
	userRepo := repository.NewGormUserRepository(db)

	noteSvc := service.NewNoteService(noteRepo)
	authSvc := service.NewAuthService(userRepo, cfg.JWTSecret)

	notes := handler.NewNoteHandler(noteSvc)
	auth := handler.NewAuthHandler(authSvc)

	r := gin.New()
	r.Use(gin.Logger(), handler.Recovery(), handler.ErrorHandler())

	v1 := r.Group("/api/v1")
	{
		v1.POST("/auth/register", auth.Register)
		v1.POST("/auth/login", auth.Login)

		v1.POST("/notes", notes.Create)
		v1.GET("/notes", notes.List)
		v1.GET("/notes/:id", notes.Get)
		v1.PUT("/notes/:id", notes.Update)
		v1.DELETE("/notes/:id", notes.Delete)
	}

	log.Printf("listening on :%s", cfg.Port)
	if err := r.Run(":" + cfg.Port); err != nil {
		log.Fatal(err)
	}
}
