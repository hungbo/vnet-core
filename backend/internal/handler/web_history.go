package handler

import (
	"errors"

	"github.com/gin-gonic/gin"
	"github.com/vnet/core/internal/middleware"
	"github.com/vnet/core/internal/service"
	"github.com/vnet/core/pkg/pagination"
	"github.com/vnet/core/pkg/response"
)

type WebHistoryHandler struct {
	svc *service.WebHistoryService
}

func NewWebHistoryHandler(svc *service.WebHistoryService) *WebHistoryHandler {
	return &WebHistoryHandler{svc: svc}
}

// ReportFromMachine
// @Summary      Máy trạm gửi lịch sử duyệt web (chỉ tên miền)
// @Description  Chỉ nhận từ đúng IP mà máy báo qua nhịp tim. Gửi lại cùng batch_id không bị đếm hai lần.
// @Tags         WebHistory
// @Accept       json
// @Produce      json
// @Param        code  path      string                    true  "Mã máy"
// @Param        body  body      service.WebHistoryReport  true  "Tối đa 500 lượt mỗi lô"
// @Success      200   {object}  response.Response
// @Failure      403   {object}  response.Response
// @Router       /api/machines/by-code/{code}/web-history [post]
func (h *WebHistoryHandler) ReportFromMachine(c *gin.Context) {
	var req service.WebHistoryReport
	if err := c.ShouldBindJSON(&req); err != nil {
		handleValidationError(c, err)
		return
	}
	// IP của chính kết nối, không phải header do người gửi tự viết (xem MachineHandler.HeartbeatByCode).
	n, err := h.svc.Record(c.Param("code"), c.RemoteIP(), &req)
	if errors.Is(err, service.ErrWebHistoryMayLa) {
		response.Forbidden(c, err.Error())
		return
	}
	if err != nil {
		response.InternalError(c, "Không ghi được lịch sử web", err)
		return
	}
	response.Success(c, gin.H{"rows": n})
}

// List
// @Summary      Lịch sử duyệt web, mỗi dòng là một tên miền trong một giờ của một máy
// @Tags         WebHistory
// @Produce      json
// @Param        machine    query     string  false  "Một phần mã máy"
// @Param        member     query     string  false  "Một phần tên đăng nhập, họ tên, số điện thoại"
// @Param        domain     query     string  false  "Một phần tên miền"
// @Param        date_from  query     string  false  "YYYY-MM-DD"
// @Param        date_to    query     string  false  "YYYY-MM-DD"
// @Param        page       query     int     false  "Trang"
// @Param        page_size  query     int     false  "Số dòng mỗi trang"
// @Success      200        {object}  response.Response{data=response.PaginatedData{items=[]service.WebHistoryRow}}
// @Router       /api/web-history [get]
// @Security     BearerAuth
func (h *WebHistoryHandler) List(c *gin.Context) {
	h.xem(c, "list", h.svc.List)
}

// Top
// @Summary      Tên miền được vào nhiều nhất, cùng bộ lọc với danh sách
// @Tags         WebHistory
// @Produce      json
// @Success      200  {object}  response.Response{data=response.PaginatedData{items=[]service.WebHistoryTopRow}}
// @Router       /api/web-history/top [get]
// @Security     BearerAuth
func (h *WebHistoryHandler) Top(c *gin.Context) {
	h.xem(c, "top", h.svc.Top)
}

func (h *WebHistoryHandler) xem(c *gin.Context, view string,
	lay func(*pagination.Params, *service.WebHistoryFilter) (*pagination.Result, error)) {
	p := pagination.GetParams(c)
	var f service.WebHistoryFilter
	_ = c.ShouldBindQuery(&f)
	res, err := lay(p, &f)
	if err != nil {
		response.InternalError(c, "Không tải được lịch sử web", err)
		return
	}
	h.svc.LogView(middleware.GetUserID(c), c.ClientIP(), view, p.Page, &f)
	response.Paginated(c, res.Items, res.Total, res.Page, res.PageSize)
}
