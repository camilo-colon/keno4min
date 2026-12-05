package http

import (
	"github.com/cronos/keno4min/internal/draws/usecase"
	"github.com/cronos/keno4min/internal/platform/auth"
	"github.com/gofiber/fiber/v3"
)

type GetRuntimeHandler struct {
	useCase *usecase.GetRuntime
}

func NewGetRuntimeHandler(useCase *usecase.GetRuntime) *GetRuntimeHandler {
	return &GetRuntimeHandler{useCase: useCase}
}

func (h *GetRuntimeHandler) Handle(ctx fiber.Ctx) error {
	identity, ok := auth.FromContext(ctx)
	if !ok {
		return ctx.Status(fiber.StatusUnauthorized).JSON(fiber.Map{"error": "missing or invalid bearer token"})
	}
	result, err := h.useCase.Execute(ctx, identity.NodeID)
	if err != nil {
		return fiber.ErrInternalServerError
	}
	return ctx.Status(fiber.StatusOK).JSON(result)
}
