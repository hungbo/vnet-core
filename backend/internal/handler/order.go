package handler

import (
	"github.com/gin-gonic/gin"
	"github.com/vnet/core/internal/middleware"
	"github.com/vnet/core/internal/service"
	"github.com/vnet/core/pkg/jwt"
	"github.com/vnet/core/pkg/pagination"
	"github.com/vnet/core/pkg/response"
)

type OrderHandler struct {
	svc *service.OrderService
}

func NewOrderHandler(svc *service.OrderService) *OrderHandler {
	return &OrderHandler{svc: svc}
}

// @Summary List orders
// @Description Get a paginated list of orders for the current store
// @Tags Orders
// @Accept json
// @Produce json
// @Security BearerAuth
// @Param page query int false "Page number"
// @Param page_size query int false "Page size"
// @Param status query string false "pending | confirmed | completed | cancelled (empty = all)"
// @Param date_from query string false "Created on or after this day, YYYY-MM-DD (Vietnam time)"
// @Param date_to query string false "Created on or before this day, YYYY-MM-DD (Vietnam time)"
// @Param sort query string false "Column to sort by (order_code, status, order_type, total_amount, discount_amount, final_amount, payment_method, created_at, completed_at); default newest first"
// @Param order query string false "asc | desc"
// @Success 200 {object} response.Response{data=response.PaginatedData{data=[]service.OrderResponse}}
// @Failure 400 {object} response.Response
// @Failure 500 {object} response.Response
// @Router /orders [get]
func (h *OrderHandler) List(c *gin.Context) {
	f := service.OrderListFilter{
		Status:   c.Query("status"),
		DateFrom: c.Query("date_from"),
		DateTo:   c.Query("date_to"),
	}
	switch f.Status {
	case "", "pending", "confirmed", "completed", "cancelled":
	default:
		response.BadRequest(c, "status chỉ nhận pending, confirmed, completed hoặc cancelled")
		return
	}
	params := pagination.GetParams(c)
	result, total, page, pageSize, err := h.svc.List(f, *params)
	if err != nil {
		response.InternalError(c, "Failed to fetch orders", err)
		return
	}
	response.Paginated(c, result, total, page, pageSize)
}

// @Summary List a member's orders
// @Description Orders placed by one member, newest first. The desktop client uses it to show the signed-in member their own orders.
// @Tags Orders
// @Produce json
// @Security BearerAuth
// @Param id path string true "Member ID"
// @Param page query int false "Page number"
// @Param page_size query int false "Page size"
// @Success 200 {object} response.Response{data=response.PaginatedData{items=[]service.OrderResponse}}
// @Router /members/{id}/orders [get]
func (h *OrderHandler) ListByMember(c *gin.Context) {
	params := pagination.GetParams(c)
	result, total, page, pageSize, err := h.svc.ListByMember(c.Param("id"), *params)
	if err != nil {
		response.InternalError(c, "Failed to fetch orders", err)
		return
	}
	response.Paginated(c, result, total, page, pageSize)
}

// @Summary List open orders of a machine
// @Description Unpaid (pending/confirmed) product orders counted for a machine — the same ones that colour it on the dashboard, even after the customer left
// @Tags Orders
// @Produce json
// @Security BearerAuth
// @Param id path string true "Machine ID"
// @Param page query int false "Page number"
// @Param page_size query int false "Page size"
// @Success 200 {object} response.Response{data=response.PaginatedData{items=[]service.OrderResponse}}
// @Router /machines/{id}/open-orders [get]
func (h *OrderHandler) ListOpenByMachine(c *gin.Context) {
	params := pagination.GetParams(c)
	result, total, page, pageSize, err := h.svc.ListOpenByMachine(c.Param("id"), *params)
	if err != nil {
		response.InternalError(c, "Failed to fetch orders", err)
		return
	}
	response.Paginated(c, result, total, page, pageSize)
}

// @Summary Get order by ID
// @Description Get a single order by its ID
// @Tags Orders
// @Accept json
// @Produce json
// @Security BearerAuth
// @Param id path string true "Order ID"
// @Success 200 {object} response.Response{data=service.OrderResponse}
// @Failure 404 {object} response.Response
// @Router /orders/{id} [get]
func (h *OrderHandler) GetByID(c *gin.Context) {
	id := c.Param("id")
	order, err := h.svc.GetByID(id)
	if err != nil {
		response.NotFound(c, err.Error())
		return
	}
	response.Success(c, order)
}

// @Summary Create a new order
// @Description Create a new order for the current store
// @Tags Orders
// @Accept json
// @Produce json
// @Security BearerAuth
// @Param body body service.CreateOrderRequest true "Order data"
// @Success 201 {object} response.Response{data=service.OrderResponse}
// @Failure 400 {object} response.Response
// @Router /orders [post]
func (h *OrderHandler) Create(c *gin.Context) {
	var req service.CreateOrderRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		handleValidationError(c, err)
		return
	}
	userID := middleware.GetUserID(c)
	// Hội viên chỉ gọi món cho chính mình. member_id trong thân yêu cầu do máy
	// trạm tự khai; nhận nó thì khách tạo được đơn đứng tên người khác, và quầy
	// thu bằng "Số dư" là trừ ví người kia.
	if middleware.GetKind(c) != jwt.KindStaff {
		req.MemberID = userID
	}
	result, err := h.svc.Create(req, userID)
	if err != nil {
		response.BadRequest(c, err.Error())
		return
	}
	response.Created(c, result)
}

// @Summary Update an order
// @Description Update an existing order by ID
// @Tags Orders
// @Accept json
// @Produce json
// @Security BearerAuth
// @Param id path string true "Order ID"
// @Param body body service.UpdateOrderRequest true "Order update data"
// @Success 200 {object} response.Response{data=service.OrderResponse}
// @Failure 400 {object} response.Response
// @Router /orders/{id} [put]
func (h *OrderHandler) Update(c *gin.Context) {
	id := c.Param("id")
	var req service.UpdateOrderRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		handleValidationError(c, err)
		return
	}
	result, err := h.svc.Update(id, req, middleware.GetUserID(c))
	if err != nil {
		handleCreateError(c, err)
		return
	}
	response.Success(c, result)
}

// @Summary Delete an order
// @Description Delete an order by ID
// @Tags Orders
// @Accept json
// @Produce json
// @Security BearerAuth
// @Param id path string true "Order ID"
// @Success 200 {object} response.Response
// @Failure 400 {object} response.Response
// @Failure 409 {object} response.Response "còn dữ liệu phụ thuộc"
// @Router /orders/{id} [delete]
func (h *OrderHandler) Delete(c *gin.Context) {
	id := c.Param("id")
	if err := h.svc.Delete(id); err != nil {
		handleDeleteError(c, err)
		return
	}
	response.Success(c, nil)
}

// @Summary Batch delete orders
// @Description Delete multiple orders by IDs
// @Tags Orders
// @Accept json
// @Produce json
// @Security BearerAuth
// @Param body body object true "Batch delete request"
// @Success 200 {object} response.Response
// @Failure 400 {object} response.Response
// @Failure 409 {object} response.Response "còn dữ liệu phụ thuộc"
// @Router /orders/batch-delete [delete]
func (h *OrderHandler) BatchDelete(c *gin.Context) {
	var body struct {
		IDs []string `json:"ids"`
	}
	if err := c.ShouldBindJSON(&body); err != nil {
		handleValidationError(c, err)
		return
	}
	if err := h.svc.BatchDelete(body.IDs); err != nil {
		handleDeleteError(c, err)
		return
	}
	response.Success(c, nil)
}

// @Summary Create topup order
// @Description Create a topup order that admin will approve
// @Tags Orders
// @Accept json
// @Produce json
// @Security BearerAuth
// @Param body body service.CreateTopupOrderRequest true "Topup data"
// @Success 201 {object} response.Response{data=service.OrderResponse}
// @Failure 400 {object} response.Response
// @Router /orders/topup-request [post]
func (h *OrderHandler) CreateTopup(c *gin.Context) {
	var req service.CreateTopupOrderRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		handleValidationError(c, err)
		return
	}
	userID := middleware.GetUserID(c)
	// Như Create: hội viên chỉ xin nạp cho chính mình.
	if middleware.GetKind(c) != jwt.KindStaff {
		req.MemberID = userID
	}
	result, err := h.svc.CreateTopupOrder(req, userID)
	if err != nil {
		response.BadRequest(c, err.Error())
		return
	}
	response.Created(c, result)
}

// @Summary Update order status
// @Description Update the status of an order
// @Tags Orders
// @Accept json
// @Produce json
// @Security BearerAuth
// @Param id path string true "Order ID"
// @Param body body service.UpdateStatusRequest true "Status update data"
// @Success 200 {object} response.Response{data=service.OrderResponse}
// @Failure 400 {object} response.Response
// @Failure 403 {object} response.Response "confirmed needs orders.confirm, cancelled needs orders.cancel, completed of a product order needs orders.pay"
// @Router /orders/{id}/status [patch]
func (h *OrderHandler) UpdateStatus(c *gin.Context) {
	id := c.Param("id")
	userID := middleware.GetUserID(c)
	var req service.UpdateStatusRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		handleValidationError(c, err)
		return
	}
	code, err := h.svc.QuyenDoiTrangThai(id, req.Status)
	if err != nil {
		response.BadRequest(c, err.Error())
		return
	}
	if !middleware.HasPermission(c, code) {
		response.Forbidden(c, "Insufficient permissions")
		return
	}
	result, err := h.svc.UpdateStatus(id, userID, req)
	if err != nil {
		response.BadRequest(c, err.Error())
		return
	}
	response.Success(c, result)
}

// @Summary Split an order
// @Description Split an order into multiple orders
// @Tags Orders
// @Accept json
// @Produce json
// @Security BearerAuth
// @Param id path string true "Order ID"
// @Param body body service.SplitOrderRequest true "Split order data"
// @Success 201 {object} response.Response{data=[]service.OrderResponse}
// @Failure 400 {object} response.Response
// @Router /orders/{id}/split [post]
func (h *OrderHandler) Split(c *gin.Context) {
	id := c.Param("id")
	var req service.SplitOrderRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		handleValidationError(c, err)
		return
	}
	result, err := h.svc.Split(id, req)
	if err != nil {
		response.BadRequest(c, err.Error())
		return
	}
	response.Created(c, result)
}

// @Summary Pay an order
// @Description Process payment for an order
// @Tags Orders
// @Accept json
// @Produce json
// @Security BearerAuth
// @Param id path string true "Order ID"
// @Param body body service.PayRequest true "Payment data"
// @Success 200 {object} response.Response{data=service.PaymentResponse}
// @Failure 400 {object} response.Response
// @Router /orders/{id}/pay [post]
func (h *OrderHandler) Pay(c *gin.Context) {
	id := c.Param("id")
	var req service.PayRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		handleValidationError(c, err)
		return
	}
	result, err := h.svc.Pay(id, req, middleware.GetUserID(c))
	if err != nil {
		response.BadRequest(c, err.Error())
		return
	}
	response.Success(c, result)
}

// UpdateItemStatus
// @Summary Đổi trạng thái một món trong đơn
// @Description Luồng bếp: pending → preparing → ready → served
// @Tags Orders
// @Accept json
// @Produce json
// @Security BearerAuth
// @Param id path string true "Order ID"
// @Param itemId path string true "Order item ID"
// @Param request body service.UpdateItemStatusRequest true "Trạng thái mới"
// @Success 200 {object} response.Response{data=service.OrderItemResponse}
// @Failure 400 {object} response.Response
// @Router /orders/{id}/items/{itemId}/status [post]
func (h *OrderHandler) UpdateItemStatus(c *gin.Context) {
	var req service.UpdateItemStatusRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		handleValidationError(c, err)
		return
	}
	result, err := h.svc.UpdateItemStatus(c.Param("id"), c.Param("itemId"), req.Status, middleware.GetUserID(c))
	if err != nil {
		response.BadRequest(c, err.Error())
		return
	}
	response.Success(c, result)
}
