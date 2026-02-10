package util

import (
	"net/http"

	"github.com/labstack/echo/v4"
)

// SuccessResponse represents a successful API response
type SuccessResponse struct {
	Success bool        `json:"success"`
	Data    interface{} `json:"data"`
}

// ErrorResponse represents an error API response
type ErrorResponse struct {
	Success bool   `json:"success"`
	Error   string `json:"error"`
}

// SendSuccess sends a standardized success response
func SendSuccess(c echo.Context, statusCode int, data interface{}) error {
	return c.JSON(statusCode, SuccessResponse{
		Success: true,
		Data:    data,
	})
}

// SendError sends a standardized error response
func SendError(c echo.Context, statusCode int, message string) error {
	return c.JSON(statusCode, ErrorResponse{
		Success: false,
		Error:   message,
	})
}

// Common error response helpers
func BadRequest(c echo.Context, message string) error {
	return SendError(c, http.StatusBadRequest, message)
}

func Unauthorized(c echo.Context, message string) error {
	return SendError(c, http.StatusUnauthorized, message)
}

func Forbidden(c echo.Context, message string) error {
	return SendError(c, http.StatusForbidden, message)
}

func NotFound(c echo.Context, message string) error {
	return SendError(c, http.StatusNotFound, message)
}

func InternalError(c echo.Context, message string) error {
	return SendError(c, http.StatusInternalServerError, message)
}

// Common success response helpers
func OK(c echo.Context, data interface{}) error {
	return SendSuccess(c, http.StatusOK, data)
}

func Created(c echo.Context, data interface{}) error {
	return SendSuccess(c, http.StatusCreated, data)
}
