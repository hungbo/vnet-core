package service

import (
	"errors"
	"fmt"
	"log"
	"strings"
	"time"

	"github.com/vnet/core/internal/hub"
	"github.com/vnet/core/internal/model"
	"github.com/vnet/core/pkg/pagination"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

// Lượt thuê gear: giao, nhận lại, huỷ, lịch sử, và báo quầy khi khách rời máy mà chưa trả.
//
// Tiền thuê và tiền đền đi thành ĐƠN HÀNG thường, đã xác nhận và chờ thu: thu tiền mặt, QR, số dư,
// đóng ca, báo cáo, tô đỏ máy còn nợ đều là phần có sẵn của đơn hàng. Không tạo đơn "pending": đơn
// chờ duyệt làm chuông ở quầy kêu liên tục.

const (
	tenSanPhamDenGear = "Đền gear"
	// Tiền giờ làm tròn lên từng khúc này.
	khucGioGear = 30
	// Huỷ lượt là để sửa việc giao nhầm. Quá hạn này mà người chỉ có quyền giao nhận vẫn huỷ được
	// thì huỷ thành cách miễn tiền thuê, việc chỉ quản lý được làm (gear.waive).
	hanHuyGiaoNham = 10 * time.Minute
)

var (
	// ErrGearCanQuyenGiam: handler trả 403.
	ErrGearCanQuyenGiam = errors.New("chỉ người có quyền giảm, miễn tiền gear mới đổi được số tiền này")
	ErrGearHetHanHuy    = errors.New("đã quá 10 phút từ lúc giao: hãy nhận lại món, hoặc nhờ người có quyền giảm, miễn tiền gear huỷ")
	errGearDangThue     = errors.New("món này đang có người thuê")
	errGearDaXong       = errors.New("lượt thuê này đã được xử lý")
)

// tienThueGear: tiền của một lượt sau soPhut phút. Theo giờ thì ít nhất một khúc 30 phút.
func tienThueGear(cach string, gia int64, soPhut int) int64 {
	if cach != model.GearPricePerHour {
		return gia
	}
	khuc := int64((soPhut + khucGioGear - 1) / khucGioGear)
	if khuc < 1 {
		khuc = 1
	}
	return (gia*khuc + 1) / 2
}

// phutGear đếm phút trọn từ lúc giao; đồng hồ lệch ra số âm thì coi như 0.
func phutGear(tu, den time.Time) int {
	if den.Before(tu) {
		return 0
	}
	return int(den.Sub(tu).Minutes())
}

func phutChu(m int) string {
	if m < 60 {
		return fmt.Sprintf("%d phút", m)
	}
	if m%60 == 0 {
		return fmt.Sprintf("%d giờ", m/60)
	}
	return fmt.Sprintf("%d giờ %d phút", m/60, m%60)
}

// --- giao ---

type HandoverGearRequest struct {
	ItemID         string `json:"item_id"`
	MemberID       string `json:"member_id"`
	Note           string `json:"note"`
	IdempotencyKey string `json:"idempotency_key"`
}

func (s *GearService) Handover(req HandoverGearRequest, actorID string) (*GearRentalRow, error) {
	if !laUUID(req.MemberID) {
		return nil, errors.New("chọn hội viên thuê gear")
	}
	var luot model.GearRental
	var don *model.Order
	err := s.db.Transaction(func(tx *gorm.DB) error {
		if err := giuKhoaIdempotency(tx, "gear.rent", req.IdempotencyKey); err != nil {
			return err
		}
		mon, err := khoaMonGear(tx, req.ItemID)
		if err != nil {
			return err
		}
		if !contains(tinhTrangChoThue, mon.Status) {
			return fmt.Errorf("món %s không cho thuê được (hỏng, mất hoặc ngưng dùng)", mon.Code)
		}
		if dangThue, err := dangChoThue(tx, mon.ID); err != nil {
			return err
		} else if dangThue {
			return errGearDangThue
		}
		loai, err := s.loai(tx, mon.TypeID)
		if err != nil {
			return err
		}
		if !loai.IsActive {
			return fmt.Errorf("loại %s đang ngưng cho thuê", loai.Name)
		}
		member, mayID, err := khachThueGear(tx, req.MemberID)
		if err != nil {
			return err
		}
		luot = model.GearRental{
			ItemID: mon.ID, TypeID: loai.ID, MemberID: member.ID, MachineID: mayID,
			ItemCode: mon.Code, TypeName: loai.Name, PriceMode: loai.PriceMode, Price: loai.Price,
			ReplacementValue: loai.ReplacementValue,
			Status:           model.GearRentalActive, StartedAt: time.Now(),
			Note: strings.TrimSpace(req.Note), CreatedBy: optionalUUID(actorID),
		}
		if loai.PriceMode == model.GearPricePerUse {
			luot.RentalFee = loai.Price
			if don, err = s.lapDon(tx, &luot, []dongDonGear{{loai.ProductID, luot.RentalFee, "Món " + mon.Code}}, actorID); err != nil {
				return err
			}
			if don != nil {
				luot.HandoverOrderID = &don.ID
			}
		}
		if err := tx.Create(&luot).Error; err != nil {
			if isUniqueViolation(err) {
				return errGearDangThue
			}
			return err
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	s.ghi(actorID, "gear_rent", "gear_rental", luot.ID, map[string]interface{}{
		"name": luot.ItemCode, "type_name": luot.TypeName, "member_id": luot.MemberID, "rental_fee": luot.RentalFee,
	})
	s.baoDon(don, "confirmed")
	return s.GetRental(luot.ID)
}

// khachThueGear kiểm người thuê và trả về máy họ đang ngồi (nil nếu chưa ngồi máy nào).
//
// Tài khoản không có tên lẫn số điện thoại (tài khoản combo, "khach12" tự tạo ở màn hình khoá) chỉ
// được thuê khi đang ngồi máy: rời máy rồi thì không còn cách nào tìm ra họ.
func khachThueGear(tx *gorm.DB, memberID string) (*model.Member, *string, error) {
	var m model.Member
	if err := tx.Where("id = ?", memberID).First(&m).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, nil, errors.New("không tìm thấy hội viên")
		}
		return nil, nil, err
	}
	if !m.IsActive {
		return nil, nil, errors.New("tài khoản hội viên đã bị khoá, không thuê gear được")
	}
	var phien []model.MachineSession
	if err := tx.Select("machine_id").Where("member_id = ? AND is_active = ?", m.ID, true).
		Order("started_at DESC").Limit(1).Find(&phien).Error; err != nil {
		return nil, nil, err
	}
	if len(phien) > 0 {
		return &m, &phien[0].MachineID, nil
	}
	anDanh := m.Role == MemberRoleCombo || (strings.TrimSpace(m.FullName) == "" && strings.TrimSpace(m.Phone) == "")
	if anDanh {
		return nil, nil, errors.New("tài khoản này không có tên và số điện thoại nên chỉ thuê được khi đang ngồi máy")
	}
	return &m, nil, nil
}

// dongDonGear là một dòng của đơn tiền gear.
type dongDonGear struct {
	productID string // rỗng là sản phẩm chung "Đền gear"
	soTien    int64
	ghiChu    string
}

// lapDon ghi đơn đã xác nhận, chờ thu tiền, trong tx của bên gọi. Dòng 0đ bị bỏ; không còn dòng nào
// thì không lập đơn và trả nil.
func (s *GearService) lapDon(tx *gorm.DB, luot *model.GearRental, dongs []dongDonGear, actorID string) (*model.Order, error) {
	var tong int64
	for _, d := range dongs {
		tong += d.soTien
	}
	if tong == 0 {
		return nil, nil
	}
	nguoi := optionalUUID(actorID)
	don := model.Order{
		// Sinh mã trước: khoá tư vấn của nó cũng nối tiếp hoá việc lập sản phẩm "Đền gear" bên dưới.
		OrderCode: s.orders.GenerateOrderCode(tx), Status: "confirmed", OrderType: model.OrderTypeProduct,
		MemberID: &luot.MemberID, MachineID: luot.MachineID,
		TotalAmount: tong, FinalAmount: tong, Note: "Thuê gear " + luot.ItemCode,
		CreatedBy: nguoi, UpdatedBy: nguoi,
	}
	if err := tx.Create(&don).Error; err != nil {
		return nil, err
	}
	for _, d := range dongs {
		if d.soTien == 0 {
			continue
		}
		p, err := sanPhamCuaDong(tx, d.productID)
		if err != nil {
			return nil, err
		}
		// Món đã nằm trong tay khách nên dòng đơn là "served": không có gì để bếp hay quầy làm nữa.
		dong := model.OrderItem{
			OrderID: don.ID, ProductID: p.ID, ProductName: p.Name, Quantity: 1,
			UnitPrice: d.soTien, Subtotal: d.soTien, Options: "null", Status: "served", Note: d.ghiChu,
		}
		if err := tx.Create(&dong).Error; err != nil {
			return nil, err
		}
	}
	return &don, nil
}

func sanPhamCuaDong(tx *gorm.DB, id string) (*model.Product, error) {
	var ps []model.Product
	q := tx.Where("id = ?", id)
	if id == "" {
		q = tx.Where("name = ?", tenSanPhamDenGear)
	}
	if err := q.Limit(1).Find(&ps).Error; err != nil {
		return nil, err
	}
	if len(ps) > 0 {
		return &ps[0], nil
	}
	if id != "" {
		return nil, errors.New("loại gear này mất sản phẩm đi kèm nên không lập được đơn tiền: hãy tạo loại mới và chuyển các món sang đó")
	}
	return taoSanPhamAn(tx, tenSanPhamDenGear, moTaSanPhamGear, 0)
}

// --- nhận lại ---

type ReturnGearRequest struct {
	Condition string `json:"condition"`
	// UseLeftAt: tiền giờ tính tới lúc khách rời máy, không tính quãng quầy chưa kịp thu đồ.
	UseLeftAt bool `json:"use_left_at"`
	// Chỉ gửi khi người có quyền gear.waive đổi số tiền máy tính ra.
	RentalFee      *int64   `json:"rental_fee"`
	DamageFee      *int64   `json:"damage_fee"`
	Photos         []string `json:"photos"`
	Note           string   `json:"note"`
	IdempotencyKey string   `json:"idempotency_key"`
}

func (s *GearService) Return(id string, req ReturnGearRequest, actorID string, duocGiam bool) (*GearRentalRow, error) {
	if !tinhTrangMon[req.Condition] || req.Condition == model.GearRetired {
		return nil, errors.New("chọn tình trạng lúc nhận lại")
	}
	var don *model.Order
	err := s.db.Transaction(func(tx *gorm.DB) error {
		if err := giuKhoaIdempotency(tx, "gear.return", req.IdempotencyKey); err != nil {
			return err
		}
		luot, err := khoaLuotGear(tx, id)
		if err != nil {
			return err
		}
		now := time.Now()
		mocTinh := now
		if req.UseLeftAt {
			if luot.LeftAt == nil {
				return errors.New("khách chưa rời máy nên không có giờ rời máy để tính")
			}
			mocTinh = *luot.LeftAt
		}
		phut := phutGear(luot.StartedAt, mocTinh)

		theoGio := luot.PriceMode == model.GearPricePerHour
		var tienThue, tienDen int64
		if theoGio {
			tienThue = tienThueGear(luot.PriceMode, luot.Price, phut)
		}
		if req.Condition == model.GearBroken || req.Condition == model.GearLost {
			tienDen = luot.ReplacementValue
		}
		if req.RentalFee != nil && !theoGio {
			return errors.New("tiền lượt đã lập đơn lúc giao; muốn miễn thì huỷ đơn đó ở trang Đơn hàng")
		}
		thueThu, giamThue, err := tienSauGiam(tienThue, req.RentalFee, duocGiam)
		if err != nil {
			return err
		}
		denThu, giamDen, err := tienSauGiam(tienDen, req.DamageFee, duocGiam)
		if err != nil {
			return err
		}
		ghiChu := strings.TrimSpace(req.Note)
		if giamThue+giamDen > 0 && ghiChu == "" {
			return errors.New("ghi lý do giảm tiền vào ô Ghi chú")
		}

		var dongs []dongDonGear
		if theoGio && thueThu > 0 {
			loai := model.GearType{}
			if err := tx.Unscoped().Select("product_id").Where("id = ?", luot.TypeID).First(&loai).Error; err != nil {
				return err
			}
			dongs = append(dongs, dongDonGear{loai.ProductID, thueThu,
				fmt.Sprintf("Món %s, %s (%s–%s)", luot.ItemCode, phutChu(phut), gioVN(luot.StartedAt), gioVN(mocTinh))})
		}
		if denThu > 0 {
			lyDo := map[string]string{model.GearBroken: "Làm hỏng", model.GearLost: "Làm mất"}[req.Condition]
			if lyDo == "" {
				lyDo = "Hao mòn"
			}
			dongs = append(dongs, dongDonGear{"", denThu, lyDo + " món " + luot.ItemCode + " " + luot.TypeName})
		}
		if don, err = s.lapDon(tx, luot, dongs, actorID); err != nil {
			return err
		}

		trangThai := model.GearRentalReturned
		if req.Condition == model.GearLost {
			trangThai = model.GearRentalLost
		}
		updates := map[string]interface{}{
			"status": trangThai, "returned_at": now, "returned_by": optionalUUID(actorID), "billed_minutes": phut,
			"damage_fee": denThu, "discount": giamThue + giamDen, "return_condition": req.Condition,
			"return_photos": model.StringArray(req.Photos), "updated_at": now,
		}
		if theoGio {
			updates["rental_fee"] = thueThu
		}
		if don != nil {
			updates["return_order_id"] = don.ID
		}
		if ghiChu != "" {
			updates["note"] = strings.TrimSpace(luot.Note + "\n" + ghiChu)
		}
		if err := tx.Model(luot).Updates(updates).Error; err != nil {
			return err
		}
		return tx.Model(&model.GearItem{}).Where("id = ?", luot.ItemID).
			Updates(map[string]interface{}{"status": req.Condition, "updated_at": now}).Error
	})
	if err != nil {
		return nil, err
	}
	row, err := s.GetRental(id)
	if err != nil {
		return nil, err
	}
	s.ghi(actorID, "gear_return", "gear_rental", id, map[string]interface{}{
		"name": row.ItemCode, "type_name": row.TypeName, "member_id": row.MemberID, "condition": req.Condition,
		"rental_fee": row.RentalFee, "damage_fee": row.DamageFee, "discount": row.Discount, "note": req.Note,
	})
	s.baoDon(don, "confirmed")
	return row, nil
}

// tienSauGiam: số thật sự thu và phần đã giảm. Khác số máy tính ra thì phải có quyền, kể cả thu thêm.
func tienSauGiam(tinhRa int64, muonThu *int64, duocGiam bool) (thu, giam int64, err error) {
	if muonThu == nil || *muonThu == tinhRa {
		return tinhRa, 0, nil
	}
	if !duocGiam {
		return 0, 0, ErrGearCanQuyenGiam
	}
	if *muonThu < 0 {
		return 0, 0, errors.New("số tiền không được âm")
	}
	if *muonThu < tinhRa {
		giam = tinhRa - *muonThu
	}
	return *muonThu, giam, nil
}

// khoaLuotGear khoá món rồi khoá lượt (đúng thứ tự của khoaMonGear) và đòi lượt còn đang thuê.
func khoaLuotGear(tx *gorm.DB, id string) (*model.GearRental, error) {
	if !laUUID(id) {
		return nil, ErrGearKhongThay
	}
	var luot model.GearRental
	if err := tx.Select("item_id").Where("id = ?", id).First(&luot).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, ErrGearKhongThay
		}
		return nil, err
	}
	if _, err := khoaMonGear(tx, luot.ItemID); err != nil {
		return nil, err
	}
	luot = model.GearRental{}
	if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).Where("id = ?", id).First(&luot).Error; err != nil {
		return nil, err
	}
	if luot.Status != model.GearRentalActive {
		return nil, errGearDaXong
	}
	return &luot, nil
}

// --- huỷ ---

type CancelGearRequest struct {
	Reason string `json:"reason"`
}

// Cancel huỷ một lượt giao nhầm. Đơn tiền thuê chưa thu thì huỷ theo; đã thu rồi thì không huỷ được.
func (s *GearService) Cancel(id string, req CancelGearRequest, actorID string, duocGiam bool) (*GearRentalRow, error) {
	lyDo := strings.TrimSpace(req.Reason)
	if lyDo == "" {
		return nil, errors.New("ghi lý do huỷ")
	}
	var don *model.Order
	err := s.db.Transaction(func(tx *gorm.DB) error {
		luot, err := khoaLuotGear(tx, id)
		if err != nil {
			return err
		}
		now := time.Now()
		if !duocGiam && now.Sub(luot.StartedAt) > hanHuyGiaoNham {
			return ErrGearHetHanHuy
		}
		if luot.HandoverOrderID != nil {
			var o model.Order
			if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).Where("id = ?", *luot.HandoverOrderID).First(&o).Error; err != nil {
				return err
			}
			switch o.Status {
			case "completed":
				return fmt.Errorf("đơn %s đã thu tiền nên không huỷ lượt được: hãy bấm Nhận lại", o.OrderCode)
			case "cancelled":
			default:
				if err := tx.Model(&o).Updates(map[string]interface{}{"status": "cancelled", "updated_by": optionalUUID(actorID)}).Error; err != nil {
					return err
				}
				don = &o
			}
		}
		return tx.Model(luot).Updates(map[string]interface{}{
			"status": model.GearRentalCancelled, "returned_at": now, "returned_by": optionalUUID(actorID),
			"rental_fee": 0, "cancel_reason": lyDo, "updated_at": now,
		}).Error
	})
	if err != nil {
		return nil, err
	}
	row, err := s.GetRental(id)
	if err != nil {
		return nil, err
	}
	s.ghi(actorID, "gear_cancel", "gear_rental", id, map[string]interface{}{
		"name": row.ItemCode, "type_name": row.TypeName, "member_id": row.MemberID, "reason": lyDo,
	})
	s.baoDon(don, "cancelled")
	return row, nil
}

// baoDon báo trang quản trị và máy trạm của khách rằng có đơn vừa đổi. Middleware chỉ báo chủ đề
// "gear"; trang Đơn hàng và bảng máy còn nợ nghe chủ đề "orders".
func (s *GearService) baoDon(don *model.Order, trangThai string) {
	if don == nil || s.hub == nil {
		return
	}
	phatDonDoi(s.hub, don, trangThai)
	s.hub.Changed("orders", map[string]interface{}{"id": don.ID})
}

// --- danh sách ---

// GearRentalRow là một lượt thuê cho trang quản trị.
type GearRentalRow struct {
	model.GearRental
	Category       string `json:"category"`
	MemberName     string `json:"member_name"`
	MemberUsername string `json:"member_username"`
	MemberPhone    string `json:"member_phone"`
	MachineCode    string `json:"machine_code"`
	CreatedByName  string `json:"created_by_name"`
	ReturnedByName string `json:"returned_by_name"`

	HandoverOrderCode   string `json:"handover_order_code"`
	HandoverOrderStatus string `json:"handover_order_status"`
	HandoverOrderAmount int64  `json:"handover_order_amount"`
	ReturnOrderCode     string `json:"return_order_code"`
	ReturnOrderStatus   string `json:"return_order_status"`
	ReturnOrderAmount   int64  `json:"return_order_amount"`

	// Unpaid: tiền của các đơn gear này chưa thu.
	Unpaid int64 `json:"unpaid" gorm:"-"`
	// Lượt đang thuê: số phút và tiền thuê tính tới lúc này, và tới lúc khách rời máy (nếu đã rời).
	Minutes     int   `json:"minutes" gorm:"-"`
	FeeNow      int64 `json:"fee_now" gorm:"-"`
	LeftMinutes int   `json:"left_minutes" gorm:"-"`
	FeeLeft     int64 `json:"fee_left" gorm:"-"`
}

func (r *GearRentalRow) tinh(now time.Time) {
	for _, d := range []struct {
		status string
		tien   int64
	}{{r.HandoverOrderStatus, r.HandoverOrderAmount}, {r.ReturnOrderStatus, r.ReturnOrderAmount}} {
		if contains(trangThaiDonMo, d.status) {
			r.Unpaid += d.tien
		}
	}
	if r.Status != model.GearRentalActive {
		r.Minutes = r.BilledMinutes
		return
	}
	r.Minutes = phutGear(r.StartedAt, now)
	r.FeeNow = tienThueGear(r.PriceMode, r.Price, r.Minutes)
	if r.LeftAt != nil {
		r.LeftMinutes = phutGear(r.StartedAt, *r.LeftAt)
		r.FeeLeft = tienThueGear(r.PriceMode, r.Price, r.LeftMinutes)
	}
}

type GearRentalFilter struct {
	Status    string `form:"status"`
	MemberID  string `form:"member_id"`
	MachineID string `form:"machine_id"`
	ItemID    string `form:"item_id"`
	TypeID    string `form:"type_id"`
	DateFrom  string `form:"date_from"`
	DateTo    string `form:"date_to"`
}

// GearRentalTotals cộng mọi lượt khớp bộ lọc, không chỉ trang đang xem. Đơn đã huỷ (được miễn) thì
// tiền của nó không tính.
type GearRentalTotals struct {
	Count     int64 `json:"count"`
	RentalFee int64 `json:"rental_fee"`
	DamageFee int64 `json:"damage_fee"`
	Discount  int64 `json:"discount"`
}

func (s *GearService) rentalQuery() *gorm.DB {
	// Không lọc deleted_at ở bảng nối: hội viên, máy, nhân viên đã xoá vẫn phải hiện tên ở lịch sử.
	return s.db.Model(&model.GearRental{}).
		Joins("LEFT JOIN gear_types t ON t.id = gear_rentals.type_id").
		Joins("LEFT JOIN members m ON m.id = gear_rentals.member_id").
		Joins("LEFT JOIN machines mc ON mc.id = gear_rentals.machine_id").
		Joins("LEFT JOIN users uc ON uc.id = gear_rentals.created_by").
		Joins("LEFT JOIN users ur ON ur.id = gear_rentals.returned_by").
		Joins("LEFT JOIN orders ho ON ho.id = gear_rentals.handover_order_id").
		Joins("LEFT JOIN orders ro ON ro.id = gear_rentals.return_order_id")
}

const gearRentalCols = `gear_rentals.*, COALESCE(t.category, '') AS category,
	COALESCE(NULLIF(m.full_name, ''), m.username, '') AS member_name, COALESCE(m.username, '') AS member_username,
	COALESCE(m.phone, '') AS member_phone, COALESCE(mc.machine_code, '') AS machine_code,
	COALESCE(NULLIF(uc.full_name, ''), uc.username, '') AS created_by_name,
	COALESCE(NULLIF(ur.full_name, ''), ur.username, '') AS returned_by_name,
	COALESCE(ho.order_code, '') AS handover_order_code, COALESCE(ho.status, '') AS handover_order_status, COALESCE(ho.final_amount, 0) AS handover_order_amount,
	COALESCE(ro.order_code, '') AS return_order_code, COALESCE(ro.status, '') AS return_order_status, COALESCE(ro.final_amount, 0) AS return_order_amount`

const gearRentalTotalsSQL = `COUNT(*) AS count,
	COALESCE(SUM(gear_rentals.rental_fee) FILTER (WHERE COALESCE(CASE WHEN gear_rentals.price_mode = 'per_hour' THEN ro.status ELSE ho.status END, '') <> 'cancelled'), 0) AS rental_fee,
	COALESCE(SUM(gear_rentals.damage_fee) FILTER (WHERE COALESCE(ro.status, '') <> 'cancelled'), 0) AS damage_fee,
	COALESCE(SUM(gear_rentals.discount), 0) AS discount`

func (f GearRentalFilter) apply(q *gorm.DB, search string) *gorm.DB {
	if f.Status != "" {
		q = q.Where("gear_rentals.status = ?", f.Status)
	}
	for _, d := range []struct{ cot, id string }{
		{"member_id", f.MemberID}, {"machine_id", f.MachineID}, {"item_id", f.ItemID}, {"type_id", f.TypeID},
	} {
		if d.id != "" {
			q = q.Where("gear_rentals."+d.cot+" = ?", d.id)
		}
	}
	q = locKhoangNgay(q, "gear_rentals.started_at", f.DateFrom, f.DateTo)
	if tu := strings.TrimSpace(search); tu != "" {
		mau := "%" + tu + "%"
		q = q.Where(`(gear_rentals.item_code ILIKE ? OR unaccent(gear_rentals.type_name) ILIKE unaccent(?) OR mc.machine_code ILIKE ?
			OR unaccent(m.full_name) ILIKE unaccent(?) OR unaccent(m.username) ILIKE unaccent(?) OR m.phone ILIKE ?
			OR ho.order_code ILIKE ? OR ro.order_code ILIKE ?)`, mau, mau, mau, mau, mau, mau, mau, mau)
	}
	return q
}

// Validate chặn mã không phải UUID trước khi chạm SQL: PostgreSQL trả lỗi thô cho chuỗi lạ.
func (f GearRentalFilter) Validate() error {
	for _, id := range []string{f.MemberID, f.MachineID, f.ItemID, f.TypeID} {
		if id != "" && !laUUID(id) {
			return errors.New("mã lọc không hợp lệ")
		}
	}
	return nil
}

var gearRentalSortColumns = map[string]string{
	"item_code": "gear_rentals.item_code", "type_name": "gear_rentals.type_name", "member_name": "member_name",
	"machine_code": "machine_code", "started_at": "gear_rentals.started_at", "returned_at": "gear_rentals.returned_at",
	"rental_fee": "gear_rentals.rental_fee", "damage_fee": "gear_rentals.damage_fee", "status": "gear_rentals.status",
}

func (s *GearService) ListRentals(f GearRentalFilter, params pagination.Params) ([]GearRentalRow, *GearRentalTotals, error) {
	totals := &GearRentalTotals{}
	if err := f.apply(s.rentalQuery(), params.Search).Select(gearRentalTotalsSQL).Scan(totals).Error; err != nil {
		return nil, nil, err
	}
	rows := []GearRentalRow{}
	if err := f.apply(s.rentalQuery(), params.Search).Select(gearRentalCols).
		Order(pagination.OrderBy(&params, gearRentalSortColumns, "gear_rentals.started_at DESC")).
		Limit(params.PageSize).Offset((params.Page - 1) * params.PageSize).Scan(&rows).Error; err != nil {
		return nil, nil, err
	}
	now := time.Now()
	for i := range rows {
		rows[i].tinh(now)
	}
	return rows, totals, nil
}

func (s *GearService) GetRental(id string) (*GearRentalRow, error) {
	if !laUUID(id) {
		return nil, ErrGearKhongThay
	}
	rows := []GearRentalRow{}
	if err := s.rentalQuery().Select(gearRentalCols).Where("gear_rentals.id = ?", id).Limit(1).Scan(&rows).Error; err != nil {
		return nil, err
	}
	if len(rows) == 0 {
		return nil, ErrGearKhongThay
	}
	rows[0].tinh(time.Now())
	return &rows[0], nil
}

// --- khách ngồi vào máy, rời máy ---

// gearTheoKhach: khách vừa ngồi vào máy (đăng nhập, đổi máy) thì lượt thuê đang mở của họ đi theo,
// và mốc rời máy trước đó bị xoá. Giao lúc khách chưa ngồi máy cũng nhận máy ở đây.
func gearTheoKhach(tx *gorm.DB, memberID, machineID string) error {
	return tx.Model(&model.GearRental{}).
		Where("member_id = ? AND status = ?", memberID, model.GearRentalActive).
		Updates(map[string]interface{}{"machine_id": machineID, "left_at": nil}).Error
}

// ghiGearRoiMay ghi mốc khách rời máy vào các lượt còn mở. Chỉ gọi khi phiên đã đóng thật: máy rớt
// mạng chốc lát thì khách vẫn ngồi đó, chưa phải rời máy.
func ghiGearRoiMay(db *gorm.DB, memberID string, luc time.Time) {
	if memberID == "" {
		return
	}
	if err := db.Model(&model.GearRental{}).
		Where("member_id = ? AND status = ?", memberID, model.GearRentalActive).
		Update("left_at", luc).Error; err != nil {
		log.Printf("[gear] không ghi được giờ rời máy của hội viên %s: %v", memberID, err)
	}
}

// baoGearChuaTra phát "gear:unreturned-left" cho quầy khi khách rời máy mà còn giữ gear, cùng hai
// đường gọi và cùng luật "mỗi phiên một lần" với baoDonMoKhiRoiMay.
func baoGearChuaTra(db *gorm.DB, h *hub.Hub, sessionID, memberID string, machine *model.Machine, lyDo string) {
	if h == nil || memberID == "" {
		return
	}
	var luots []model.GearRental
	if err := db.Select("item_code", "type_name").
		Where("member_id = ? AND status = ?", memberID, model.GearRentalActive).
		Order("item_code").Find(&luots).Error; err != nil {
		log.Printf("[gear] không kiểm được gear chưa trả của máy %s: %v", machine.MachineCode, err)
		return
	}
	if len(luots) == 0 || !danhDauBaoDonMo("gear:"+sessionID, time.Now()) {
		return
	}
	mon := make([]string, 0, len(luots))
	for _, l := range luots {
		mon = append(mon, l.ItemCode+" "+l.TypeName)
	}
	tenKhach := ""
	var m model.Member
	if db.Select("full_name", "username").Where("id = ?", memberID).First(&m).Error == nil {
		tenKhach = tenHoiVien(&m)
	}
	h.BroadcastToType(hub.Event{
		Type: "gear:unreturned-left",
		Data: map[string]interface{}{
			"machine_id":   machine.ID,
			"machine_code": machine.MachineCode,
			"member_name":  tenKhach,
			"reason":       lyDo,
			"items":        mon,
			"count":        len(mon),
		},
	}, hub.ClientTypeAdmin)
	h.Changed("gear", map[string]interface{}{"reason": "left"})
}
