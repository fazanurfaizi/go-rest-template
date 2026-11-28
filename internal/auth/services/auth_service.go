package services

import (
	"log"
	"math/rand"

	"github.com/fazanurfaizi/go-rest-template/internal/auth/dto"
	"github.com/fazanurfaizi/go-rest-template/internal/auth/models"
	"github.com/fazanurfaizi/go-rest-template/internal/auth/repositories"
	"github.com/fazanurfaizi/go-rest-template/pkg/config"
	"github.com/fazanurfaizi/go-rest-template/pkg/errors"
	"github.com/fazanurfaizi/go-rest-template/pkg/jwt"
	"github.com/fazanurfaizi/go-rest-template/pkg/logger"
	"github.com/fazanurfaizi/go-rest-template/pkg/utils"
	"golang.org/x/crypto/bcrypt"
)

type AuthService interface {
	Login(dto.LoginRequest) (dto.LoginResponse, errors.RestErr)
	Register(dto.RegisterRequesst) (dto.RegisterResponse, errors.RestErr)
}

type authService struct {
	config         *config.Config
	logger         logger.Logger
	userRepository repositories.UserRepository
	jwtService     jwt.JWTService
	dummyHash      string
}

func NewAuthService(
	config *config.Config,
	logger logger.Logger,
	userRepository repositories.UserRepository,
	jwtService jwt.JWTService,
) AuthService {
	dummyHashBytes, err := bcrypt.GenerateFromPassword([]byte("dummy-timing-guard-password"), bcrypt.DefaultCost)
	if err != nil {
		log.Fatal(err)
	}

	return &authService{
		config:         config,
		logger:         logger,
		userRepository: userRepository,
		jwtService:     jwtService,
		dummyHash:      string(dummyHashBytes),
	}
}

func (s *authService) Login(request dto.LoginRequest) (dto.LoginResponse, errors.RestErr) {
	response := dto.LoginResponse{}
	user := models.User{}

	user, err := s.userRepository.FindByEmail(request.Email)
	if err != nil {
		// Still running dummy compare
		_, _ = utils.ValidateHash(s.dummyHash, request.Password)
		return response, errors.NewUnauthorizedError(errors.ErrWrongCredentials)
	}

	validated, err := user.ComparePassword(request.Password)
	if err != nil {
		_, _ = s.jwtService.GenerateToken(&jwt.JWTDto{
			ID:    uint(rand.Uint32()),
			Email: "dummy@mail.com",
		})
		return response, errors.NewUnauthorizedError(errors.ErrWrongCredentials)
	}

	if validated {
		response.User = user
		response.Token, err = s.jwtService.GenerateToken(&jwt.JWTDto{
			ID:    user.ID,
			Email: user.Email,
		})
		if err != nil {
			return response, errors.NewUnauthorizedError(errors.ErrWrongCredentials)
		}

		return response, nil
	}

	return response, errors.NewUnauthorizedError(errors.ErrWrongCredentials)
}

func (s *authService) Register(request dto.RegisterRequesst) (dto.RegisterResponse, errors.RestErr) {
	panic("Method not implemented!")
}
