package handlers

import (
	"fmt"
	"net/http"
	"time"

	"github.com/fazanurfaizi/go-rest-template/pkg/config"
	"github.com/fazanurfaizi/go-rest-template/pkg/jwt"
	"github.com/fazanurfaizi/go-rest-template/pkg/logger"
	"github.com/fazanurfaizi/go-rest-template/pkg/utils"
	"github.com/gin-gonic/gin"
)

type JWKSHandler interface {
	Publish(ctx *gin.Context)
}

type jwksHandler struct {
	logger   logger.Logger
	keys     *jwt.RotatableKeySet
	cacheTTL time.Duration
}

func NewJWKSHandler(logger logger.Logger, keys *jwt.RotatableKeySet, appCfg *config.Config,
) JWKSHandler {
	cacheTTL := 5 * time.Minute
	if ttl, err := jwt.JWKSCacheTTLFromConfig(appCfg); err == nil && ttl > 0 {
		cacheTTL = ttl
	}

	return &jwksHandler{
		logger:   logger,
		keys:     keys,
		cacheTTL: cacheTTL,
	}
}

func (h *jwksHandler) Publish(ctx *gin.Context) {
	doc, err := h.keys.JWKS()
	if err != nil {
		h.logger.Errorf("Failed to build JWKS: %v", err)
		utils.ErrorJSON(ctx, http.StatusInternalServerError, "unable to build jwks")
		return
	}

	ctx.Header("Cache-Control", fmt.Sprintf("public, max-age=%d, must-revalidate", int(h.cacheTTL.Seconds())))
	ctx.JSON(http.StatusOK, doc)
}
