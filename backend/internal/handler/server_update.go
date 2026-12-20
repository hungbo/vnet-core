package handler

import (
	"github.com/gin-gonic/gin"
	"github.com/vnet/core/internal/service"
	"github.com/vnet/core/pkg/response"
)

type ServerUpdateHandler struct {
	svc *service.ServerUpdateService
}

func NewServerUpdateHandler(svc *service.ServerUpdateService) *ServerUpdateHandler {
	return &ServerUpdateHandler{svc: svc}
}

// Service cho main.go chạy tác vụ kiểm định kỳ trên cùng đối tượng mà các route dùng.
func (h *ServerUpdateHandler) Service() *service.ServerUpdateService { return h.svc }

// Status
// @Summary      Bản máy chủ đang chạy và bản mới nếu có
// @Tags         ServerUpdate
// @Produce      json
// @Success      200  {object}  response.Response{data=service.ServerUpdateStatus}
// @Router       /api/server-update [get]
// @Security     BearerAuth
func (h *ServerUpdateHandler) Status(c *gin.Context) {
	response.Success(c, h.svc.Status())
}

// Check
// @Summary      Hỏi GitHub có bản máy chủ mới không, ngay bây giờ
// @Tags         ServerUpdate
// @Produce      json
// @Success      200  {object}  response.Response{data=service.ServerUpdateStatus}
// @Failure      400  {object}  response.Response
// @Router       /api/server-update/check [post]
// @Security     BearerAuth
func (h *ServerUpdateHandler) Check(c *gin.Context) {
	if err := h.svc.Check(c.Request.Context()); err != nil {
		response.BadRequest(c, err.Error())
		return
	}
	response.Success(c, h.svc.Status())
}
