package handler

import (
	"errors"

	"github.com/gin-gonic/gin"
	"github.com/vnet/core/internal/middleware"
	"github.com/vnet/core/internal/service"
	"github.com/vnet/core/pkg/pagination"
	"github.com/vnet/core/pkg/response"
)

type GearHandler struct {
	svc *service.GearService
}

func NewGearHandler(svc *service.GearService) *GearHandler {
	return &GearHandler{svc: svc}
}

// fail phân loại lỗi: không thấy 404, thiếu quyền giảm tiền 403, trùng yêu cầu 409; còn lại theo
// handleCreateError (trùng tên, trùng mã) hay câu lỗi nghiệp vụ, đều 400.
func (h *GearHandler) fail(c *gin.Context, err error) {
	switch {
	case errors.Is(err, service.ErrGearKhongThay):
		response.NotFound(c, err.Error())
	case errors.Is(err, service.ErrGearCanQuyenGiam), errors.Is(err, service.ErrGearHetHanHuy):
		response.Forbidden(c, err.Error())
	case errors.Is(err, service.ErrDuplicateRequest):
		response.Conflict(c, err.Error())
	case errors.Is(err, service.ErrRangBuoc):
		response.Conflict(c, err.Error())
	default:
		handleCreateError(c, err)
	}
}

// ListTypes
// @Summary      Gear types with item counts
// @Tags         Gear
// @Produce      json
// @Security     BearerAuth
// @Success      200  {object}  response.Response{data=[]service.GearTypeRow}
// @Router       /api/gear/types [get]
func (h *GearHandler) ListTypes(c *gin.Context) {
	rows, err := h.svc.ListTypes()
	if err != nil {
		response.InternalError(c, "Không tải được loại gear", err)
		return
	}
	response.Success(c, rows)
}

// CreateType
// @Summary      Add a gear type
// @Description  Also creates the hidden product its rental orders point to
// @Tags         Gear
// @Accept       json
// @Produce      json
// @Security     BearerAuth
// @Param        body  body  service.GearTypeRequest  true  "Type"
// @Success      201  {object}  response.Response{data=model.GearType}
// @Failure      400  {object}  response.Response
// @Router       /api/gear/types [post]
func (h *GearHandler) CreateType(c *gin.Context) {
	var req service.GearTypeRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		handleValidationError(c, err)
		return
	}
	t, err := h.svc.CreateType(req, middleware.GetUserID(c))
	if err != nil {
		h.fail(c, err)
		return
	}
	response.Created(c, t)
}

// UpdateType
// @Summary      Update a gear type
// @Description  Running rentals keep the price they were handed over with
// @Tags         Gear
// @Accept       json
// @Produce      json
// @Security     BearerAuth
// @Param        id    path  string                   true  "Type ID"
// @Param        body  body  service.GearTypeRequest  true  "Type"
// @Success      200  {object}  response.Response{data=model.GearType}
// @Failure      400  {object}  response.Response
// @Failure      404  {object}  response.Response
// @Router       /api/gear/types/{id} [put]
func (h *GearHandler) UpdateType(c *gin.Context) {
	var req service.GearTypeRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		handleValidationError(c, err)
		return
	}
	t, err := h.svc.UpdateType(c.Param("id"), req, middleware.GetUserID(c))
	if err != nil {
		h.fail(c, err)
		return
	}
	response.Success(c, t)
}

// DeleteType
// @Summary      Delete a gear type that has no items and no rental history
// @Tags         Gear
// @Produce      json
// @Security     BearerAuth
// @Param        id  path  string  true  "Type ID"
// @Success      200  {object}  response.Response
// @Failure      409  {object}  response.Response
// @Router       /api/gear/types/{id} [delete]
func (h *GearHandler) DeleteType(c *gin.Context) {
	if err := h.svc.DeleteType(c.Param("id"), middleware.GetUserID(c)); err != nil {
		h.fail(c, err)
		return
	}
	response.Success(c, nil)
}

// ListItems
// @Summary      Every gear item with its type and current rental
// @Tags         Gear
// @Produce      json
// @Security     BearerAuth
// @Success      200  {object}  response.Response{data=[]service.GearItemRow}
// @Router       /api/gear/items [get]
func (h *GearHandler) ListItems(c *gin.Context) {
	rows, err := h.svc.ListItems()
	if err != nil {
		response.InternalError(c, "Không tải được danh sách gear", err)
		return
	}
	response.Success(c, rows)
}

// CreateItems
// @Summary      Add gear items of one type
// @Description  One item per code; all of them or none
// @Tags         Gear
// @Accept       json
// @Produce      json
// @Security     BearerAuth
// @Param        body  body  service.CreateGearItemsRequest  true  "Items"
// @Success      201  {object}  response.Response{data=[]model.GearItem}
// @Failure      400  {object}  response.Response
// @Router       /api/gear/items [post]
func (h *GearHandler) CreateItems(c *gin.Context) {
	var req service.CreateGearItemsRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		handleValidationError(c, err)
		return
	}
	items, err := h.svc.CreateItems(req, middleware.GetUserID(c))
	if err != nil {
		h.fail(c, err)
		return
	}
	response.Created(c, items)
}

// UpdateItem
// @Summary      Update a gear item
// @Description  Status and type cannot change while the item is rented out
// @Tags         Gear
// @Accept       json
// @Produce      json
// @Security     BearerAuth
// @Param        id    path  string                         true  "Item ID"
// @Param        body  body  service.UpdateGearItemRequest  true  "Item"
// @Success      200  {object}  response.Response{data=model.GearItem}
// @Failure      400  {object}  response.Response
// @Router       /api/gear/items/{id} [put]
func (h *GearHandler) UpdateItem(c *gin.Context) {
	var req service.UpdateGearItemRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		handleValidationError(c, err)
		return
	}
	item, err := h.svc.UpdateItem(c.Param("id"), req, middleware.GetUserID(c))
	if err != nil {
		h.fail(c, err)
		return
	}
	response.Success(c, item)
}

// DeleteItem
// @Summary      Delete a gear item that was never rented
// @Tags         Gear
// @Produce      json
// @Security     BearerAuth
// @Param        id  path  string  true  "Item ID"
// @Success      200  {object}  response.Response
// @Failure      409  {object}  response.Response
// @Router       /api/gear/items/{id} [delete]
func (h *GearHandler) DeleteItem(c *gin.Context) {
	if err := h.svc.DeleteItem(c.Param("id"), middleware.GetUserID(c)); err != nil {
		h.fail(c, err)
		return
	}
	response.Success(c, nil)
}

// gearRentalPage: một trang như response.Paginated, kèm tổng tiền của mọi lượt khớp bộ lọc.
type gearRentalPage struct {
	response.PaginatedData
	Totals *service.GearRentalTotals `json:"totals"`
}

// ListRentals
// @Summary      Gear rentals
// @Tags         Gear
// @Produce      json
// @Security     BearerAuth
// @Param        status      query  string  false  "active | returned | lost | cancelled"
// @Param        member_id   query  string  false  "Member ID"
// @Param        machine_id  query  string  false  "Machine ID"
// @Param        item_id     query  string  false  "Item ID"
// @Param        type_id     query  string  false  "Type ID"
// @Param        date_from   query  string  false  "YYYY-MM-DD, by hand-over time"
// @Param        date_to     query  string  false  "YYYY-MM-DD"
// @Param        search      query  string  false  "Item code, type, member, machine, order code"
// @Success      200  {object}  response.Response{data=gearRentalPage}
// @Router       /api/gear/rentals [get]
func (h *GearHandler) ListRentals(c *gin.Context) {
	var f service.GearRentalFilter
	if err := c.ShouldBindQuery(&f); err != nil {
		handleValidationError(c, err)
		return
	}
	if err := f.Validate(); err != nil {
		response.BadRequest(c, err.Error())
		return
	}
	params := pagination.GetParams(c)
	rows, totals, err := h.svc.ListRentals(f, *params)
	if err != nil {
		response.InternalError(c, "Không tải được lượt thuê gear", err)
		return
	}
	response.Success(c, gearRentalPage{
		PaginatedData: response.PaginatedData{Items: rows, Total: totals.Count, Page: params.Page, PageSize: params.PageSize},
		Totals:        totals,
	})
}

// GetRental
// @Summary      One gear rental with the fee up to now
// @Tags         Gear
// @Produce      json
// @Security     BearerAuth
// @Param        id  path  string  true  "Rental ID"
// @Success      200  {object}  response.Response{data=service.GearRentalRow}
// @Failure      404  {object}  response.Response
// @Router       /api/gear/rentals/{id} [get]
func (h *GearHandler) GetRental(c *gin.Context) {
	row, err := h.svc.GetRental(c.Param("id"))
	if err != nil {
		h.fail(c, err)
		return
	}
	response.Success(c, row)
}

// Handover
// @Summary      Hand a gear item to a member
// @Description  Per-use types create the rental order right away (confirmed, waiting for payment)
// @Tags         Gear
// @Accept       json
// @Produce      json
// @Security     BearerAuth
// @Param        body  body  service.HandoverGearRequest  true  "Hand-over"
// @Success      201  {object}  response.Response{data=service.GearRentalRow}
// @Failure      400  {object}  response.Response
// @Failure      409  {object}  response.Response  "idempotency key already used"
// @Router       /api/gear/rentals [post]
func (h *GearHandler) Handover(c *gin.Context) {
	var req service.HandoverGearRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		handleValidationError(c, err)
		return
	}
	row, err := h.svc.Handover(req, middleware.GetUserID(c))
	if err != nil {
		h.fail(c, err)
		return
	}
	response.Created(c, row)
}

// Return
// @Summary      Take a gear item back
// @Description  Charges the hourly fee and the replacement value when broken or lost. Changing either amount needs gear.waive
// @Tags         Gear
// @Accept       json
// @Produce      json
// @Security     BearerAuth
// @Param        id    path  string                     true  "Rental ID"
// @Param        body  body  service.ReturnGearRequest  true  "Return"
// @Success      200  {object}  response.Response{data=service.GearRentalRow}
// @Failure      400  {object}  response.Response
// @Failure      403  {object}  response.Response
// @Router       /api/gear/rentals/{id}/return [post]
func (h *GearHandler) Return(c *gin.Context) {
	var req service.ReturnGearRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		handleValidationError(c, err)
		return
	}
	row, err := h.svc.Return(c.Param("id"), req, middleware.GetUserID(c), middleware.HasPermission(c, "gear.waive"))
	if err != nil {
		h.fail(c, err)
		return
	}
	response.Success(c, row)
}

// Cancel
// @Summary      Cancel a mistaken hand-over
// @Description  Within 10 minutes; later it needs gear.waive. The unpaid rental order is cancelled with it
// @Tags         Gear
// @Accept       json
// @Produce      json
// @Security     BearerAuth
// @Param        id    path  string                     true  "Rental ID"
// @Param        body  body  service.CancelGearRequest  true  "Reason"
// @Success      200  {object}  response.Response{data=service.GearRentalRow}
// @Failure      400  {object}  response.Response
// @Failure      403  {object}  response.Response
// @Router       /api/gear/rentals/{id}/cancel [post]
func (h *GearHandler) Cancel(c *gin.Context) {
	var req service.CancelGearRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		handleValidationError(c, err)
		return
	}
	row, err := h.svc.Cancel(c.Param("id"), req, middleware.GetUserID(c), middleware.HasPermission(c, "gear.waive"))
	if err != nil {
		h.fail(c, err)
		return
	}
	response.Success(c, row)
}
