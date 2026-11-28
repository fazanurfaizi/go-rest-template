package faker

import (
	"github.com/brianvoe/gofakeit/v6"
	"github.com/fazanurfaizi/go-rest-template/internal/auth/models"
	"github.com/fazanurfaizi/go-rest-template/pkg/core/db/postgres"
	"github.com/fazanurfaizi/go-rest-template/pkg/logger"
)

type UserFaker struct {
	logger logger.Logger
	db     postgres.Database
}

func NewUserFaker(logger logger.Logger, db postgres.Database) UserFaker {
	return UserFaker{
		logger: logger,
		db:     db,
	}
}

func (f UserFaker) Setup() {
	f.logger.Info("User faker data...")

	total := 100
	for i := 0; i < total; i++ {
		var user models.User
		err := gofakeit.Struct(&user)
		if err != nil {
			f.logger.Error("failed to create user: ", err)
			return
		}

		// Optional: set a known password for testing, the BeforeCreate hook will hash it.
		user.Password = "password123"

		if err := f.db.Create(&user).Error; err != nil {
			f.logger.Error("failed to seed user: ", err)
			continue
		}
	}

	f.logger.Info("User faker data successfully")
}
