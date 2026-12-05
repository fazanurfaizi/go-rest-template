package routes

import (
	"github.com/fazanurfaizi/go-rest-template/internal/auth/handlers"
	"github.com/fazanurfaizi/go-rest-template/pkg/core/router"
	"github.com/fazanurfaizi/go-rest-template/pkg/logger"
)

type JWKSRoutes struct {
	logger  logger.Logger
	router  router.Router
	handler handlers.JWKSHandler
}

func NewJWKSRoutes(
	logger logger.Logger,
	router router.Router,
	handler handlers.JWKSHandler,
) *JWKSRoutes {
	return &JWKSRoutes{
		logger:  logger,
		router:  router,
		handler: handler,
	}
}

func (r *JWKSRoutes) Setup() {
	r.logger.Info("Setting up JWKS routes")
	r.router.GET("/.well-known/jwks.json", r.handler.Publish)
}
