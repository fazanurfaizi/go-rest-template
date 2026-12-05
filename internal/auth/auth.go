package auth

import (
	"github.com/fazanurfaizi/go-rest-template/internal/auth/handlers"
	"github.com/fazanurfaizi/go-rest-template/internal/auth/repositories"
	"github.com/fazanurfaizi/go-rest-template/internal/auth/routes"
	"github.com/fazanurfaizi/go-rest-template/internal/auth/services"
	"github.com/fazanurfaizi/go-rest-template/internal/contracts"
	"go.uber.org/fx"
)

// Auth Repositories Dependency Injection
var AuthRepository = fx.Options(
	fx.Provide(repositories.NewUserRepository),
	fx.Provide(repositories.NewRoleRepository),
	fx.Provide(repositories.NewPermissionRepository),
	fx.Provide(repositories.NewMenuItemRepository),
	fx.Provide(repositories.NewMasterMenuRepository),
)

// Auth Services Dependency Injection
var AuthService = fx.Options(
	fx.Provide(services.NewUserService),
	fx.Provide(services.NewRoleService),
	fx.Provide(services.NewPermissionService),
	fx.Provide(services.NewMenuItemService),
	fx.Provide(services.NewMasterMenuService),
	fx.Provide(services.NewAuthService),
)

// Auth Handlers Dependency Injection
var AuthHandler = fx.Options(
	fx.Provide(handlers.NewUserHandler),
	fx.Provide(handlers.NewPermissionHandler),
	fx.Provide(handlers.NewRoleHandler),
	fx.Provide(handlers.NewMenuItemHandler),
	fx.Provide(handlers.NewMasterMenuHandler),
	fx.Provide(handlers.NewAuthHandler),
	fx.Provide(handlers.NewJWKSHandler),
)

// Auth Routes Dependency Injection
var AuthRoute = fx.Options(
	fx.Provide(
		fx.Annotate(routes.NewUserRoutes, fx.As(new(contracts.Route)), fx.ResultTags(`group:"routes"`)),
		fx.Annotate(routes.NewRoleRoutes, fx.As(new(contracts.Route)), fx.ResultTags(`group:"routes"`)),
		fx.Annotate(routes.NewPermissionRoutes, fx.As(new(contracts.Route)), fx.ResultTags(`group:"routes"`)),
		fx.Annotate(routes.NewMenuItemRoutes, fx.As(new(contracts.Route)), fx.ResultTags(`group:"routes"`)),
		fx.Annotate(routes.NewMasterMenuRoutes, fx.As(new(contracts.Route)), fx.ResultTags(`group:"routes"`)),
		fx.Annotate(routes.NewAuthRoutes, fx.As(new(contracts.Route)), fx.ResultTags(`group:"routes"`)),
		fx.Annotate(routes.NewJWKSRoutes, fx.As(new(contracts.Route)), fx.ResultTags(`group:"routes"`)),
	),
)
