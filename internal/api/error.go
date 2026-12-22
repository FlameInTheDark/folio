package api

import "github.com/gofiber/fiber/v3"

type ApiErrorResponse struct {
	Error string `json:"error"`
}

func Error(c fiber.Ctx, status int, error string) error {
	return c.Status(status).JSON(ApiErrorResponse{Error: error})
}
