package jwt

import (
	"log"
	"os"

	"github.com/fazanurfaizi/go-rest-template/pkg/config"
	"go.uber.org/fx"
)

var Module = fx.Options(
	fx.Provide(NewJWTServiceFromConfig),
)

func NewJWTServiceFromConfig(appCfg *config.Config) (JWTService, error) {
	privateKey, err := os.ReadFile("ssl/id_rsa")
	if err != nil {
		log.Fatalln(err)
	}

	publicKey, err := os.ReadFile("ssl/id_rsa.pub")
	if err != nil {
		log.Fatalln(err)
	}

	return NewJWTService(appCfg, privateKey, publicKey)
}
