package handler

import (
	"context"
	"net/http"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/namansahu2606/notes-api/internal/service"
	"go.uber.org/zap"
)

type RouterConfig struct {
	Notes *service.NoteService
	Auth  *service.AuthService
	Users *service.UserService

	Logger *zap.Logger
	Ready  func(context.Context) error

	CORSAllowedOrigins []string
	TrustedProxies     []string
	GlobalRateLimit    int
	LoginRateLimit     int
}

func NewRouter(cfg RouterConfig) (*gin.Engine, error) {
	notes := NewNoteHandler(cfg.Notes)
	auth := NewAuthHandler(cfg.Auth, cfg.Users)
	admin := NewAdminHandler(cfg.Users)

	r := gin.New()
	if err := r.SetTrustedProxies(cfg.TrustedProxies); err != nil {
		return nil, err
	}
	log := cfg.Logger
	if log == nil {
		log = zap.NewNop()
	}
	ready := cfg.Ready
	if ready == nil {
		ready = func(context.Context) error { return nil }
	}

	r.Use(RequestID(), RequestLogger(log, "/healthz", "/readyz"), Recovery(log), SecurityHeaders(), ErrorHandler(log))

	probes := []string{http.MethodGet, http.MethodHead}
	r.Match(probes, "/healthz", Healthz)
	r.Match(probes, "/readyz", Readyz(ready, log))

	if len(cfg.CORSAllowedOrigins) > 0 {
		r.Use(CORS(cfg.CORSAllowedOrigins))
	}
	r.Use(NewRateLimiter(cfg.GlobalRateLimit, time.Minute).Middleware())
	loginLimiter := NewRateLimiter(cfg.LoginRateLimit, time.Minute)

	v1 := r.Group("/api/v1")
	{
		v1.POST("/auth/register", auth.Register)
		v1.POST("/auth/login", loginLimiter.Middleware(), auth.Login)
		v1.POST("/auth/refresh", auth.Refresh)
		v1.POST("/auth/logout", auth.Logout)

		protected := v1.Group("", AuthRequired(cfg.Auth))
		{
			protected.GET("/auth/me", auth.Me)

			protected.POST("/notes", notes.Create)
			protected.GET("/notes", notes.List)
			protected.GET("/notes/:id", notes.Get)
			protected.PUT("/notes/:id", notes.Update)
			protected.DELETE("/notes/:id", notes.Delete)

			adminGroup := protected.Group("/admin", RequireRole(service.RoleAdmin))
			{
				adminGroup.GET("/users", admin.ListUsers)
			}
		}
	}
	return r, nil
}
