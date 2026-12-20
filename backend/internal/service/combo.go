package service

import (
	"crypto/rand"
	"encoding/json"
	"errors"
	"fmt"
	"math/big"
	"strings"
	"time"

	"github.com/vnet/core/internal/hub"
	"github.com/vnet/core/internal/model"
	"github.com/vnet/core/pkg/pagination"
	"github.com/vnet/core/pkg/utils"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

type ComboService struct {
	db     *gorm.DB
	audit  *AuditService
	hub    *hub.Hub
	orders *OrderService
}

func NewComboService(db *gorm.DB, audit *AuditService) *ComboService {
	return &ComboService{db: db, audit: audit}
}

// WithHub nối hub WebSocket vào để mua gói giờ báo số dư mới cho máy trạm
// ngay lúc nó đổi. Không nối thì mọi thứ vẫn chạy đúng, chỉ là màn hình khách
// giữ số cũ cho tới khi tự tải lại.
//
// Nối rời thay vì thêm tham số cho constructor: giữ nguyên chữ ký thì mọi test
// dựng service không phải sửa, và hub vẫn nil được trong test.
func (s *ComboService) WithHub(h *hub.Hub) *ComboService {
	s.hub = h
	return s
}

// WithOrders nối dịch vụ đơn hàng để món tặng kèm của gói ghi thành đơn 0đ và
// trừ kho bằng đúng đường của đơn bán. Bán gói có món tặng mà chưa nối thì hỏng.
func (s *ComboService) WithOrders(o *OrderService) *ComboService {
	s.orders = o
	return s
}

type ComboListRequest struct {
	Page     int    `form:"page"`
	PageSize int    `form:"page_size"`
	Sort     string `form:"sort"`
	Order    string `form:"order"`
	Search   string `form:"search"`
}

type ComboResponse struct {
	ID           string `json:"id"`
	Name         string `json:"name"`
	Description  string `json:"description"`
	Type         string `json:"type"`
	SlotStart    string `json:"slot_start"`
	SlotEnd      string `json:"slot_end"`
	ApplyDays    []int  `json:"apply_days"`
	TotalMinutes int    `json:"total_minutes"`
	ValidityDays int    `json:"validity_days"`
	Price        int64  `json:"price"`
	MemberPrefix string `json:"member_prefix"`
	MemberCount  int    `json:"member_count"`
	IsActive     bool   `json:"is_active"`
	CreatedAt    string `json:"created_at"`
	// Tên đọc cả sản phẩm đã xoá mềm, để gói vẫn hiện món nó đang trỏ tới.
	GiftProductID   string `json:"gift_product_id"`
	GiftProductName string `json:"gift_product_name"`
	GiftQuantity    int    `json:"gift_quantity"`
	// Rỗng = dùng được ở mọi máy.
	MachineGroupIDs   []string `json:"machine_group_ids"`
	MachineGroupNames []string `json:"machine_group_names"`
}

type CreateComboRequest struct {
	Name         string `json:"name" binding:"required"`
	Description  string `json:"description"`
	Type         string `json:"type" binding:"required,oneof=fixed_slot prepaid"`
	SlotStart    string `json:"slot_start"`
	SlotEnd      string `json:"slot_end"`
	ApplyDays    []int  `json:"apply_days"`
	TotalMinutes int    `json:"total_minutes"`
	ValidityDays int    `json:"validity_days"`
	// required và min=0 mâu thuẫn nhau; gói miễn phí là hợp lệ.
	Price int64 `json:"price" binding:"min=0"`
	// Con trỏ: không gửi = bật như trước nay; gửi false = tạo ở trạng thái tắt.
	IsActive *bool `json:"is_active"`
	// Món tặng kèm mặc định; bỏ trống = không tặng. Số lượng dưới 1 tính là 1.
	GiftProductID string `json:"gift_product_id"`
	GiftQuantity  int    `json:"gift_quantity"`
	// Nhóm máy được dùng gói; bỏ trống = mọi máy.
	MachineGroupIDs []string `json:"machine_group_ids"`
}

// Description/ValidityDays/Price là con trỏ: với kiểu thường, "" và 0 trùng với
// "không gửi" nên không xoá được mô tả, không đặt được giá 0 (gói miễn phí) hay
// hiệu lực 0 ngày dù lúc tạo thì cho phép.
type UpdateComboRequest struct {
	Name         string  `json:"name"`
	Description  *string `json:"description"`
	Type         string  `json:"type" binding:"omitempty,oneof=fixed_slot prepaid"`
	SlotStart    string  `json:"slot_start"`
	SlotEnd      string  `json:"slot_end"`
	ApplyDays    []int   `json:"apply_days"`
	TotalMinutes int     `json:"total_minutes"`
	ValidityDays *int    `json:"validity_days" binding:"omitempty,min=0"`
	Price        *int64  `json:"price" binding:"omitempty,min=0"`
	IsActive     *bool   `json:"is_active"`
	// Không gửi = giữ món tặng; "" = bỏ tặng. GiftQuantity chỉ đọc khi có
	// GiftProductID, không gửi thì giữ số lượng cũ.
	GiftProductID *string `json:"gift_product_id"`
	GiftQuantity  *int    `json:"gift_quantity"`
	// Không gửi = giữ nguyên; [] = bỏ giới hạn, dùng được mọi máy.
	MachineGroupIDs []string `json:"machine_group_ids"`
}

type PurchaseComboRequest struct {
	MemberID      string `json:"member_id"`
	CustomerName  string `json:"customer_name"`
	CustomerPhone string `json:"customer_phone"`
	PaymentMethod string `json:"payment_method" binding:"required"`
	// IdempotencyKey do phía gọi sinh ra. Gửi lại cùng một khoá nghĩa là cùng
	// MỘT ý định, không phải hai lần thao tác. Bỏ trống là không tham gia.
	IdempotencyKey string `json:"idempotency_key"`
	// Món tặng nhân viên chọn lúc bán. Không gửi = món mặc định của gói; "" =
	// khách không lấy. Số lượng luôn theo gói.
	GiftProductID *string `json:"gift_product_id"`
	// MatKhauBam: tài khoản khách tạo theo gói dùng mật khẩu đã băm này thay vì sinh
	// mật khẩu mới (mua bằng QR ở màn hình khoá: máy trạm đã giữ bản rõ). Không nhận từ JSON.
	MatKhauBam string `json:"-"`
}

type ActivateComboRequest struct {
	MachineID string `json:"machine_id" binding:"required"`
}

// optionalClock turns a "HH:MM:SS" form value into a nullable column value.
// An empty string is not a valid SQL time, so a combo without a fixed slot has
// to store NULL rather than "".
func optionalClock(v string) *string {
	if v == "" {
		return nil
	}
	return &v
}

func clockValue(v *string) string {
	if v == nil {
		return ""
	}
	return *v
}

func (s *ComboService) List(req *ComboListRequest) (*pagination.Result, error) {
	p := &pagination.Params{
		Page:     req.Page,
		PageSize: req.PageSize,
		Sort:     req.Sort,
		Order:    req.Order,
		Search:   req.Search,
	}
	if p.Page < 1 {
		p.Page = 1
	}
	if p.PageSize < 1 {
		p.PageSize = 20
	}
	if p.Sort == "" {
		p.Sort = "created_at"
	}
	if p.Order == "" {
		p.Order = "desc"
	}

	var combos []model.Combo
	query := s.db
	if p.Search != "" {
		// Bỏ dấu khi so khớp: nhân viên gõ "goi gio vang" phải ra "Gói giờ vàng".
		// Cùng khuôn với ô tìm ở trang Hội viên, Nhóm máy và Giao dịch.
		query = query.Where("unaccent(name) ILIKE unaccent(?)", "%"+p.Search+"%")
	}

	var total int64
	query.Model(&model.Combo{}).Count(&total)

	if err := pagination.Apply(query, p).Find(&combos).Error; err != nil {
		return nil, err
	}

	items := make([]ComboResponse, len(combos))
	for i, c := range combos {
		items[i] = comboToResponse(c)
	}
	ganTenMonTang(s.db, items)
	ganTenNhomMay(s.db, items)

	return pagination.NewResult(items, total, p), nil
}

func (s *ComboService) GetByID(id string) (*ComboResponse, error) {
	var combo model.Combo
	if err := s.db.Where("id = ?", id).First(&combo).Error; err != nil {
		return nil, err
	}
	return s.comboResponse(combo), nil
}

// comboResponse dựng phản hồi cho MỘT gói, kèm tên món tặng.
func (s *ComboService) comboResponse(c model.Combo) *ComboResponse {
	items := []ComboResponse{comboToResponse(c)}
	ganTenMonTang(s.db, items)
	ganTenNhomMay(s.db, items)
	return &items[0]
}

// ganTenNhomMay điền tên nhóm máy cho cả trang bằng một câu truy vấn.
func ganTenNhomMay(db *gorm.DB, items []ComboResponse) {
	var ids []string
	for _, it := range items {
		ids = append(ids, it.MachineGroupIDs...)
	}
	if len(ids) == 0 {
		return
	}
	var groups []model.MachineGroup
	db.Unscoped().Select("id", "name").Where("id IN ?", ids).Find(&groups)
	ten := make(map[string]string, len(groups))
	for _, g := range groups {
		ten[g.ID] = g.Name
	}
	for i := range items {
		for _, id := range items[i].MachineGroupIDs {
			items[i].MachineGroupNames = append(items[i].MachineGroupNames, ten[id])
		}
	}
}

// chuanHoaNhomMay bỏ trùng, bỏ id rỗng và từ chối id không phải nhóm máy đang
// có. Trả nil khi không còn nhóm nào — nghĩa là gói dùng được mọi máy.
func chuanHoaNhomMay(db *gorm.DB, ids []string) (model.StringArray, error) {
	var out model.StringArray
	daCo := map[string]bool{}
	for _, id := range ids {
		if id != "" && !daCo[id] {
			daCo[id] = true
			out = append(out, id)
		}
	}
	if len(out) == 0 {
		return nil, nil
	}
	var n int64
	if err := db.Model(&model.MachineGroup{}).Where("id IN ?", []string(out)).Count(&n).Error; err != nil {
		return nil, err
	}
	if int(n) != len(out) {
		return nil, errors.New("không tìm thấy nhóm máy đã chọn")
	}
	return out, nil
}

// chanXoaNhomMayCuaCombo từ chối xoá nhóm máy khi còn combo chỉ dùng ở nhóm đó.
func chanXoaNhomMayCuaCombo(db *gorm.DB, groupID string) error {
	b, _ := json.Marshal([]string{groupID})
	var n int64
	if err := db.Model(&model.Combo{}).Where("machine_group_ids @> ?::jsonb", string(b)).Count(&n).Error; err != nil {
		return err
	}
	if n > 0 {
		return chanVi("không xoá được: còn %d combo giới hạn ở nhóm máy này — hãy bỏ nhóm khỏi combo trước", n)
	}
	return nil
}

// kiemTraNhomMayCuaCombo chặn mở máy bằng gói ở máy ngoài nhóm của gói. Mọi cửa
// mở máy bằng gói — kích hoạt, quầy mở phiên, đổi máy — đều phải gọi hàm này.
func kiemTraNhomMayCuaCombo(tx *gorm.DB, combo *model.Combo, machine *model.Machine) error {
	if len(combo.MachineGroupIDs) == 0 {
		return nil
	}
	if machine.GroupID != nil {
		for _, id := range combo.MachineGroupIDs {
			if id == *machine.GroupID {
				return nil
			}
		}
	}
	var ten []string
	tx.Model(&model.MachineGroup{}).Where("id IN ?", []string(combo.MachineGroupIDs)).Order("sort_order").Pluck("name", &ten)
	return fmt.Errorf("gói %s chỉ dùng được ở nhóm máy %s — máy %s không thuộc nhóm này",
		combo.Name, strings.Join(ten, ", "), machine.MachineCode)
}

// goiDungKhiDangNhap chọn gói cước hội viên dùng được NGAY trên máy này, cho lúc
// khách tự đăng nhập ở máy trạm. Tài khoản sinh ra lúc bán gói có số dư 0: không
// gắn gói vào phiên thì khách bị chặn "số dư 0₫" dù đã trả tiền gói ở quầy.
//
// Gói dùng được: còn hạn, chưa gắn phiên nào, máy thuộc nhóm của gói, gói khung
// giờ thì đang trong khung, gói theo phút thì còn phút. Gói đã dùng dở được ưu
// tiên, sau đó tới gói mua trước.
//
// Không gói nào dùng được mà hội viên vẫn có gói còn hạn thì lyDo là lý do của
// gói đầu tiên, để báo khách thay cho câu số dư khó hiểu.
func goiDungKhiDangNhap(db *gorm.DB, memberID string, machine *model.Machine, now time.Time) (purchaseID, lyDo string, err error) {
	var purchases []model.ComboPurchase
	if err := db.Where("member_id = ? AND current_session_id IS NULL AND (expires_at IS NULL OR expires_at > ?)", memberID, now).
		Order("activated DESC, created_at").Find(&purchases).Error; err != nil {
		return "", "", err
	}
	for _, p := range purchases {
		var combo model.Combo
		// Unscoped: gói đã xoá vẫn là gói khách đã trả tiền.
		if err := db.Unscoped().First(&combo, "id = ?", p.ComboID).Error; err != nil {
			continue
		}
		// Câu truy vấn trên đã lọc đúng chủ gói.
		khongDung := kiemTraGoiDungDuoc(&combo, &p, "", now)
		if khongDung == nil {
			khongDung = kiemTraNhomMayCuaCombo(db, &combo, machine)
		}
		if khongDung == nil {
			return p.ID, "", nil
		}
		if lyDo == "" {
			lyDo = khongDung.Error()
		}
	}
	return "", lyDo, nil
}

// kiemTraGoiDungDuoc: lượt mua p của gói combo có dùng được lúc now không.
//
// Dùng chung cho MỌI cửa mở phiên bằng gói: khách tự đăng nhập ở máy trạm, quầy
// bấm Kích hoạt, quầy mở máy kèm gói (cả đổi máy). Trước đây chỉ đường khách tự
// đăng nhập kiểm khung giờ, nên quầy kích hoạt gói đêm 22:00–06:00 lúc 20:00 là
// mở một phiên 0đ dài 10 giờ; kích hoạt ngay sau khi khung vừa hết là gần 24
// giờ 0đ. Đường mở máy kèm gói còn không kiểm gói của ai, hết hạn chưa, có đang
// gắn phiên khác không.
//
// memberID rỗng là không kiểm chủ gói (Kích hoạt mở phiên cho chính chủ lượt mua).
func kiemTraGoiDungDuoc(combo *model.Combo, p *model.ComboPurchase, memberID string, now time.Time) error {
	if memberID != "" && p.MemberID != memberID {
		return fmt.Errorf("gói %s không phải của hội viên này", combo.Name)
	}
	if p.ExpiresAt != nil && !p.ExpiresAt.After(now) {
		return fmt.Errorf("gói %s đã hết hạn dùng", combo.Name)
	}
	if p.CurrentSessionID != nil && *p.CurrentSessionID != "" {
		return fmt.Errorf("gói %s đang được dùng ở một phiên khác", combo.Name)
	}
	// Ngày áp dụng tính theo ngày BẮT ĐẦU khung: gói đêm 22:00–06:00 chỉ thứ Hai
	// thì 02:00 sáng thứ Ba vẫn là đêm thứ Hai.
	ngay := now
	if combo.Type == "fixed_slot" {
		bd, okBD := phutTrongNgay(clockValue(combo.SlotStart))
		kt, okKT := phutTrongNgay(clockValue(combo.SlotEnd))
		phut := now.Hour()*60 + now.Minute()
		trong := bd <= phut && phut < kt
		if bd > kt { // khung qua nửa đêm, ví dụ 22:00–06:00
			trong = phut >= bd || phut < kt
			if phut < kt {
				ngay = now.AddDate(0, 0, -1)
			}
		}
		if okBD && okKT && !trong {
			return fmt.Errorf("gói %s chỉ dùng trong khung %s–%s", combo.Name,
				clockHHMM(clockValue(combo.SlotStart)), clockHHMM(clockValue(combo.SlotEnd)))
		}
	} else if p.RemainingMinutes <= 0 {
		return fmt.Errorf("gói %s đã hết phút", combo.Name)
	}
	// Không tick ngày nào là ngày nào cũng dùng được. 0 = Chủ nhật, như ô chọn ở
	// trang Combo và phiếu in.
	if len(combo.ApplyDays) > 0 {
		hom := int(ngay.Weekday())
		for _, d := range combo.ApplyDays {
			if d == hom {
				return nil
			}
		}
		return fmt.Errorf("gói %s không dùng vào %s", combo.Name, tenThu[hom])
	}
	return nil
}

// tenThu: tên thứ theo time.Weekday (0 = Chủ nhật).
var tenThu = [7]string{"Chủ nhật", "thứ Hai", "thứ Ba", "thứ Tư", "thứ Năm", "thứ Sáu", "thứ Bảy"}

// phutTrongNgay đổi giờ "07:30:00" thành 450.
func phutTrongNgay(s string) (int, bool) {
	var h, m int
	if _, err := fmt.Sscanf(s, "%d:%d", &h, &m); err != nil {
		return 0, false
	}
	return h*60 + m, true
}

// ganTenMonTang điền tên món tặng cho cả trang bằng một câu truy vấn. Unscoped:
// món đã xoá mềm vẫn hiện tên, giống mọi chỗ trang trí bản ghi cũ.
func ganTenMonTang(db *gorm.DB, items []ComboResponse) {
	var ids []string
	for _, it := range items {
		if it.GiftProductID != "" {
			ids = append(ids, it.GiftProductID)
		}
	}
	if len(ids) == 0 {
		return
	}
	var products []model.Product
	db.Unscoped().Select("id", "name").Where("id IN ?", ids).Find(&products)
	ten := make(map[string]string, len(products))
	for _, p := range products {
		ten[p.ID] = p.Name
	}
	for i := range items {
		items[i].GiftProductName = ten[items[i].GiftProductID]
	}
}

// timMonTang đọc một món dùng làm quà tặng kèm. Chỉ hàng bán lẻ đang bán: cùng
// điều kiện với món trong đơn bán, vì món tặng cũng thành một dòng đơn.
func timMonTang(db *gorm.DB, id string) (*model.Product, error) {
	var p model.Product
	if err := db.Where("id = ?", id).First(&p).Error; err != nil {
		return nil, errors.New("không tìm thấy món tặng kèm")
	}
	if !p.IsRetail || !p.IsActive {
		return nil, fmt.Errorf("món %s đang ngưng bán, hãy chọn món tặng khác", p.Name)
	}
	return &p, nil
}

func (s *ComboService) Create(req *CreateComboRequest) (*ComboResponse, error) {
	if req.Type == "fixed_slot" && (req.SlotStart == "" || req.SlotEnd == "") {
		return nil, errors.New("slot_start and slot_end are required for fixed_slot type")
	}
	if req.Type == "prepaid" && req.TotalMinutes <= 0 {
		return nil, errors.New("total_minutes must be > 0 for prepaid type")
	}

	prefix := generateMemberPrefix(req.Name)

	combo := model.Combo{
		Name:         req.Name,
		Description:  req.Description,
		Type:         req.Type,
		SlotStart:    optionalClock(req.SlotStart),
		SlotEnd:      optionalClock(req.SlotEnd),
		ApplyDays:    req.ApplyDays,
		TotalMinutes: req.TotalMinutes,
		ValidityDays: req.ValidityDays,
		Price:        req.Price,
		MemberPrefix: prefix,
		MemberCount:  0,
		IsActive:     true,
	}
	if req.GiftProductID != "" {
		mon, err := timMonTang(s.db, req.GiftProductID)
		if err != nil {
			return nil, err
		}
		combo.GiftProductID = &mon.ID
		combo.GiftQuantity = max(req.GiftQuantity, 1)
	}
	nhom, loiNhom := chuanHoaNhomMay(s.db, req.MachineGroupIDs)
	if loiNhom != nil {
		return nil, loiNhom
	}
	combo.MachineGroupIDs = nhom

	// is_active có `default:true`, GORM thay false bằng default khi INSERT —
	// ghi lại false trong cùng giao dịch (cùng cách với promotion.go).
	err := s.db.Transaction(func(tx *gorm.DB) error {
		if err := tx.Create(&combo).Error; err != nil {
			return err
		}
		if req.IsActive != nil && !*req.IsActive {
			if err := tx.Model(&combo).Update("is_active", false).Error; err != nil {
				return err
			}
			combo.IsActive = false
		}
		return nil
	})
	if err != nil {
		return nil, err
	}

	s.audit.Log(&LogAuditRequest{
		Action:     "create",
		EntityType: "combo",
		EntityID:   combo.ID,
		Metadata: map[string]interface{}{
			"name":  combo.Name,
			"type":  combo.Type,
			"price": combo.Price,
		},
	})

	return s.comboResponse(combo), nil
}

func (s *ComboService) Update(id string, req *UpdateComboRequest) (*ComboResponse, error) {
	var combo model.Combo
	if err := s.db.Where("id = ?", id).First(&combo).Error; err != nil {
		return nil, err
	}

	if req.Type == "fixed_slot" && req.SlotStart == "" && req.SlotEnd == "" && (clockValue(combo.SlotStart) == "" || clockValue(combo.SlotEnd) == "") {
		return nil, errors.New("slot_start and slot_end are required for fixed_slot type")
	}
	if req.Type == "prepaid" && req.TotalMinutes <= 0 && combo.TotalMinutes <= 0 {
		return nil, errors.New("total_minutes must be > 0 for prepaid type")
	}

	updates := map[string]interface{}{}
	if req.Name != "" {
		updates["name"] = req.Name
		updates["member_prefix"] = generateMemberPrefix(req.Name)
	}
	if req.Description != nil {
		updates["description"] = *req.Description
	}
	if req.Type != "" {
		updates["type"] = req.Type
	}
	if req.SlotStart != "" {
		updates["slot_start"] = req.SlotStart
	}
	if req.SlotEnd != "" {
		updates["slot_end"] = req.SlotEnd
	}
	if req.ApplyDays != nil {
		updates["apply_days"] = req.ApplyDays
	}
	if req.TotalMinutes > 0 {
		updates["total_minutes"] = req.TotalMinutes
	}
	if req.ValidityDays != nil {
		updates["validity_days"] = *req.ValidityDays
	}
	if req.Price != nil {
		updates["price"] = *req.Price
	}
	if req.IsActive != nil {
		updates["is_active"] = *req.IsActive
	}
	if req.GiftProductID != nil {
		if *req.GiftProductID == "" {
			updates["gift_product_id"] = nil
			updates["gift_quantity"] = 0
		} else {
			mon, err := timMonTang(s.db, *req.GiftProductID)
			if err != nil {
				return nil, err
			}
			soLuong := combo.GiftQuantity
			if req.GiftQuantity != nil {
				soLuong = *req.GiftQuantity
			}
			updates["gift_product_id"] = mon.ID
			updates["gift_quantity"] = max(soLuong, 1)
		}
	}
	if req.MachineGroupIDs != nil {
		nhom, err := chuanHoaNhomMay(s.db, req.MachineGroupIDs)
		if err != nil {
			return nil, err
		}
		updates["machine_group_ids"] = nhom
	}

	if err := s.db.Model(&combo).Updates(updates).Error; err != nil {
		return nil, err
	}

	s.db.First(&combo, "id = ?", id)

	s.audit.Log(&LogAuditRequest{
		Action:     "update",
		EntityType: "combo",
		EntityID:   id,
		Metadata:   updates,
	})

	return s.comboResponse(combo), nil
}

// Delete xoá một gói combo.
//
// Lượt mua là chứng từ tiền và có thể còn phút chưa dùng; phiên chơi đã mở bằng
// combo này là lịch sử. Cả hai phải giữ, nên combo đã bán thì chỉ tắt được.
func (s *ComboService) Delete(id string) error {
	var combo model.Combo
	if err := s.db.Where("id = ?", id).First(&combo).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return errors.New("không tìm thấy combo")
		}
		return err
	}
	if err := kiemTraPhuThuoc(s.db, id, []phuThuoc{
		{Bang: &model.ComboPurchase{}, Cot: "combo_id", Nhan: "lượt mua combo"},
		{Bang: &model.MachineSession{}, Cot: "combo_id", Nhan: "phiên chơi dùng combo này"},
	}, "hãy tắt combo (bỏ đang bán) thay vì xoá"); err != nil {
		return err
	}
	now := time.Now()
	if err := s.db.Model(&combo).Update("deleted_at", &now).Error; err != nil {
		return err
	}

	s.audit.Log(&LogAuditRequest{
		Action:     "delete",
		EntityType: "combo",
		EntityID:   id,
		Metadata: map[string]interface{}{
			"name": combo.Name,
		},
	})

	return nil
}

func (s *ComboService) Purchase(comboID string, req *PurchaseComboRequest, userID string) (*ComboPurchaseResponse, error) {
	var combo model.Combo
	if err := s.db.Where("id = ? AND is_active = ?", comboID, true).First(&combo).Error; err != nil {
		return nil, errors.New("không tìm thấy gói cước hoặc gói đã ngừng bán")
	}
	if req.PaymentMethod != PaymentMethodBalance {
		if err := kiemTraPhuongThucThanhToan(s.db, req.PaymentMethod); err != nil {
			return nil, err
		}
	}

	// Món tặng: món nhân viên chọn lúc bán, không chọn thì món mặc định của gói.
	var monTang *model.OrderItem
	if combo.GiftQuantity > 0 {
		monID := ""
		if combo.GiftProductID != nil {
			monID = *combo.GiftProductID
		}
		if req.GiftProductID != nil {
			monID = *req.GiftProductID
		}
		if monID != "" {
			mon, err := timMonTang(s.db, monID)
			if err != nil {
				return nil, err
			}
			monTang = &model.OrderItem{
				ProductID:   mon.ID,
				ProductName: mon.Name,
				Quantity:    combo.GiftQuantity,
				Options:     "null",
				// Món đưa tận tay ở quầy lúc bán gói, không qua bếp.
				Status: "served",
			}
			// Kiểm tồn kho TRƯỚC khi tạo tài khoản khách: hết hàng thì dừng ở
			// đây, không để lại một tài khoản trống không có gói. Phép kiểm thật
			// vẫn chạy lại dưới khoá trong giao dịch bán.
			if _, _, err := s.orders.computeDeductions(nil, []model.OrderItem{*monTang}, stockOpDeduct); err != nil {
				return nil, err
			}
		}
	}

	memberID := req.MemberID
	var generatedPassword string

	if memberID == "" {
		// Lấy theo tên gói HIỆN TẠI chứ không theo member_prefix đã lưu: gói tạo
		// trước khi đổi quy tắc vẫn giữ tiền tố kiểu cũ ("GAMIN") trong cột đó.
		prefix := generateMemberPrefix(combo.Name)

		tx := s.db.Begin()

		var lockedCombo model.Combo
		if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).First(&lockedCombo, "id = ?", comboID).Error; err != nil {
			tx.Rollback()
			return nil, errors.New("không tìm thấy gói cước")
		}

		// Bỏ qua số đã có người dùng: hai gói khác tên vẫn có thể ra cùng tiền
		// tố ("Gói 1" số 1 và "Gói" số 11 đều là "Goi11"), và hội viên đã xoá
		// mềm vẫn giữ tên trong chỉ mục unique.
		newCount := lockedCombo.MemberCount
		var memberCode string
		for {
			newCount++
			memberCode = fmt.Sprintf("%s%d", prefix, newCount)
			var taken int64
			if err := tx.Unscoped().Model(&model.Member{}).Where("username = ?", memberCode).Count(&taken).Error; err != nil {
				tx.Rollback()
				return nil, err
			}
			if taken == 0 {
				break
			}
		}

		passHash := req.MatKhauBam
		if passHash == "" {
			randomPass, err := sixDigitPassword()
			if err != nil {
				tx.Rollback()
				return nil, err
			}
			generatedPassword = randomPass
			passHash, _ = utils.HashPassword(randomPass)
		}

		member := model.Member{
			Username:     memberCode,
			PasswordHash: passHash,
			FullName:     req.CustomerName,
			Phone:        req.CustomerPhone,
			// Tài khoản sinh ra theo gói: trang Hội viên lọc riêng nhóm này, và
			// máy trạm hiện nhãn "Combo" theo role.
			Role:     MemberRoleCombo,
			IsActive: true,
		}
		if err := tx.Create(&member).Error; err != nil {
			tx.Rollback()
			return nil, err
		}
		memberID = member.ID

		if err := tx.Model(&lockedCombo).Update("member_count", newCount).Error; err != nil {
			tx.Rollback()
			return nil, err
		}

		if err := tx.Commit().Error; err != nil {
			return nil, err
		}

		combo.MemberCount = newCount
	}

	var expiresAt *time.Time
	if combo.ValidityDays > 0 {
		t := time.Now().AddDate(0, 0, combo.ValidityDays)
		expiresAt = &t
	}

	purchase := model.ComboPurchase{
		ComboID:          comboID,
		MemberID:         memberID,
		Price:            combo.Price,
		PaymentMethod:    req.PaymentMethod,
		Activated:        false,
		RemainingMinutes: combo.TotalMinutes,
		ExpiresAt:        expiresAt,
	}

	// Purchase and payment are one unit of work: a combo must never exist
	// without the matching money movement, and an unpayable purchase must not
	// be created at all.
	payTx := s.db.Begin()
	defer func() {
		if r := recover(); r != nil {
			payTx.Rollback()
			panic(r)
		}
	}()

	if err := giuKhoaIdempotency(payTx, "combo.purchase", req.IdempotencyKey); err != nil {
		payTx.Rollback()
		return nil, err
	}

	var member model.Member
	if err := payTx.Clauses(clause.Locking{Strength: "UPDATE"}).
		First(&member, "id = ?", memberID).Error; err != nil {
		payTx.Rollback()
		return nil, errors.New("không tìm thấy hội viên")
	}

	balanceAfter := member.Balance
	if req.PaymentMethod == PaymentMethodBalance {
		if member.Balance < combo.Price {
			payTx.Rollback()
			return nil, errors.New("số dư không đủ để mua gói cước này")
		}
		balanceAfter = member.Balance - combo.Price
	}

	if err := payTx.Create(&purchase).Error; err != nil {
		payTx.Rollback()
		return nil, err
	}

	trans := model.MemberTransaction{
		MemberID:        memberID,
		TransactionType: "combo_purchase",
		Amount:          -combo.Price,
		BalanceBefore:   member.Balance,
		BalanceAfter:    balanceAfter,
		PaymentMethod:   req.PaymentMethod,
		ReferenceID:     &purchase.ID,
		Description:     fmt.Sprintf("Purchase combo: %s", combo.Name),
		CreatedAt:       time.Now(),
	}
	if userID != "" {
		trans.CreatedBy = &userID
	}
	if err := payTx.Create(&trans).Error; err != nil {
		payTx.Rollback()
		return nil, err
	}

	updates := map[string]interface{}{
		"total_spent": member.TotalSpent + combo.Price,
	}
	if req.PaymentMethod == PaymentMethodBalance {
		updates["balance"] = balanceAfter
	}
	if err := payTx.Model(&member).Updates(updates).Error; err != nil {
		payTx.Rollback()
		return nil, err
	}

	// Món tặng ghi trong cùng giao dịch: thiếu hàng thì không bán gói, không
	// có chuyện thu tiền gói rồi mới phát hiện không có nước để tặng.
	var donTang *model.Order
	var khoDaDoi []string
	if monTang != nil {
		var err error
		donTang, khoDaDoi, err = s.orders.taoDonTangKem(payTx, memberID, *monTang, req.PaymentMethod,
			"Tặng kèm combo "+combo.Name, userID)
		if err != nil {
			payTx.Rollback()
			return nil, err
		}
	}

	if err := payTx.Commit().Error; err != nil {
		return nil, err
	}

	// Chỉ khi trả bằng số dư mới có gì để báo; trả tiền mặt thì số dư đứng yên.
	if req.PaymentMethod == PaymentMethodBalance {
		phatSoDuMoi(s.hub, memberID, balanceAfter, member.BonusBalance)
	}
	if donTang != nil {
		phatTonKhoDoi(s.hub, khoDaDoi...)
		// Đơn sinh từ route /combos nên middleware chỉ báo "combos"; trang Đơn
		// hàng phải được báo riêng.
		s.hub.Changed("orders", nil)
	}

	auditMetadata := map[string]interface{}{
		"combo_name":     combo.Name,
		"amount":         combo.Price,
		"payment_method": req.PaymentMethod,
		"member_id":      memberID,
	}
	if req.MemberID == "" {
		auditMetadata["new_member"] = true
	}
	if donTang != nil {
		auditMetadata["gift_product"] = monTang.ProductName
		auditMetadata["gift_quantity"] = monTang.Quantity
		auditMetadata["gift_order_code"] = donTang.OrderCode
	}
	var uid *string
	if userID != "" {
		uid = &userID
	}
	s.audit.Log(&LogAuditRequest{
		Action:     "purchase",
		EntityType: "combo",
		EntityID:   purchase.ID,
		UserID:     uid,
		Metadata:   auditMetadata,
	})

	result := purchaseToResponseWithPassword(purchase, combo.Name, generatedPassword)
	result.MemberUsername = member.Username
	if donTang != nil {
		result.GiftProductName = monTang.ProductName
		result.GiftQuantity = monTang.Quantity
		result.GiftOrderCode = donTang.OrderCode
	}
	return &result, nil
}

func (s *ComboService) Activate(purchaseID string, req *ActivateComboRequest) (*ComboPurchaseResponse, error) {
	var purchase model.ComboPurchase
	if err := s.db.Where("id = ?", purchaseID).First(&purchase).Error; err != nil {
		return nil, errors.New("không tìm thấy lượt mua")
	}

	if purchase.Activated {
		return nil, errors.New("lượt mua này đã được kích hoạt")
	}

	var combo model.Combo
	if err := s.db.First(&combo, "id = ?", purchase.ComboID).Error; err != nil {
		return nil, errors.New("không tìm thấy gói cước")
	}

	tx := s.db.Begin()
	defer func() {
		if r := recover(); r != nil {
			tx.Rollback()
			panic(r)
		}
	}()

	// Kiểm tra purchase.Activated ở trên chạy trên bản đọc ngoài transaction. Hai
	// lần kích hoạt song song đều thấy Activated=false và đều mở phiên chơi cho
	// cùng một gói combo. Khoá rồi đọc lại là chỗ duy nhất chặn được.
	var lockedPurchase model.ComboPurchase
	if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).Where("id = ?", purchaseID).First(&lockedPurchase).Error; err != nil {
		tx.Rollback()
		return nil, errors.New("không tìm thấy lượt mua")
	}
	if lockedPurchase.Activated {
		tx.Rollback()
		return nil, errors.New("lượt mua này đã được kích hoạt")
	}
	purchase = lockedPurchase

	var machine model.Machine
	if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).Where("id = ? AND is_active = ?", req.MachineID, true).First(&machine).Error; err != nil {
		tx.Rollback()
		return nil, errors.New("không tìm thấy máy")
	}

	if machine.Status == "in_use" {
		tx.Rollback()
		return nil, errors.New("máy đang có người dùng")
	}
	if err := kiemTraNhomMayCuaCombo(tx, &combo, &machine); err != nil {
		tx.Rollback()
		return nil, err
	}

	now := time.Now()
	if err := kiemTraGoiDungDuoc(&combo, &purchase, "", now); err != nil {
		tx.Rollback()
		return nil, err
	}
	activatedAt := now
	var slotEnd *time.Time
	var remainingMinutes *int

	if slotClock := clockValue(combo.SlotEnd); slotClock != "" {
		parts := strings.Split(slotClock, ":")
		if len(parts) >= 2 {
			h, m := 0, 0
			fmt.Sscanf(parts[0], "%d", &h)
			fmt.Sscanf(parts[1], "%d", &m)
			endTime := time.Date(now.Year(), now.Month(), now.Day(), h, m, 0, 0, now.Location())
			if endTime.Before(now) {
				endTime = endTime.Add(24 * time.Hour)
			}
			slotEnd = &endTime
		}
	}

	rm := combo.TotalMinutes
	remainingMinutes = &rm

	session := model.MachineSession{
		MachineID:        req.MachineID,
		MemberID:         &purchase.MemberID,
		ComboType:        combo.Type,
		ComboID:          &purchase.ID,
		SlotEnd:          slotEnd,
		RemainingMinutes: remainingMinutes,
		StartedAt:        now,
		IsActive:         true,
	}

	if err := tx.Create(&session).Error; err != nil {
		tx.Rollback()
		return nil, err
	}

	machine.Status = "in_use"
	if err := tx.Save(&machine).Error; err != nil {
		tx.Rollback()
		return nil, err
	}

	updates := map[string]interface{}{
		"activated":          true,
		"activated_at":       activatedAt,
		"current_session_id": session.ID,
	}
	if err := tx.Model(&purchase).Updates(updates).Error; err != nil {
		tx.Rollback()
		return nil, err
	}
	// Mở phiên không qua SessionService.StartSession nên tự chuyển đơn theo khách.
	if err := donTheoKhach(tx, purchase.MemberID, machine.ID); err != nil {
		tx.Rollback()
		return nil, err
	}
	if err := gearTheoKhach(tx, purchase.MemberID, machine.ID); err != nil {
		tx.Rollback()
		return nil, err
	}

	if err := tx.Commit().Error; err != nil {
		return nil, err
	}

	purchase.Activated = true
	purchase.ActivatedAt = &activatedAt
	purchase.CurrentSessionID = &session.ID

	// Kích hoạt combo mở phiên và giữ máy mà không qua SessionService.StartSession,
	// nên tự báo trang quản trị như nó: trang Phiên chơi / Máy trạm / Bảng điều
	// khiển nghe "sessions" và machine:status.
	s.hub.Changed("sessions", map[string]interface{}{"id": session.ID, "reason": "started"})
	s.hub.BroadcastToType(hub.Event{
		Type: "machine:status",
		Data: map[string]interface{}{
			"machine_id":   machine.ID,
			"machine_code": machine.MachineCode,
			"status":       "in_use",
		},
	}, hub.ClientTypeAdmin)

	s.audit.Log(&LogAuditRequest{
		Action:     "activate",
		EntityType: "combo_purchase",
		EntityID:   purchaseID,
		Metadata: map[string]interface{}{
			"combo_id":   combo.ID,
			"combo_name": combo.Name,
			"machine_id": req.MachineID,
			"session_id": session.ID,
		},
	})

	result := purchaseToResponse(purchase, combo.Name)
	return &result, nil
}

func comboToResponse(c model.Combo) ComboResponse {
	r := ComboResponse{
		ID:           c.ID,
		Name:         c.Name,
		Description:  c.Description,
		Type:         c.Type,
		SlotStart:    clockValue(c.SlotStart),
		SlotEnd:      clockValue(c.SlotEnd),
		ApplyDays:    c.ApplyDays,
		TotalMinutes: c.TotalMinutes,
		ValidityDays: c.ValidityDays,
		Price:        c.Price,
		MemberPrefix: c.MemberPrefix,
		MemberCount:  c.MemberCount,
		IsActive:     c.IsActive,
		CreatedAt:    c.CreatedAt.Format(time.RFC3339),
		GiftQuantity: c.GiftQuantity,
		// Luôn là mảng (kể cả rỗng) để phía admin không phải xử lý null.
		MachineGroupIDs: append([]string{}, c.MachineGroupIDs...),
	}
	if c.GiftProductID != nil {
		r.GiftProductID = *c.GiftProductID
	}
	return r
}

type ComboPurchaseResponse struct {
	ID                string     `json:"id"`
	ComboID           string     `json:"combo_id"`
	ComboName         string     `json:"combo_name"`
	MemberID          string     `json:"member_id"`
	Price             int64      `json:"price"`
	PaymentMethod     string     `json:"payment_method"`
	Activated         bool       `json:"activated"`
	ActivatedAt       *time.Time `json:"activated_at"`
	CurrentSessionID  *string    `json:"current_session_id"`
	RemainingMinutes  int        `json:"remaining_minutes"`
	ExpiresAt         *time.Time `json:"expires_at"`
	CreatedAt         time.Time  `json:"created_at"`
	GeneratedPassword string     `json:"generated_password,omitempty"`
	// MemberUsername chỉ có khi vừa mua: mã tài khoản khách để quầy tra lại gói
	// trong "Combo đã mua" lúc kích hoạt.
	MemberUsername string `json:"member_username,omitempty"`
	// Món tặng kèm của lượt bán và mã đơn 0đ ghi nó; chỉ có khi vừa mua.
	GiftProductName string `json:"gift_product_name,omitempty"`
	GiftQuantity    int    `json:"gift_quantity,omitempty"`
	GiftOrderCode   string `json:"gift_order_code,omitempty"`
	// Nhóm máy của gói, để quầy chỉ đưa ra máy dùng được. Rỗng = mọi máy.
	MachineGroupIDs []string `json:"machine_group_ids,omitempty"`
}

func purchaseToResponse(p model.ComboPurchase, comboName string) ComboPurchaseResponse {
	return ComboPurchaseResponse{
		ID:               p.ID,
		ComboID:          p.ComboID,
		ComboName:        comboName,
		MemberID:         p.MemberID,
		Price:            p.Price,
		PaymentMethod:    p.PaymentMethod,
		Activated:        p.Activated,
		ActivatedAt:      p.ActivatedAt,
		CurrentSessionID: p.CurrentSessionID,
		RemainingMinutes: p.RemainingMinutes,
		ExpiresAt:        p.ExpiresAt,
		CreatedAt:        p.CreatedAt,
	}
}

func purchaseToResponseWithPassword(p model.ComboPurchase, comboName, password string) ComboPurchaseResponse {
	r := purchaseToResponse(p, comboName)
	if password != "" {
		r.GeneratedPassword = password
	}
	return r
}

// generateMemberPrefix: tên gói viết liền, bỏ dấu, giữ hoa thường —
// "Gói Đêm 5h" -> "GoiDem5h". Tài khoản khách là tiền tố + số thứ tự.
func generateMemberPrefix(name string) string {
	var b strings.Builder
	for _, r := range foldVietnamese(name) {
		if (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9') {
			b.WriteRune(r)
		}
	}
	prefix := b.String()
	if prefix == "" {
		return "Goi"
	}
	// Vừa cột member_prefix varchar(20).
	if len(prefix) > 20 {
		prefix = prefix[:20]
	}
	return prefix
}

// sixDigitPassword: mật khẩu 6 chữ số để khách gõ được ngay tại máy.
func sixDigitPassword() (string, error) {
	n, err := rand.Int(rand.Reader, big.NewInt(1000000))
	if err != nil {
		return "", err
	}
	return fmt.Sprintf("%06d", n.Int64()), nil
}
