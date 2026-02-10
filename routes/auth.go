package routes

import (
	"net/http"
	"time"

	"end/database"
	"end/util"

	"github.com/go-playground/validator/v10"
	"github.com/labstack/echo/v4"
	"github.com/labstack/echo/v4/middleware"
)

type UserSignupRequest struct {
	Name     string `json:"name" validate:"required"`
	Email    string `json:"email" validate:"required,email"`
	Password string `json:"password" validate:"required,min=6"`
	Role     string `json:"role" validate:"required,oneof=teacher student"`
}

type LoginRequest struct {
	Email    string `json:"email" validate:"required,email"`
	Password string `json:"password" validate:"required"`
}

// ROUTES

func RegisterAuthRoutes(
	e *echo.Echo,
	q *database.Queries,
	v *validator.Validate,
	jwtSecret []byte,
) {
	authLimiter := middleware.RateLimiterWithConfig(middleware.RateLimiterConfig{
		Store: middleware.NewRateLimiterMemoryStoreWithConfig(
			middleware.RateLimiterMemoryStoreConfig{
				Rate:      5.0 / 60.0,
				Burst:     5,
				ExpiresIn: time.Minute,
			},
		),
		IdentifierExtractor: func(c echo.Context) (string, error) {
			return c.RealIP(), nil
		},
	})

	g := e.Group("/auth", authLimiter)

	g.POST("/signup", func(c echo.Context) error {
		var req UserSignupRequest
		if err := c.Bind(&req); err != nil {
			return util.BadRequest(c, "invalid body")
		}

		if err := v.Struct(req); err != nil {
			return util.BadRequest(c, err.Error())
		}

		ctx := c.Request().Context()

		exists, err := q.EmailExists(ctx, req.Email)
		if err != nil {
			return util.InternalError(c, "db error")
		}
		if exists {
			return util.BadRequest(c, "email already exists")
		}

		hashed, err := util.HashPassword(req.Password)
		if err != nil {
			return util.InternalError(c, "hash failed")
		}

		user, err := q.CreateUser(ctx, database.CreateUserParams{
			Name:     req.Name,
			Email:    req.Email,
			Password: hashed,
			Role:     database.UserRole(req.Role),
		})
		if err != nil {
			return util.InternalError(c, "create failed")
		}

		return util.Created(c, user)
	})

	g.POST("/login", func(c echo.Context) error {
		var req LoginRequest
		if err := c.Bind(&req); err != nil {
			return util.BadRequest(c, "invalid body")
		}

		if err := v.Struct(req); err != nil {
			return util.BadRequest(c, err.Error())
		}

		ctx := c.Request().Context()

		user, err := q.GetUserByEmail(ctx, req.Email)
		if err != nil {
			return util.Unauthorized(c, "invalid email or password")
		}

		if !util.CheckPassword(req.Password, user.Password) {
			return util.Unauthorized(c, "invalid email or password")
		}

		token, err := util.GenerateJWT(
			user.ID,
			string(user.Role),
			jwtSecret,
		)
		if err != nil {
			return util.InternalError(c, "token generation failed")
		}

		return util.OK(c, echo.Map{
			"token": token,
		})
	})

	g.GET("/me", func(c echo.Context) error {
		authHeader := c.Request().Header.Get("Authorization")

		if authHeader == "" {
			return util.SendError(c, http.StatusUnauthorized, "auth header is missing")
		}

		const prefix = "Bearer "
		if len(authHeader) <= len(prefix) || authHeader[:len(prefix)] != prefix {
			return util.SendError(c, http.StatusUnauthorized, "invalid authorization format")
		}

		tokenString := authHeader[len(prefix):]

		claims, err := util.VerifyJWT(tokenString, jwtSecret)

		if err != nil {
			return util.SendError(c, http.StatusUnauthorized, "invalid or expired token")
		}

		ctx := c.Request().Context()

		user, err := q.GetUserByID(ctx, claims.UserID)

		if err != nil {
			return util.SendError(c, http.StatusUnauthorized, "user not found")
		}

		return util.SendSuccess(c, http.StatusOK, echo.Map{
			"id":    user.ID,
			"name":  user.Name,
			"email": user.Email,
			"role":  user.Role,
		})
	})
}
