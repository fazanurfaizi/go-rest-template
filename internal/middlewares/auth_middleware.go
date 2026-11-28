package middlewares

import (
	"net/http"

	"github.com/fazanurfaizi/go-rest-template/pkg/config"
	"github.com/fazanurfaizi/go-rest-template/pkg/errors"
	"github.com/fazanurfaizi/go-rest-template/pkg/jwt"
	"github.com/fazanurfaizi/go-rest-template/pkg/logger"
	"github.com/fazanurfaizi/go-rest-template/pkg/utils"
	"github.com/gin-gonic/gin"
)

const PrincipalContextKey = "auth_principal"

type Principal struct {
	UserID uint
	Email  string
}

type AuthMiddleware struct {
	config     *config.Config
	logger     logger.Logger
	jwtService jwt.JWTService
}

func NewAuthMiddleware(
	config *config.Config,
	logger logger.Logger,
	jwtService jwt.JWTService,
) *AuthMiddleware {
	return &AuthMiddleware{
		config:     config,
		logger:     logger,
		jwtService: jwtService,
	}
}

func (m *AuthMiddleware) Handle() gin.HandlerFunc {
	return func(ctx *gin.Context) {
		if m.jwtService == nil {
			utils.ErrorJSON(ctx, http.StatusUnauthorized, errors.ErrUnauthorized.Error())
			ctx.Abort()
			return
		}

		claims, err := m.jwtService.ParseAndValidateRequest(ctx.Request)
		if err != nil {
			utils.ErrorJSON(ctx, http.StatusUnauthorized, errors.ErrUnauthorized.Error())
			ctx.Abort()
			return
		}

		principal := Principal{
			UserID: claims.UserID,
			Email:  claims.Email,
		}

		ctx.Set(PrincipalContextKey, principal)
		ctx.Set("user", claims.UserID)
		ctx.Next()
	}
}

func GetPrincipal(ctx *gin.Context) (Principal, bool) {
	val, exists := ctx.Get(PrincipalContextKey)
	if !exists {
		return Principal{}, false
	}
	p, ok := val.(Principal)
	return p, ok
}
