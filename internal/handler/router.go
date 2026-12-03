package handler

import (
	"net/http"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/namansahu2606/notes-api/internal/service"
)

type RouterConfig struct {
	Notes *service.NoteService
	Auth  *service.AuthService
	Users *service.UserService

	CORSAllowedOrigins []string
	TrustedProxies     []string
	GlobalRateLimit    int
	LoginRateLimit     int
	RequestLogging     bool
}

func NewRouter(cfg RouterConfig) (*gin.Engine, error) {
	notes := NewNoteHandler(cfg.Notes)
	auth := NewAuthHandler(cfg.Auth, cfg.Users)
	admin := NewAdminHandler(cfg.Users)

	r := gin.New()
	if err := r.SetTrustedProxies(cfg.TrustedProxies); err != nil {
		return nil, err
	}
	if cfg.RequestLogging {
		r.Use(gin.Logger())
	}
	r.Use(Recovery(), SecurityHeaders(), ErrorHandler())
	if len(cfg.CORSAllowedOrigins) > 0 {
		r.Use(CORS(cfg.CORSAllowedOrigins))
	}
	r.Use(NewRateLimiter(cfg.GlobalRateLimit, time.Minute).Middleware())
	loginLimiter := NewRateLimiter(cfg.LoginRateLimit, time.Minute)

	r.Match([]string{http.MethodGet, http.MethodHead}, "/health", func(c *gin.Context) {
		c.JSON(http.StatusOK, gin.H{"status": "ok"})
	})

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
