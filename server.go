package main

import (
	"database/sql"
	"net/http"
	"os"

	"end/database"
	"end/routes"

	"github.com/go-playground/validator/v10"
	"github.com/joho/godotenv"
	"github.com/labstack/echo/v4"
	"github.com/labstack/echo/v4/middleware"
	_ "github.com/lib/pq"
)

func main() {
	// Load env
	_ = godotenv.Load()

	// Database
	databaseURL := os.Getenv("DATABASE_URL")
	if databaseURL == "" {
		panic("DATABASE_URL is not set")
	}

	db, err := sql.Open("postgres", databaseURL)
	if err != nil {
		panic(err)
	}
	defer db.Close()

	if err := db.Ping(); err != nil {
		panic(err)
	}

	q := database.New(db)
	v := validator.New()

	// JWT secret
	jwtSecret := []byte(os.Getenv("JWT_SECRET"))
	if len(jwtSecret) < 32 {
		panic("JWT_SECRET must be at least 32 bytes")
	}

	// Port
	port := os.Getenv("PORT")
	if port == "" {
		port = "1323"
	}

	// Echo
	e := echo.New()
	e.HideBanner = true
	e.HidePort = true

	// ---------------- AUTONOMOUS LOGGER ----------------
	e.Use(middleware.RequestLoggerWithConfig(middleware.RequestLoggerConfig{
		LogMethod:   true,
		LogURI:      true,
		LogStatus:   true,
		LogLatency:  true,
		LogError:    true,
		HandleError: true,

		LogValuesFunc: func(c echo.Context, v middleware.RequestLoggerValues) error {
			level := "INFO"
			if v.Status >= 500 {
				level = "ERROR"
			} else if v.Status >= 400 {
				level = "WARN"
			}

			e.Logger.Printf(
				"[%s] %s %s | %d | %v | %s",
				level,
				v.Method,
				v.URI,
				v.Status,
				v.Latency,
				c.RealIP(),
			)
			return nil
		},
	}))
	// ---------------------------------------------------

	// Panic safety
	e.Use(middleware.Recover())

	// Routes
	e.GET("/", func(c echo.Context) error {
		return c.JSON(http.StatusOK, echo.Map{
			"message": "Hello, World!",
		})
	})

	e.GET("/health", func(c echo.Context) error {
		return c.JSON(http.StatusOK, echo.Map{
			"status": "ok",
		})
	})

	// Auth routes
	routes.RegisterAuthRoutes(e, q, v, jwtSecret)
	routes.ClassRegister(e, q, v, jwtSecret)

	// Start server
	e.Logger.Fatal(e.Start(":" + port))
}
