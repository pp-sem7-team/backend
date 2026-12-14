package app

import (
	"log/slog"
	"net/http"

	"github.com/gin-gonic/gin"
	swaggerFiles "github.com/swaggo/files"
	ginSwagger "github.com/swaggo/gin-swagger"

	_ "github.com/pp-sem7-team/backend/docs"

	"github.com/pp-sem7-team/backend/internal/auth"
	"github.com/pp-sem7-team/backend/internal/branch"
	"github.com/pp-sem7-team/backend/internal/change"
	"github.com/pp-sem7-team/backend/internal/commit"
	"github.com/pp-sem7-team/backend/internal/health"
	"github.com/pp-sem7-team/backend/internal/middleware"
	"github.com/pp-sem7-team/backend/internal/postgres"
	"github.com/pp-sem7-team/backend/internal/pullrequest"
	"github.com/pp-sem7-team/backend/internal/user"
	"github.com/pp-sem7-team/backend/internal/workspace"
)

func NewRouter(
	database *postgres.DB,
	tokenManager *auth.JWTTokenManager,
	authService *auth.Service,
	userService *user.Service,
	workspaceService *workspace.Service,
	branchService *branch.Service,
	changeService *change.Service,
	commitService *commit.Service,
	pullRequestService *pullrequest.Service,
	rawDiffMaxBytes int,
	log *slog.Logger,
) http.Handler {
	router := gin.New()

	router.Use(middleware.Logging(log))

	healthHandler := health.NewHealthHandler(database)

	authHandler := auth.NewHandler(authService)
	userHandler := user.NewHandler(userService)
	workspaceHandler := workspace.NewHandler(workspaceService)
	branchHandler := branch.NewHandler(branchService)
	changeHandler := change.NewHandler(changeService, rawDiffMaxBytes)
	commitHandler := commit.NewHandler(commitService)
	pullRequestHandler := pullrequest.NewHandler(pullRequestService)

	router.GET("/health", healthHandler.Health)
	router.GET("/health/db", healthHandler.HealthDB)

	authRoutes := router.Group("/auth")
	{
		authRoutes.POST("/register", authHandler.Register)
		authRoutes.POST("/login", authHandler.Login)
		authRoutes.POST("/refresh", authHandler.Refresh)
		authRoutes.POST("/logout", authHandler.Logout)
	}

	protected := router.Group("", middleware.Auth(tokenManager))

	users := protected.Group("/users")
	{
		users.GET("/me", userHandler.GetMe)
		users.PATCH("/me/password", userHandler.ChangePassword)
	}

	workspaces := protected.Group("/workspaces")
	{
		workspaces.POST("", workspaceHandler.Create)
		workspaces.GET("", workspaceHandler.List)
		workspaces.GET("/:workspace_id", workspaceHandler.Get)
		workspaces.PATCH("/:workspace_id", workspaceHandler.Rename)
		workspaces.DELETE("/:workspace_id", workspaceHandler.Delete)

		workspaces.POST("/:workspace_id/branches", branchHandler.Create)
		workspaces.GET("/:workspace_id/branches", branchHandler.List)
	}

	branches := protected.Group("/branches")
	{
		branches.GET("/:branch_id", branchHandler.Get)
		branches.PATCH("/:branch_id", branchHandler.Update)
		branches.DELETE("/:branch_id", branchHandler.Delete)

		branches.POST("/:branch_id/changes", changeHandler.Create)
		branches.GET("/:branch_id/changes", changeHandler.List)

		branches.POST("/:branch_id/pull-request", pullRequestHandler.Generate)
		branches.GET("/:branch_id/pull-request", pullRequestHandler.Get)
		branches.PATCH("/:branch_id/pull-request", pullRequestHandler.Edit)
	}

	changes := protected.Group("/changes")
	{
		changes.GET("/:change_id", changeHandler.Get)
		changes.PATCH("/:change_id", changeHandler.ReplaceDiffAndRetryAnalysis)
		changes.DELETE("/:change_id", changeHandler.Delete)
		changes.POST("/:change_id/analysis", changeHandler.RetryAnalysis)

		changes.POST("/:change_id/commit", commitHandler.RegenerateCommit)
		changes.PATCH("/:change_id/commit", commitHandler.EditCommit)
	}

	router.GET("/swagger/*any", ginSwagger.WrapHandler(swaggerFiles.Handler))

	return router
}
