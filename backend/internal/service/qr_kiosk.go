package service

import (
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"strings"
	"time"

	"github.com/vnet/core/internal/model"
	"github.com/vnet/core/pkg/utils"
)

// Mua bằng QR không qua quầy: nạp tiền hay mua combo ngay ở màn hình khoá máy trạm (chưa
// đăng nhập), và hội viên đang chơi tự mua combo. Tiền về (bank_sync.go → match →
// payRequest) là xong; tự duyệt đang bật thì không ai phải bấm gì.
//
// Màn hình khoá không có token. Mỗi mã xin từ đó mang một chuỗi bí mật (claim token) chỉ
// máy xin giữ; máy chủ lưu bản băm, hỏi trạng thái hay huỷ phải đưa đúng chuỗi đó, từ
// đúng máy đó. Trả xong thì máy trạm đăng nhập bằng đường thường (tên + mật khẩu): khách
// có tài khoản thì máy trạm giữ mật khẩu vừa gõ; khách mới thì máy chủ sinh mật khẩu lúc
// tạo mã, đưa bản rõ cho máy xin và chỉ lưu bản băm.

const (
	kioskKindTopup = "topup"
	kioskKindCombo = "combo"
	// Tên tài khoản tạo cho khách mới nạp tiền ở màn hình khoá: khach1, khach2...
	kioskMemberPrefix = "khach"
)

// ErrKioskMayLa: yêu cầu mang mã một máy nhưng không tới từ IP của máy đó. Màn hình khoá
// không đăng nhập, mã máy không phải bí mật: IP là thứ phân biệt máy thật với người khác.
var ErrKioskMayLa = errors.New("yêu cầu không tới từ máy trạm này")

var ErrKioskKhongThay = errors.New("không tìm thấy mã QR")

// WithKiosk nối các dịch vụ mà việc mua không qua quầy cần.
func (s *QRPayService) WithKiosk(combos *ComboService, sessions *SessionService, auth *AuthService) *QRPayService {
	s.combos, s.sessions, s.auth = combos, sessions, auth
	return s
}

// QRCombo là một gói khách mua được ngay lúc này trên máy đang ngồi.
type QRCombo struct {
	ID           string  `json:"id"`
	Name         string  `json:"name"`
	Description  string  `json:"description"`
	Type         string  `json:"type"`
	Price        int64   `json:"price"`
	TotalMinutes int     `json:"total_minutes"`
	SlotStart    *string `json:"slot_start"`
	SlotEnd      *string `json:"slot_end"`
	ValidityDays int     `json:"validity_days"`
}

// mayKiosk: máy đang hỏi (theo mã máy) phải là máy quán đã thêm, và yêu cầu phải tới từ
// đúng IP máy đó báo qua nhịp tim. Máy chưa từng báo IP thì từ chối: không biết IP thật
// của nó thì không phân biệt được nó với người khác trong mạng quán.
func (s *QRPayService) mayKiosk(code, ip string) (*model.Machine, error) {
	if s.auth == nil {
		return nil, errors.New("máy chủ chưa bật mua bằng QR ở màn hình khoá")
	}
	m, err := s.auth.machineForLogin(code)
	if err != nil {
		return nil, err
	}
	if m.IPAddress == "" || ip == "" || m.IPAddress != ip {
		return nil, ErrKioskMayLa
	}
	return m, nil
}

// goiMuaDuoc: gói đang bán, dùng được NGAY trên máy này (nhóm máy, khung giờ, ngày áp
// dụng), giá nằm trong khoảng trả QR được. Kiểm như một lượt mua mới chưa dùng phút nào.
func (s *QRPayService) goiMuaDuoc(c *model.Combo, machine *model.Machine) error {
	moi := model.ComboPurchase{RemainingMinutes: c.TotalMinutes}
	if err := kiemTraGoiDungDuoc(c, &moi, "", utils.VietnamTime()); err != nil {
		return err
	}
	if err := kiemTraNhomMayCuaCombo(s.db, c, machine); err != nil {
		return err
	}
	if c.Price < qrMinAmount || c.Price > qrMaxAmount {
		return fmt.Errorf("gói %s giá %sđ không trả bằng QR được", c.Name, formatMoney(c.Price))
	}
	// Món tặng hết hàng thì lúc tiền về gói không bán được: chặn từ lúc chọn.
	if c.GiftQuantity > 0 && c.GiftProductID != nil && s.combos != nil && s.combos.orders != nil {
		mon, err := timMonTang(s.db, *c.GiftProductID)
		if err != nil {
			return err
		}
		item := model.OrderItem{ProductID: mon.ID, ProductName: mon.Name, Quantity: c.GiftQuantity}
		if _, _, err := s.combos.orders.computeDeductions(nil, []model.OrderItem{item}, stockOpDeduct); err != nil {
			return err
		}
	}
	return nil
}

func (s *QRPayService) combosMuaDuoc(machine *model.Machine) []QRCombo {
	var combos []model.Combo
	if s.db.Where("is_active = ?", true).Order("price, name").Find(&combos).Error != nil {
		return nil
	}
	out := []QRCombo{}
	for i := range combos {
		c := &combos[i]
		if s.goiMuaDuoc(c, machine) != nil {
			continue
		}
		out = append(out, QRCombo{
			ID: c.ID, Name: c.Name, Description: c.Description, Type: c.Type, Price: c.Price,
			TotalMinutes: c.TotalMinutes, SlotStart: c.SlotStart, SlotEnd: c.SlotEnd, ValidityDays: c.ValidityDays,
		})
	}
	return out
}

// menhGiaNap đọc mệnh giá nạp quán đặt (topup.presets), nhận cả {"values": [...]} lẫn
// mảng trần như máy trạm. Không có thì rỗng: máy trạm dùng mệnh giá mặc định của nó.
func (s *QRPayService) menhGiaNap() []int64 {
	raw := strings.TrimSpace(settingsGroup(s.db, "topup")["presets"])
	if raw == "" {
		return []int64{}
	}
	var boc struct {
		Values []int64 `json:"values"`
	}
	if json.Unmarshal([]byte(raw), &boc) == nil && len(boc.Values) > 0 {
		return boc.Values
	}
	var tran []int64
	if json.Unmarshal([]byte(raw), &tran) == nil {
		return tran
	}
	return []int64{}
}

// KioskOptions là những gì màn hình khoá cần để hiện nút mua bằng QR.
type KioskOptions struct {
	Ready        bool      `json:"ready"`
	Reason       string    `json:"reason"`
	AutoConfirm  bool      `json:"auto_confirm"`
	TopupPresets []int64   `json:"topup_presets"`
	Combos       []QRCombo `json:"combos"`
}

func (s *QRPayService) KioskOptions(machineCode, ip string) (*KioskOptions, error) {
	machine, err := s.mayKiosk(machineCode, ip)
	if err != nil {
		return nil, err
	}
	cfg := s.config()
	if reason := s.notReadyReason(cfg); reason != "" {
		return &KioskOptions{Reason: qrNotReadyError(reason).Error(), TopupPresets: []int64{}, Combos: []QRCombo{}}, nil
	}
	return &KioskOptions{
		Ready: true, AutoConfirm: cfg.AutoConfirm, TopupPresets: s.menhGiaNap(), Combos: s.combosMuaDuoc(machine),
	}, nil
}

type KioskQRRequest struct {
	MachineCode string `json:"machine_code" binding:"required"`
	Kind        string `json:"kind" binding:"required,oneof=topup combo"`
	Amount      int64  `json:"amount"`
	ComboID     string `json:"combo_id"`
	// Cả hai rỗng là khách mới: tài khoản được tạo lúc tiền về.
	Username string `json:"username"`
	Password string `json:"password"`
}

type KioskQRResponse struct {
	QRTopupResponse
	// Chuỗi bí mật của mã này: hỏi trạng thái, huỷ đều phải đưa lại. Chỉ trả một lần.
	ClaimToken string `json:"claim_token"`
	NewAccount bool   `json:"new_account"`
	// Mật khẩu của tài khoản khách mới, chỉ trả một lần ở đây.
	NewPassword string `json:"new_password,omitempty"`
}

func taoChuoiBiMat() (token, hash string, err error) {
	b := make([]byte, 32)
	if _, err = rand.Read(b); err != nil {
		return "", "", err
	}
	token = base64.RawURLEncoding.EncodeToString(b)
	return token, bamChuoiBiMat(token), nil
}

func bamChuoiBiMat(token string) string {
	sum := sha256.Sum256([]byte(token))
	return hex.EncodeToString(sum[:])
}

// KioskCreate tạo mã QR nạp tiền hay mua combo từ màn hình khoá.
func (s *QRPayService) KioskCreate(req KioskQRRequest, ip string) (*KioskQRResponse, error) {
	machine, err := s.mayKiosk(req.MachineCode, ip)
	if err != nil {
		return nil, err
	}
	cfg, err := s.qrReady()
	if err != nil {
		return nil, err
	}

	moi := req.Username == "" && req.Password == ""
	var memberID *string
	if !moi {
		if req.Username == "" || req.Password == "" {
			return nil, errors.New("nhập đủ tài khoản và mật khẩu, hoặc chọn Khách mới")
		}
		// Tên của nhân viên thì đăng nhập ở máy trạm là đăng nhập nhân viên (ClientLogin):
		// tiền nạp vào hội viên trùng tên sẽ không ai dùng được ở máy này.
		var laNhanVien int64
		if err := s.db.Model(&model.User{}).Where("username = ?", req.Username).Count(&laNhanVien).Error; err != nil {
			return nil, err
		}
		if laNhanVien > 0 {
			return nil, errors.New("tài khoản nhân viên không nạp tiền hay mua combo ở đây được")
		}
		m, err := s.auth.XacThucHoiVien(req.Username, req.Password)
		if err != nil {
			return nil, err
		}
		memberID = &m.ID
	}

	base := model.QRRequest{MemberID: memberID, MachineID: &machine.ID, NewAccount: moi}
	var matKhau string
	if moi {
		if matKhau, err = sixDigitPassword(); err != nil {
			return nil, err
		}
		if base.NewPasswordHash, err = utils.HashPassword(matKhau); err != nil {
			return nil, err
		}
	}
	token, hash, err := taoChuoiBiMat()
	if err != nil {
		return nil, err
	}
	base.ClaimHash = hash

	var orderCode, comboName string
	switch req.Kind {
	case kioskKindTopup:
		if req.Amount < qrMinAmount || req.Amount > qrMaxAmount {
			return nil, fmt.Errorf("số tiền nạp QR phải từ %sđ đến %sđ", formatMoney(qrMinAmount), formatMoney(qrMaxAmount))
		}
		s.huyMaKioskCu(machine.ID)
		chu := ""
		if memberID != nil {
			chu = *memberID
		}
		order, err := s.orders.createTopupOrder(CreateTopupOrderRequest{
			MemberID: chu, Amount: req.Amount, MachineCode: machine.MachineCode,
		}, "", PaymentMethodQR, false)
		if err != nil {
			return nil, err
		}
		base.OrderID, base.Amount, orderCode = &order.ID, req.Amount, order.OrderCode
	case kioskKindCombo:
		var combo model.Combo
		if !laUUID(req.ComboID) || s.db.Where("id = ? AND is_active = ?", req.ComboID, true).First(&combo).Error != nil {
			return nil, errors.New("không tìm thấy gói cước hoặc gói đã ngừng bán")
		}
		if err := s.goiMuaDuoc(&combo, machine); err != nil {
			return nil, err
		}
		s.huyMaKioskCu(machine.ID)
		base.ComboID, base.Amount, comboName = &combo.ID, combo.Price, combo.Name
	default:
		return nil, errors.New("chọn nạp tiền hoặc mua combo")
	}

	r, err := s.newRequest(cfg, base)
	if err != nil {
		if base.OrderID != nil {
			_ = s.cancelOrder(*base.OrderID, "") // không có mã thì không để đơn nạp treo lại
		}
		return nil, err
	}
	_ = s.audit.Log(&LogAuditRequest{
		Action: "qr_kiosk_create", EntityType: "qr_request", EntityID: r.ID, UserID: memberID,
		Metadata: map[string]interface{}{"kind": req.Kind, "code": r.Code, "amount": r.Amount, "machine_code": machine.MachineCode,
			"new_account": moi, "combo": comboName, "order_code": orderCode},
	})
	if r.OrderID != nil {
		s.changed("orders")
	}
	s.changed("qr")

	resp, err := s.respond(cfg, r, orderCode)
	if err != nil {
		return nil, err
	}
	resp.ComboName = comboName
	return &KioskQRResponse{QRTopupResponse: *resp, ClaimToken: token, NewAccount: moi, NewPassword: matKhau}, nil
}

// huyMaKioskCu: mỗi máy chỉ một mã đang chờ từ màn hình khoá. Khách bấm tạo mã khác
// (đổi số tiền, đổi gói) thì mã trước bị huỷ cùng đơn nạp của nó.
func (s *QRPayService) huyMaKioskCu(machineID string) {
	var ids []string
	s.db.Model(&model.QRRequest{}).
		Where("machine_id = ? AND status = ? AND claim_hash <> ''", machineID, model.QRRequestPending).
		Pluck("id", &ids)
	for _, id := range ids {
		if err := s.Cancel(id, ""); err != nil {
			log.Printf("[qr] huỷ mã cũ %s ở màn hình khoá: %v", id, err)
		}
	}
}

// maKiosk đọc mã theo id, chỉ khi đúng máy và đúng chuỗi bí mật. Sai gì cũng báo như
// không có mã, để không dò được mã nào đang tồn tại.
func (s *QRPayService) maKiosk(id, machineCode, token, ip string) (*model.QRRequest, error) {
	machine, err := s.mayKiosk(machineCode, ip)
	if err != nil {
		return nil, err
	}
	r, err := s.GetRequest(id)
	if err != nil || r.ClaimHash == "" || r.MachineID == nil || *r.MachineID != machine.ID ||
		subtle.ConstantTimeCompare([]byte(r.ClaimHash), []byte(bamChuoiBiMat(token))) != 1 {
		return nil, ErrKioskKhongThay
	}
	return r, nil
}

// KioskQRStatus: màn hình khoá hỏi lại mỗi vài giây (nó chưa có WebSocket).
type KioskQRStatus struct {
	ID        string    `json:"id"`
	Status    string    `json:"status"`
	ExpiresAt time.Time `json:"expires_at"`
	Amount    int64     `json:"amount"`
	// Tài khoản để đăng nhập. Khách mới thì chỉ có khi đã trả (tài khoản tạo lúc tiền về).
	Username   string `json:"username"`
	NewAccount bool   `json:"new_account"`
	ComboName  string `json:"combo_name"`
}

func (s *QRPayService) KioskStatus(id, machineCode, token, ip string) (*KioskQRStatus, error) {
	r, err := s.maKiosk(id, machineCode, token, ip)
	if err != nil {
		return nil, err
	}
	out := &KioskQRStatus{ID: r.ID, Status: r.Status, ExpiresAt: r.ExpiresAt, Amount: r.Amount, NewAccount: r.NewAccount}
	if r.MemberID != nil {
		var m model.Member
		if s.db.Select("username").Where("id = ?", *r.MemberID).First(&m).Error == nil {
			out.Username = m.Username
		}
	}
	if r.ComboID != nil {
		var c model.Combo
		if s.db.Unscoped().Select("name").Where("id = ?", *r.ComboID).First(&c).Error == nil {
			out.ComboName = c.Name
		}
	}
	return out, nil
}

func (s *QRPayService) KioskCancel(id, machineCode, token, ip string) error {
	r, err := s.maKiosk(id, machineCode, token, ip)
	if err != nil {
		return err
	}
	return s.Cancel(r.ID, "")
}

// --- Hội viên đang chơi tự mua combo -------------------------------------------

// MemberCombos: gói hội viên mua được bằng QR ngay trên máy đang ngồi.
func (s *QRPayService) MemberCombos(machineCode string) (*KioskOptions, error) {
	if s.auth == nil {
		return nil, errors.New("máy chủ chưa bật mua combo bằng QR")
	}
	machine, err := s.auth.machineForLogin(machineCode)
	if err != nil {
		return nil, err
	}
	cfg := s.config()
	if reason := s.notReadyReason(cfg); reason != "" {
		return &KioskOptions{Reason: qrNotReadyError(reason).Error(), TopupPresets: []int64{}, Combos: []QRCombo{}}, nil
	}
	return &KioskOptions{Ready: true, AutoConfirm: cfg.AutoConfirm, TopupPresets: []int64{}, Combos: s.combosMuaDuoc(machine)}, nil
}

// BuyCombo: hội viên đang chơi xin mã QR mua một gói. Tiền về thì gói được bán và phiên
// tính giờ đang chạy trên máy này chuyển ngay sang gói (payCombo). Đang có mã còn hạn cho
// đúng gói này thì trả lại mã đó.
func (s *QRPayService) BuyCombo(comboID, memberID, machineCode string) (*QRTopupResponse, error) {
	if s.auth == nil || s.combos == nil {
		return nil, errors.New("máy chủ chưa bật mua combo bằng QR")
	}
	cfg, err := s.qrReady()
	if err != nil {
		return nil, err
	}
	machine, err := s.auth.machineForLogin(machineCode)
	if err != nil {
		return nil, err
	}
	var combo model.Combo
	if !laUUID(comboID) || s.db.Where("id = ? AND is_active = ?", comboID, true).First(&combo).Error != nil {
		return nil, errors.New("không tìm thấy gói cước hoặc gói đã ngừng bán")
	}
	if err := s.goiMuaDuoc(&combo, machine); err != nil {
		return nil, err
	}

	var r model.QRRequest
	err = s.db.Where("combo_id = ? AND member_id = ? AND status = ? AND expires_at > ? AND amount = ? AND claim_hash = ''",
		combo.ID, memberID, model.QRRequestPending, s.now(), combo.Price).
		Order("created_at DESC").First(&r).Error
	if err != nil {
		created, err := s.newRequest(cfg, model.QRRequest{
			ComboID: &combo.ID, MemberID: &memberID, MachineID: &machine.ID, Amount: combo.Price, CreatedBy: optionalUUID(memberID),
		})
		if err != nil {
			return nil, err
		}
		r = *created
		_ = s.audit.Log(&LogAuditRequest{
			Action: "qr_combo_create", EntityType: "qr_request", EntityID: r.ID, UserID: optionalUUID(memberID),
			Metadata: map[string]interface{}{"code": r.Code, "amount": r.Amount, "combo": combo.Name, "machine_code": machine.MachineCode},
		})
		s.changed("qr")
	}
	resp, err := s.respond(cfg, &r, "")
	if err != nil {
		return nil, err
	}
	resp.ComboName = combo.Name
	return resp, nil
}

// --- Lúc tiền về ----------------------------------------------------------------

// payCombo bán gói của mã QR (payRequest đã giành mã). Khách mới thì Purchase tạo tài
// khoản theo gói với mật khẩu đã băm lúc tạo mã. Hội viên đang chơi tự mua thì dùng
// gói ngay trên máy đang ngồi.
func (s *QRPayService) payCombo(r *model.QRRequest, n *model.BankNotification, actorID string) error {
	traVeCho := func() {
		s.db.Model(&model.QRRequest{}).Where("id = ? AND status = ?", r.ID, model.QRRequestPaid).
			Updates(map[string]interface{}{"status": model.QRRequestPending, "paid_at": nil, "bank_notification_id": nil})
	}
	if s.combos == nil {
		traVeCho()
		return errors.New("máy chủ chưa bật mua combo bằng QR")
	}
	chu := ""
	if r.MemberID != nil {
		chu = *r.MemberID
	}
	res, err := s.combos.Purchase(*r.ComboID, &PurchaseComboRequest{
		MemberID: chu, PaymentMethod: PaymentMethodQR, IdempotencyKey: "qr-" + r.ID, MatKhauBam: r.NewPasswordHash,
	}, actorID)
	if err != nil {
		// Trả mã về chờ để nhân viên xử lý được.
		traVeCho()
		return err
	}
	r.MemberID, r.ComboPurchaseID = &res.MemberID, &res.ID
	s.db.Model(&model.QRRequest{}).Where("id = ?", r.ID).
		Updates(map[string]interface{}{"member_id": res.MemberID, "combo_purchase_id": res.ID, "updated_at": s.now()})

	// Hội viên đang chơi tự mua (mã không xin từ màn hình khoá): dùng gói ngay.
	if r.ClaimHash == "" && r.MachineID != nil && s.sessions != nil {
		if err := s.sessions.ChuyenSangGoi(res.MemberID, *r.MachineID, res.ID); err != nil {
			log.Printf("[qr] mã %s: đã bán gói %s nhưng chưa chuyển phiên sang gói: %v", r.Code, res.ComboName, err)
		}
	}

	s.baoDaTra(r)
	if r.NewAccount {
		s.changed("members")
	}
	s.changed("combos")
	_ = s.audit.Log(&LogAuditRequest{
		Action: "qr_combo_paid", EntityType: "combo_purchase", EntityID: res.ID, UserID: optionalUUID(actorID),
		Metadata: map[string]interface{}{"code": r.Code, "amount": r.Amount, "combo": res.ComboName, "bank_ref": n.BankRef,
			"auto": actorID == "", "new_account": r.NewAccount},
	})
	return nil
}

// taoKhachNap tạo tài khoản cho khách mới nạp tiền ở màn hình khoá, lúc tiền về, rồi gắn
// nó vào đơn nạp và mã. Lần duyệt sau (nhân viên bấm lại khi lần trước hỏng) thấy mã đã
// có hội viên thì không tạo nữa.
func (s *QRPayService) taoKhachNap(r *model.QRRequest) error {
	if r.OrderID == nil || r.NewPasswordHash == "" {
		return errors.New("mã nạp thiếu đơn hoặc mật khẩu của tài khoản khách")
	}
	tx := s.db.Begin()
	var n int64
	if err := tx.Unscoped().Model(&model.Member{}).Where("username LIKE ?", kioskMemberPrefix+"%").Count(&n).Error; err != nil {
		tx.Rollback()
		return err
	}
	var ten string
	for {
		n++
		ten = fmt.Sprintf("%s%d", kioskMemberPrefix, n)
		var taken int64
		if err := tx.Unscoped().Model(&model.Member{}).Where("username = ?", ten).Count(&taken).Error; err != nil {
			tx.Rollback()
			return err
		}
		if taken == 0 {
			break
		}
	}
	m := model.Member{Username: ten, PasswordHash: r.NewPasswordHash, Role: MemberRoleMember, IsActive: true}
	if err := tx.Create(&m).Error; err != nil {
		tx.Rollback()
		return err
	}
	if err := tx.Model(&model.Order{}).Where("id = ?", *r.OrderID).Update("member_id", m.ID).Error; err != nil {
		tx.Rollback()
		return err
	}
	if err := tx.Model(&model.QRRequest{}).Where("id = ?", r.ID).Update("member_id", m.ID).Error; err != nil {
		tx.Rollback()
		return err
	}
	if err := tx.Commit().Error; err != nil {
		return err
	}
	r.MemberID = &m.ID
	_ = s.audit.Log(&LogAuditRequest{
		Action: "create", EntityType: "member", EntityID: m.ID,
		Metadata: map[string]interface{}{"username": ten, "source": "qr_kiosk", "code": r.Code},
	})
	s.changed("members")
	return nil
}
