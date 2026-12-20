package handler

import (
	"github.com/gin-gonic/gin"
	"github.com/vnet/core/internal/middleware"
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

type installServerUpdateRequest struct {
	// Version là số bản chủ quán đang nhìn thấy. Đường tải không bao giờ nhận từ trình duyệt.
	Version string `json:"version" binding:"required"`
}

// Install
// @Summary      Cập nhật máy chủ lên bản mới
// @Description  Trả về ngay; tiến độ ở GET /api/server-update. Máy chủ tải, kiểm chữ ký, sao lưu database, rồi tự khởi động lại bằng bản mới. Bản mới không khoẻ thì tự về bản cũ.
// @Tags         ServerUpdate
// @Accept       json
// @Produce      json
// @Param        body  body  installServerUpdateRequest  true  "Số bản muốn cài"
// @Success      200  {object}  response.Response{data=service.ServerUpdateStatus}
// @Failure      400  {object}  response.Response
// @Router       /api/server-update/install [post]
// @Security     BearerAuth
func (h *ServerUpdateHandler) Install(c *gin.Context) {
	var req installServerUpdateRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		handleValidationError(c, err)
		return
	}
	if err := h.svc.Install(req.Version, middleware.GetUserID(c)); err != nil {
		response.BadRequest(c, err.Error())
		return
	}
	response.Success(c, h.svc.Status())
}
