package api

import (
	"net/http"

	"github.com/labstack/echo/v5"
)

// Response is the uniform JSON envelope used by every API endpoint.
type Response struct {
	Code    int    `json:"code"`
	Message string `json:"message"`
	Data    any    `json:"data"`
}

func ok(c *echo.Context, data any) error {
	return c.JSON(http.StatusOK, Response{Code: 0, Message: "ok", Data: data})
}

func created(c *echo.Context, data any) error {
	return c.JSON(http.StatusCreated, Response{Code: 0, Message: "ok", Data: data})
}

func accepted(c *echo.Context, data any) error {
	return c.JSON(http.StatusAccepted, Response{Code: 0, Message: "accepted", Data: data})
}

func fail(c *echo.Context, status int, message string) error {
	return c.JSON(status, Response{Code: status, Message: message, Data: nil})
}
