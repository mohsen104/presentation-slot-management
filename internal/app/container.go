package app

import (
	"context"
	"errors"
	"fmt"

	"github.com/google/uuid"
	contract "github.com/yourorg/presentation-slot-management/internal/contracts/notification"
	"github.com/yourorg/presentation-slot-management/internal/modules/auth"
	"github.com/yourorg/presentation-slot-management/internal/modules/notification"
	"github.com/yourorg/presentation-slot-management/internal/modules/presentation"
	"github.com/yourorg/presentation-slot-management/internal/modules/user"
	"github.com/yourorg/presentation-slot-management/internal/platform/middleware"
	"github.com/yourorg/presentation-slot-management/internal/platform/observability/metrics"
	"github.com/yourorg/presentation-slot-management/internal/platform/security"
	apperrors "github.com/yourorg/presentation-slot-management/pkg/errors"
	"github.com/yourorg/presentation-slot-management/pkg/response"

	"github.com/gin-gonic/gin"
	swaggerFiles "github.com/swaggo/files"
	ginSwagger "github.com/swaggo/gin-swagger"
	"github.com/yourorg/presentation-slot-management/docs"
	"github.com/yourorg/presentation-slot-management/internal/modules/file"
	"github.com/yourorg/presentation-slot-management/internal/modules/item"
	"github.com/yourorg/presentation-slot-management/internal/platform/health"
)

// registerRoutes constructs feature dependencies in the composition root.
func registerRoutes(engine *gin.Engine, a *App, observability *metrics.Metrics, presentationMetrics *presentation.Metrics) {
	healthHandler := health.NewHandler(a.DB, a.Cache, a.Config.App.Version)
	if a.Storage != nil {
		healthHandler.AddDependency("object_storage", a.Storage)
	}
	health.RegisterRoutes(engine, healthHandler)
	repo := item.NewRepository(a.DB.Pool)
	service := item.NewService(repo)
	api := engine.Group(fmt.Sprintf("/api/%s", a.Config.App.APIVersion))
	item.RegisterRoutes(api, item.NewHandler(service))
	users := user.NewRepository(a.DB.Pool)
	profiles := auth.NewProfileCache(a.Cache, a.Config.Auth.ProfileCacheTTL)
	userService := user.NewService(users, a.TxManager, profiles)
	jwt := security.NewJWTManager(a.Config.JWT.Secret, a.Config.JWT.Issuer, a.Config.JWT.AccessTokenTTL).WithAudience(a.Config.JWT.Audience)
	authService := auth.NewService(auth.NewRepository(a.DB.Pool), users, a.TxManager, jwt, auth.NewLoginGuard(a.Cache, a.Config.Auth), profiles, a.Logger, *a.Config)
	// Both token validation and an active-account check apply to every protected route.
	authenticate := middleware.AuthenticateAccount(jwt, accountChecker{users})
	accounts := user.NewHandler(userService)
	self := api.Group("/users", authenticate, func(c *gin.Context) {
		requested, err := uuid.Parse(c.Param("id"))
		principal, _ := uuid.Parse(c.GetString(middleware.ContextKeyUserID))
		if err != nil || requested != principal {
			response.Error(c, apperrors.NewNotFoundError("user not found"))
			c.Abort()
			return
		}
		c.Next()
	})
	self.GET("/:id", accounts.GetUserByID)
	self.PATCH("/:id", accounts.UpdateUser)
	self.DELETE("/:id", accounts.DeleteUser)
	initializeNotifications(a)
	var sender contract.Sender
	if a.Notifications != nil {
		sender = a.Notifications.Service
		notification.RegisterRoutes(api, a.Notifications.Handler, authenticate, a.Config.Notification.AdminEnabled)
	}

	presentation.RegisterRoutes(api, presentation.NewHandler(presentation.NewService(a.DB.Pool, a.TxManager, sender, presentationMetrics, a.Config.Notification.MaxBulkSize)), authenticate)
	if a.Storage != nil {
		files := file.NewService(file.NewRepository(a.DB.Pool), a.Storage, a.TxManager, a.Config.Files, a.Logger)
		file.RegisterRoutes(api, file.NewHandler(files, a.Config.Files).WithDownloadObserver(observability), authenticate)
		a.BackgroundTasks = append(a.BackgroundTasks, files.RunCleanup)
	}
	// Public auth endpoints are registered separately from protected profile/session routes.
	auth.RegisterRoutes(api, auth.NewHandler(authService), authenticate, auth.RateLimiter(a.Cache, a.Logger, "login", a.Config.Auth.LoginRateLimit, a.Config.Auth.RateLimitWindow, true), auth.RateLimiter(a.Cache, a.Logger, "register", a.Config.Auth.RegisterRateLimit, a.Config.Auth.RateLimitWindow, true))
	if !a.Config.IsProduction() {
		docs.SwaggerInfo.BasePath = fmt.Sprintf("/api/%s", a.Config.App.APIVersion)
		engine.GET("/swagger/*any", ginSwagger.WrapHandler(swaggerFiles.Handler))
	}
}

type accountChecker struct{ repo user.Repository }

func (a accountChecker) Active(ctx context.Context, id uuid.UUID) (bool, error) {
	_, err := a.repo.GetByID(ctx, id)
	if errors.Is(err, user.ErrNotFound) {
		return false, nil
	}
	return err == nil, err
}

// Product adapters are configured before NewServer; neither roles nor admin rights are inferred.
type notificationResolver struct{ app *App }

func (r notificationResolver) Resolve(ctx context.Context, target contract.Target) ([]uuid.UUID, error) {
	if r.app.NotificationResolver == nil {
		return nil, apperrors.NewBadRequestError("group/role recipient resolution is not configured")
	}
	return r.app.NotificationResolver.Resolve(ctx, target)
}

type notificationAuthorizer struct{ app *App }

func (a notificationAuthorizer) CanManageNotifications(ctx context.Context, user uuid.UUID) (bool, error) {
	if a.app.NotificationAuthorizer == nil {
		return false, nil
	}
	return a.app.NotificationAuthorizer.CanManageNotifications(ctx, user)
}
func initializeNotifications(a *App) {
	if !a.Config.Notification.Enabled || a.Notifications != nil {
		return
	}
	a.Notifications = notification.NewModule(a.DB.Pool, a.Cache, a.TxManager, a.Config.Notification, a.Logger, notificationResolver{a}, notificationAuthorizer{a})
	a.BackgroundTasks = append(a.BackgroundTasks, a.Notifications.Run, a.Notifications.Service.RunRetention)
}
