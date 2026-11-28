package handler

import (
	"errors"
	"fmt"
	"math"
	"net/http"
	"strconv"

	"github.com/gin-gonic/gin"
	"github.com/vnet/core/internal/middleware"
	"github.com/vnet/core/internal/service"
	"github.com/vnet/core/pkg/jwt"
	"github.com/vnet/core/pkg/pagination"
	"github.com/vnet/core/pkg/response"
)

type QRPayHandler struct {
	svc *service.QRPayService
	// Chặn dò mật khẩu ở màn hình khoá (nạp vào tài khoản có sẵn). Dùng chung bộ đếm
	// với đăng nhập; nil (test) thì không chặn.
	throttle *loginThrottle
}

func (h *QRPayHandler) WithThrottle(t *loginThrottle) *QRPayHandler {
	h.throttle = t
	return h
}

func NewQRPayHandler(svc *service.QRPayService) *QRPayHandler {
	return &QRPayHandler{svc: svc}
}

// Service cho main.go chạy việc quét mã hết hạn mỗi phút.
func (h *QRPayHandler) Service() *service.QRPayService { return h.svc }

// @Summary QR top-up status
// @Description Nạp QR có dùng được không: đã bật, đã cài tài khoản, đang đọc được giao dịch từ Hub
// @Tags QR
// @Produce json
// @Success 200 {object} response.Response{data=service.QRStatus}
// @Router /api/qr/status [get]
// @Security BearerAuth
func (h *QRPayHandler) Status(c *gin.Context) {
	response.Success(c, h.svc.Status())
}

// @Summary Create a QR top-up for yourself
// @Description Hội viên (máy trạm) xin nạp bằng QR: tạo đơn nạp chờ + mã VietQR
// @Tags QR
// @Accept json
// @Produce json
// @Param body body service.CreateQRTopupRequest true "amount, machine_code (member_id bỏ qua)"
// @Success 201 {object} response.Response{data=service.QRTopupResponse}
// @Failure 400 {object} response.Response
// @Router /api/qr/topup-request [post]
// @Security BearerAuth
func (h *QRPayHandler) CreateForSelf(c *gin.Context) {
	if middleware.GetKind(c) != jwt.KindMember {
		response.Forbidden(c, "Chỉ hội viên tự nạp được")
		return
	}
	var req service.CreateQRTopupRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		handleValidationError(c, err)
		return
	}
	req.MemberID = middleware.GetUserID(c)
	h.create(c, req)
}

// @Summary Create a QR top-up for a member (counter)
// @Description Quầy tạo mã QR nạp tiền cho một hội viên
// @Tags QR
// @Accept json
// @Produce json
// @Param body body service.CreateQRTopupRequest true "member_id, amount"
// @Success 201 {object} response.Response{data=service.QRTopupResponse}
// @Failure 400 {object} response.Response
// @Router /api/qr/topups [post]
// @Security BearerAuth
func (h *QRPayHandler) CreateForMember(c *gin.Context) {
	var req service.CreateQRTopupRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		handleValidationError(c, err)
		return
	}
	h.create(c, req)
}

func (h *QRPayHandler) create(c *gin.Context, req service.CreateQRTopupRequest) {
	res, err := h.svc.CreateTopup(req, middleware.GetUserID(c))
	if err != nil {
		response.BadRequest(c, err.Error())
		return
	}
	response.Created(c, res)
}

// @Summary Pay a confirmed order by QR (member)
// @Description Hội viên trả bằng QR một đơn món của chính mình đã xác nhận mà chưa thanh toán. Số tiền lấy từ đơn; đơn đang có mã còn hạn thì trả lại mã đó. Huỷ hay hết hạn mã không huỷ đơn
// @Tags QR
// @Produce json
// @Param id path string true "Order ID"
// @Success 200 {object} response.Response{data=service.QRTopupResponse}
// @Failure 400 {object} response.Response
// @Router /api/qr/orders/{id}/pay [post]
// @Security BearerAuth
func (h *QRPayHandler) PayOrder(c *gin.Context) {
	if middleware.GetKind(c) != jwt.KindMember {
		response.Forbidden(c, "Chỉ hội viên tự trả được")
		return
	}
	res, err := h.svc.PayOrder(c.Param("id"), middleware.GetUserID(c))
	if err != nil {
		response.BadRequest(c, err.Error())
		return
	}
	response.Success(c, res)
}

// ownRequest: hội viên chỉ xem/huỷ được mã của chính mình.
func (h *QRPayHandler) ownRequest(c *gin.Context) (string, bool) {
	r, err := h.svc.GetRequest(c.Param("id"))
	if err != nil {
		response.NotFound(c, err.Error())
		return "", false
	}
	if middleware.GetKind(c) != jwt.KindStaff && (r.MemberID == nil || *r.MemberID != middleware.GetUserID(c)) {
		response.Forbidden(c, "Access denied")
		return "", false
	}
	return r.ID, true
}

// @Summary QR top-up request status
// @Tags QR
// @Produce json
// @Param id path string true "Request ID"
// @Success 200 {object} response.Response{data=model.QRRequest}
// @Router /api/qr/requests/{id} [get]
// @Security BearerAuth
func (h *QRPayHandler) GetRequest(c *gin.Context) {
	id, ok := h.ownRequest(c)
	if !ok {
		return
	}
	r, _ := h.svc.GetRequest(id)
	response.Success(c, r)
}

// @Summary Cancel a QR top-up request
// @Description Khách đóng hộp QR trước khi chuyển: huỷ mã và đơn nạp
// @Tags QR
// @Produce json
// @Param id path string true "Request ID"
// @Success 200 {object} response.Response
// @Failure 400 {object} response.Response
// @Router /api/qr/requests/{id}/cancel [post]
// @Security BearerAuth
func (h *QRPayHandler) CancelRequest(c *gin.Context) {
	id, ok := h.ownRequest(c)
	if !ok {
		return
	}
	if err := h.svc.Cancel(id, middleware.GetUserID(c)); err != nil {
		response.BadRequest(c, err.Error())
		return
	}
	response.Success(c, nil)
}

// --- Trang "Tiền vào" ---------------------------------------------------------

// @Summary Bank notifications ("Tiền vào")
// @Tags QR
// @Produce json
// @Param date_from query string false "YYYY-MM-DD"
// @Param date_to query string false "YYYY-MM-DD"
// @Param status query string false "matched | suggested | amount_mismatch | unmatched | assigned | ignored | unparsed"
// @Param search query string false "Nội dung, mã nạp, hội viên"
// @Param page query int false "Trang"
// @Param page_size query int false "Số dòng"
// @Success 200 {object} response.Response{data=bankNotificationPage}
// @Router /api/bank-notifications [get]
// @Security BearerAuth
func (h *QRPayHandler) List(c *gin.Context) {
	var f service.BankNotificationFilter
	if err := c.ShouldBindQuery(&f); err != nil {
		handleValidationError(c, err)
		return
	}
	params := pagination.GetParams(c)
	rows, total, totalIn, err := h.svc.List(f, *params)
	if err != nil {
		response.InternalError(c, "Không tải được danh sách tiền vào", err)
		return
	}
	response.Success(c, bankNotificationPage{
		PaginatedData: response.PaginatedData{Items: rows, Total: total, Page: params.Page, PageSize: params.PageSize},
		TotalIn:       totalIn,
	})
}

// bankNotificationPage: một trang như response.Paginated, kèm tổng tiền vào của
// mọi dòng khớp bộ lọc.
type bankNotificationPage struct {
	response.PaginatedData
	TotalIn int64 `json:"total_in"`
}

// @Summary QR codes created (log)
// @Description Nhật ký mã QR đã tạo: lúc tạo, lúc tiền vào, và mất bao lâu (duration_seconds)
// @Tags QR
// @Produce json
// @Param date_from query string false "YYYY-MM-DD (theo lúc tạo)"
// @Param date_to query string false "YYYY-MM-DD"
// @Param status query string false "pending | paid | expired | cancelled"
// @Param search query string false "Mã nạp, mã đơn, hội viên"
// @Param page query int false "Trang"
// @Param page_size query int false "Số dòng"
// @Success 200 {object} response.Response{data=pagination.Result}
// @Router /api/qr/requests [get]
// @Security BearerAuth
func (h *QRPayHandler) ListRequests(c *gin.Context) {
	var f service.QRRequestFilter
	if err := c.ShouldBindQuery(&f); err != nil {
		handleValidationError(c, err)
		return
	}
	params := pagination.GetParams(c)
	rows, total, err := h.svc.ListRequests(f, *params)
	if err != nil {
		response.InternalError(c, "Không tải được nhật ký mã QR", err)
		return
	}
	response.Paginated(c, rows, total, params.Page, params.PageSize)
}

// @Summary Confirm a suggested bank notification
// @Tags QR
// @Produce json
// @Param id path string true "Notification ID"
// @Success 200 {object} response.Response
// @Router /api/bank-notifications/{id}/confirm [post]
// @Security BearerAuth
func (h *QRPayHandler) Confirm(c *gin.Context) {
	if err := h.svc.Confirm(c.Param("id"), middleware.GetUserID(c)); err != nil {
		response.BadRequest(c, err.Error())
		return
	}
	response.Success(c, nil)
}

type qrAssignRequest struct {
	MemberID string `json:"member_id" binding:"required"`
}

// @Summary Credit an unmatched bank notification to a member
// @Tags QR
// @Accept json
// @Produce json
// @Param id path string true "Notification ID"
// @Param body body qrAssignRequest true "Hội viên"
// @Success 200 {object} response.Response
// @Router /api/bank-notifications/{id}/assign [post]
// @Security BearerAuth
func (h *QRPayHandler) Assign(c *gin.Context) {
	var req qrAssignRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		handleValidationError(c, err)
		return
	}
	if err := h.svc.Assign(c.Param("id"), req.MemberID, middleware.GetUserID(c)); err != nil {
		response.BadRequest(c, err.Error())
		return
	}
	response.Success(c, nil)
}

type qrIgnoreRequest struct {
	Note string `json:"note"`
}

// @Summary Ignore a bank notification
// @Tags QR
// @Accept json
// @Produce json
// @Param id path string true "Notification ID"
// @Param body body qrIgnoreRequest false "Ghi chú"
// @Success 200 {object} response.Response
// @Router /api/bank-notifications/{id}/ignore [post]
// @Security BearerAuth
func (h *QRPayHandler) Ignore(c *gin.Context) {
	var req qrIgnoreRequest
	_ = c.ShouldBindJSON(&req)
	if err := h.svc.Ignore(c.Param("id"), middleware.GetUserID(c), req.Note); err != nil {
		response.BadRequest(c, err.Error())
		return
	}
	response.Success(c, nil)
}

// @Summary Delete a bank notification (not for credited ones)
// @Tags QR
// @Produce json
// @Param id path string true "Notification ID"
// @Success 200 {object} response.Response
// @Router /api/bank-notifications/{id} [delete]
// @Security BearerAuth
func (h *QRPayHandler) DeleteNotification(c *gin.Context) {
	if err := h.svc.DeleteNotification(c.Param("id"), middleware.GetUserID(c)); err != nil {
		response.BadRequest(c, err.Error())
		return
	}
	response.Success(c, nil)
}

// --- Màn hình khoá (chưa đăng nhập) và hội viên tự mua combo --------------------

func kioskError(c *gin.Context, err error) {
	switch {
	case errors.Is(err, service.ErrKioskMayLa):
		response.Forbidden(c, err.Error())
	case errors.Is(err, service.ErrKioskKhongThay):
		response.NotFound(c, err.Error())
	default:
		response.BadRequest(c, err.Error())
	}
}

// @Summary Lock-screen QR options
// @Description Màn hình khoá máy trạm (chưa đăng nhập) hỏi có nạp/mua combo bằng QR được không, mệnh giá nạp và các gói mua được ngay trên máy này. Phải gọi từ đúng IP của máy
// @Tags QR
// @Produce json
// @Param machine_code query string true "Mã máy"
// @Success 200 {object} response.Response{data=service.KioskOptions}
// @Failure 403 {object} response.Response
// @Router /api/kiosk/qr-options [get]
func (h *QRPayHandler) KioskOptions(c *gin.Context) {
	res, err := h.svc.KioskOptions(c.Query("machine_code"), c.RemoteIP())
	if err != nil {
		kioskError(c, err)
		return
	}
	response.Success(c, res)
}

// @Summary Lock-screen QR: create
// @Description Tạo mã QR nạp tiền hoặc mua combo từ màn hình khoá. Có tài khoản thì gửi username + password (kiểm như đăng nhập); bỏ trống cả hai là khách mới — tài khoản tạo lúc tiền về, mật khẩu trả một lần ở new_password. claim_token chỉ trả một lần, dùng để hỏi trạng thái và huỷ
// @Tags QR
// @Accept json
// @Produce json
// @Param body body service.KioskQRRequest true "machine_code, kind (topup|combo), amount | combo_id, username, password"
// @Success 201 {object} response.Response{data=service.KioskQRResponse}
// @Failure 400 {object} response.Response
// @Failure 403 {object} response.Response
// @Failure 429 {object} response.Response
// @Router /api/kiosk/qr [post]
func (h *QRPayHandler) KioskCreate(c *gin.Context) {
	var req service.KioskQRRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		handleValidationError(c, err)
		return
	}
	key := ""
	if h.throttle != nil && req.Username != "" {
		key = loginKey(req.Username, c.RemoteIP())
		if wait, ok := h.throttle.begin(key); !ok {
			c.Header("Retry-After", strconv.Itoa(int(math.Ceil(wait.Seconds()))))
			response.Error(c, http.StatusTooManyRequests,
				fmt.Sprintf("Đăng nhập sai quá nhiều lần — thử lại sau %d phút", int(math.Ceil(wait.Minutes()))))
			return
		}
	}
	res, err := h.svc.KioskCreate(req, c.RemoteIP())
	// Như settleLogin: chỉ gõ sai (hay tài khoản đang bị khoá vì gõ sai) mới giữ lượt.
	if key != "" && !errors.Is(err, service.ErrBadCredentials) && !service.IsLoginLocked(err) {
		h.throttle.clear(key)
	}
	if err != nil {
		kioskError(c, err)
		return
	}
	response.Created(c, res)
}

// @Summary Lock-screen QR: status
// @Description Màn hình khoá hỏi trạng thái mã (nó chưa có WebSocket). username là tài khoản để đăng nhập sau khi trả (khách mới thì chỉ có khi đã trả)
// @Tags QR
// @Produce json
// @Param id path string true "QR request ID"
// @Param machine_code query string true "Mã máy"
// @Param token query string true "claim_token lúc tạo mã"
// @Success 200 {object} response.Response{data=service.KioskQRStatus}
// @Failure 404 {object} response.Response
// @Router /api/kiosk/qr/{id} [get]
func (h *QRPayHandler) KioskStatus(c *gin.Context) {
	res, err := h.svc.KioskStatus(c.Param("id"), c.Query("machine_code"), c.Query("token"), c.RemoteIP())
	if err != nil {
		kioskError(c, err)
		return
	}
	response.Success(c, res)
}

type kioskCancelRequest struct {
	MachineCode string `json:"machine_code" binding:"required"`
	Token       string `json:"token" binding:"required"`
}

// @Summary Lock-screen QR: cancel
// @Description Khách đóng mã QR ở màn hình khoá. Chỉ huỷ được khi tiền chưa về
// @Tags QR
// @Accept json
// @Produce json
// @Param id path string true "QR request ID"
// @Param body body handler.kioskCancelRequest true "machine_code, token"
// @Success 200 {object} response.Response
// @Failure 400 {object} response.Response
// @Router /api/kiosk/qr/{id}/cancel [post]
func (h *QRPayHandler) KioskCancel(c *gin.Context) {
	var req kioskCancelRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		handleValidationError(c, err)
		return
	}
	if err := h.svc.KioskCancel(c.Param("id"), req.MachineCode, req.Token, c.RemoteIP()); err != nil {
		kioskError(c, err)
		return
	}
	response.Success(c, nil)
}

// @Summary Combos a member can buy by QR here
// @Description Gói hội viên đang chơi mua được bằng QR ngay trên máy này
// @Tags QR
// @Produce json
// @Param machine_code query string true "Mã máy"
// @Success 200 {object} response.Response{data=service.KioskOptions}
// @Router /api/qr/combos [get]
// @Security BearerAuth
func (h *QRPayHandler) MemberCombos(c *gin.Context) {
	if middleware.GetKind(c) != jwt.KindMember {
		response.Forbidden(c, "Chỉ hội viên tự mua được")
		return
	}
	res, err := h.svc.MemberCombos(c.Query("machine_code"))
	if err != nil {
		response.BadRequest(c, err.Error())
		return
	}
	response.Success(c, res)
}

type buyComboRequest struct {
	MachineCode string `json:"machine_code" binding:"required"`
}

// @Summary Buy a combo by QR (member)
// @Description Hội viên đang chơi xin mã QR mua một gói. Tiền về thì gói được bán và phiên đang chạy trên máy này chuyển ngay sang gói
// @Tags QR
// @Accept json
// @Produce json
// @Param id path string true "Combo ID"
// @Param body body handler.buyComboRequest true "machine_code"
// @Success 200 {object} response.Response{data=service.QRTopupResponse}
// @Failure 400 {object} response.Response
// @Router /api/qr/combos/{id} [post]
// @Security BearerAuth
func (h *QRPayHandler) BuyCombo(c *gin.Context) {
	if middleware.GetKind(c) != jwt.KindMember {
		response.Forbidden(c, "Chỉ hội viên tự mua được")
		return
	}
	var req buyComboRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		handleValidationError(c, err)
		return
	}
	res, err := h.svc.BuyCombo(c.Param("id"), middleware.GetUserID(c), req.MachineCode)
	if err != nil {
		response.BadRequest(c, err.Error())
		return
	}
	response.Success(c, res)
}
