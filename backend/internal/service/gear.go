package service

import (
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/vnet/core/internal/hub"
	"github.com/vnet/core/internal/model"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

// Cho thuê gear: danh mục loại, từng món. Giao, nhận lại và huỷ nằm ở gear_rental.go.
type GearService struct {
	db     *gorm.DB
	audit  *AuditService
	orders *OrderService
	hub    *hub.Hub
}

func NewGearService(db *gorm.DB, audit *AuditService, orders *OrderService) *GearService {
	return &GearService{db: db, audit: audit, orders: orders}
}

func (s *GearService) WithHub(h *hub.Hub) *GearService {
	s.hub = h
	return s
}

// ErrGearKhongThay: handler trả 404.
var ErrGearKhongThay = errors.New("không tìm thấy gear")

var (
	nhomGear     = map[string]bool{"mouse": true, "keyboard": true, "headset": true, "gamepad": true, "other": true}
	tinhTrangMon = map[string]bool{model.GearGood: true, model.GearWorn: true, model.GearBroken: true, model.GearLost: true, model.GearRetired: true}
	// Món còn cho thuê được khi không có ai đang giữ.
	tinhTrangChoThue = []string{model.GearGood, model.GearWorn}
)

// Một lần thêm tối đa ngần này món: ô nhập nhận cả danh sách mã dán.
const gearToiDaMoiLan = 100

// --- loại gear ---

type GearTypeRequest struct {
	Name             string `json:"name"`
	Category         string `json:"category"`
	ImageURL         string `json:"image_url"`
	PriceMode        string `json:"price_mode"`
	Price            int64  `json:"price"`
	ReplacementValue int64  `json:"replacement_value"`
	IsActive         *bool  `json:"is_active"`
}

func (r *GearTypeRequest) kiem() error {
	r.Name = strings.TrimSpace(r.Name)
	switch {
	case r.Name == "":
		return errors.New("nhập tên loại gear")
	case len([]rune(r.Name)) > 100:
		return errors.New("tên loại gear tối đa 100 ký tự")
	case !nhomGear[r.Category]:
		return errors.New("nhóm gear không hợp lệ")
	case r.PriceMode != model.GearPricePerUse && r.PriceMode != model.GearPricePerHour:
		return errors.New("cách tính tiền chỉ nhận theo lượt hoặc theo giờ")
	case r.Price < 0 || r.ReplacementValue < 0:
		return errors.New("giá không được âm")
	}
	return nil
}

// GearTypeRow là một loại kèm số món, cho tab Loại và giá.
type GearTypeRow struct {
	model.GearType
	ItemCount      int64 `json:"item_count"`
	RentedCount    int64 `json:"rented_count"`
	AvailableCount int64 `json:"available_count"`
}

func (s *GearService) ListTypes() ([]GearTypeRow, error) {
	rows := []GearTypeRow{}
	err := s.db.Model(&model.GearType{}).
		Select(`gear_types.*, COUNT(i.id) AS item_count, COUNT(r.id) AS rented_count,
			COUNT(i.id) FILTER (WHERE r.id IS NULL AND i.status IN ?) AS available_count`, tinhTrangChoThue).
		Joins("LEFT JOIN gear_items i ON i.type_id = gear_types.id AND i.deleted_at IS NULL").
		Joins("LEFT JOIN gear_rentals r ON r.item_id = i.id AND r.status = ?", model.GearRentalActive).
		Group("gear_types.id").Order("gear_types.name").Scan(&rows).Error
	return rows, err
}

// tenSanPhamGear là tên sản phẩm ẩn của một loại. Quán có thể đã tự lập sản phẩm "Thuê tai nghe"
// để bán tạm, mà tên sản phẩm không được trùng: khi đó thêm đuôi "(gear)".
func tenSanPhamGear(tx *gorm.DB, tenLoai, boQuaID string) (string, error) {
	ten := "Thuê " + tenLoai
	q := tx.Model(&model.Product{}).Where("name = ?", ten)
	if boQuaID != "" {
		q = q.Where("id <> ?", boQuaID)
	}
	var n int64
	if err := q.Count(&n).Error; err != nil {
		return "", err
	}
	if n > 0 {
		ten += " (gear)"
	}
	return ten, nil
}

// taoSanPhamAn lập sản phẩm chỉ để dòng đơn hàng trỏ vào: không bán lẻ, không theo dõi tồn và
// NGƯNG BÁN. Máy trạm lọc thực đơn theo "đang bán" chứ không theo "bán lẻ", nên chỉ bỏ bán lẻ thì
// khách vẫn thấy nó trong thực đơn.
func taoSanPhamAn(tx *gorm.DB, ten, moTa string, gia int64) (*model.Product, error) {
	p := model.Product{Name: ten, Description: moTa, Price: gia}
	if err := tx.Create(&p).Error; err != nil {
		return nil, err
	}
	// is_active có default:true: GORM thay false bằng default lúc INSERT, phải ghi lại (như ProductService.Create).
	if err := tx.Model(&p).Update("is_active", false).Error; err != nil {
		return nil, err
	}
	p.IsActive = false
	return &p, nil
}

const moTaSanPhamGear = "Tự tạo cho trang Thuê gear, không bán trong thực đơn."

func (s *GearService) CreateType(req GearTypeRequest, actorID string) (*model.GearType, error) {
	if err := req.kiem(); err != nil {
		return nil, err
	}
	var loai model.GearType
	err := s.db.Transaction(func(tx *gorm.DB) error {
		ten, err := tenSanPhamGear(tx, req.Name, "")
		if err != nil {
			return err
		}
		p, err := taoSanPhamAn(tx, ten, moTaSanPhamGear, req.Price)
		if err != nil {
			return err
		}
		loai = model.GearType{
			Name: req.Name, Category: req.Category, ImageURL: req.ImageURL, PriceMode: req.PriceMode,
			Price: req.Price, ReplacementValue: req.ReplacementValue, ProductID: p.ID, IsActive: true,
		}
		return tx.Create(&loai).Error
	})
	if err != nil {
		return nil, err
	}
	s.ghi(actorID, "create", "gear_type", loai.ID, map[string]interface{}{
		"name": loai.Name, "price_mode": loai.PriceMode, "price": loai.Price, "replacement_value": loai.ReplacementValue,
	})
	return &loai, nil
}

// UpdateType sửa loại. Lượt đang thuê giữ giá đã chụp lúc giao, nên đổi giá chỉ ăn từ lượt sau.
func (s *GearService) UpdateType(id string, req GearTypeRequest, actorID string) (*model.GearType, error) {
	if err := req.kiem(); err != nil {
		return nil, err
	}
	loai, err := s.loai(s.db, id)
	if err != nil {
		return nil, err
	}
	updates := map[string]interface{}{
		"name": req.Name, "category": req.Category, "image_url": req.ImageURL, "price_mode": req.PriceMode,
		"price": req.Price, "replacement_value": req.ReplacementValue, "updated_at": time.Now(),
	}
	if req.IsActive != nil {
		updates["is_active"] = *req.IsActive
	}
	err = s.db.Transaction(func(tx *gorm.DB) error {
		ten, err := tenSanPhamGear(tx, req.Name, loai.ProductID)
		if err != nil {
			return err
		}
		if err := tx.Model(&model.Product{}).Where("id = ?", loai.ProductID).
			Updates(map[string]interface{}{"name": ten, "price": req.Price}).Error; err != nil {
			return err
		}
		return tx.Model(loai).Updates(updates).Error
	})
	if err != nil {
		return nil, err
	}
	s.ghi(actorID, "update", "gear_type", id, updates)
	return loai, nil
}

// DeleteType chỉ xoá được loại chưa có món và chưa từng cho thuê; còn lại thì tắt hoạt động.
func (s *GearService) DeleteType(id, actorID string) error {
	loai, err := s.loai(s.db, id)
	if err != nil {
		return err
	}
	if err := kiemTraPhuThuoc(s.db, id, []phuThuoc{
		{Bang: &model.GearRental{}, Cot: "type_id", Nhan: "lượt thuê"},
		{Bang: &model.GearItem{}, Cot: "type_id", Nhan: "món", GoiY: "hãy xoá các món của loại này trước"},
	}, "hãy tắt hoạt động loại này thay vì xoá"); err != nil {
		return err
	}
	err = s.db.Transaction(func(tx *gorm.DB) error {
		if err := tx.Delete(&model.Product{}, "id = ?", loai.ProductID).Error; err != nil {
			return err
		}
		return tx.Delete(loai).Error
	})
	if err != nil {
		return err
	}
	s.ghi(actorID, "delete", "gear_type", id, map[string]interface{}{"name": loai.Name})
	return nil
}

func (s *GearService) loai(db *gorm.DB, id string) (*model.GearType, error) {
	var loai model.GearType
	if !laUUID(id) {
		return nil, ErrGearKhongThay
	}
	if err := db.Where("id = ?", id).First(&loai).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, ErrGearKhongThay
		}
		return nil, err
	}
	return &loai, nil
}

// --- từng món ---

// GearItemRow là một món kèm loại và lượt đang thuê (nếu có).
type GearItemRow struct {
	model.GearItem
	TypeName         string     `json:"type_name"`
	TypeActive       bool       `json:"type_active"`
	Category         string     `json:"category"`
	PriceMode        string     `json:"price_mode"`
	Price            int64      `json:"price"`
	ReplacementValue int64      `json:"replacement_value"`
	RentalID         *string    `json:"rental_id"`
	RentedSince      *time.Time `json:"rented_since"`
	MemberName       string     `json:"member_name"`
	MachineCode      string     `json:"machine_code"`
	// Available: giao được ngay — còn dùng được, loại đang bật và không ai đang giữ.
	Available bool `json:"available"`
}

// ListItems trả mọi món một lần, như trang Tài sản máy: quán có vài chục món, không cần phân trang.
func (s *GearService) ListItems() ([]GearItemRow, error) {
	rows := []GearItemRow{}
	err := s.db.Model(&model.GearItem{}).
		Select(`gear_items.*, t.name AS type_name, t.is_active AS type_active, t.category, t.price_mode, t.price, t.replacement_value,
			r.id AS rental_id, r.started_at AS rented_since,
			COALESCE(NULLIF(m.full_name, ''), m.username, '') AS member_name, COALESCE(mc.machine_code, '') AS machine_code,
			(r.id IS NULL AND t.is_active AND gear_items.status IN ?) AS available`, tinhTrangChoThue).
		Joins("JOIN gear_types t ON t.id = gear_items.type_id").
		Joins("LEFT JOIN gear_rentals r ON r.item_id = gear_items.id AND r.status = ?", model.GearRentalActive).
		Joins("LEFT JOIN members m ON m.id = r.member_id").
		Joins("LEFT JOIN machines mc ON mc.id = r.machine_id").
		Order("gear_items.code").Scan(&rows).Error
	return rows, err
}

type CreateGearItemsRequest struct {
	TypeID string   `json:"type_id"`
	Codes  []string `json:"codes"`
	Serial string   `json:"serial"`
	Notes  string   `json:"notes"`
}

func chuanHoaMaGear(raw string) (string, error) {
	ma := strings.ToUpper(strings.Join(strings.Fields(raw), " "))
	if ma == "" {
		return "", errors.New("nhập mã dán trên món")
	}
	if len([]rune(ma)) > 30 {
		return "", fmt.Errorf("mã %q dài quá 30 ký tự", ma)
	}
	return ma, nil
}

// CreateItems thêm một hay nhiều món cùng loại: được hết hoặc không món nào.
func (s *GearService) CreateItems(req CreateGearItemsRequest, actorID string) ([]model.GearItem, error) {
	loai, err := s.loai(s.db, req.TypeID)
	if err != nil {
		return nil, err
	}
	daCo := map[string]bool{}
	var items []model.GearItem
	for _, raw := range req.Codes {
		if strings.TrimSpace(raw) == "" {
			continue
		}
		ma, err := chuanHoaMaGear(raw)
		if err != nil {
			return nil, err
		}
		if daCo[ma] {
			return nil, fmt.Errorf("mã %s nhập hai lần", ma)
		}
		daCo[ma] = true
		items = append(items, model.GearItem{TypeID: loai.ID, Code: ma, Serial: strings.TrimSpace(req.Serial), Notes: req.Notes, Status: model.GearGood})
	}
	if len(items) == 0 {
		return nil, errors.New("nhập ít nhất một mã")
	}
	if len(items) > gearToiDaMoiLan {
		return nil, fmt.Errorf("mỗi lần thêm tối đa %d món", gearToiDaMoiLan)
	}
	err = s.db.Transaction(func(tx *gorm.DB) error {
		for i := range items {
			if err := kiemMaGearChuaDung(tx, items[i].Code, ""); err != nil {
				return err
			}
			if err := tx.Create(&items[i]).Error; err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	for _, it := range items {
		s.ghi(actorID, "create", "gear_item", it.ID, map[string]interface{}{"name": it.Code, "type_name": loai.Name})
	}
	return items, nil
}

// kiemMaGearChuaDung nêu đúng mã bị trùng; chỉ mục duy nhất vẫn là chốt cuối khi hai người thêm cùng lúc.
func kiemMaGearChuaDung(tx *gorm.DB, ma, boQuaID string) error {
	q := tx.Model(&model.GearItem{}).Where("code = ?", ma)
	if boQuaID != "" {
		q = q.Where("id <> ?", boQuaID)
	}
	var n int64
	if err := q.Count(&n).Error; err != nil {
		return err
	}
	if n > 0 {
		return fmt.Errorf("mã %s đã dùng cho món khác", ma)
	}
	return nil
}

type UpdateGearItemRequest struct {
	TypeID string    `json:"type_id"`
	Code   string    `json:"code"`
	Serial string    `json:"serial"`
	Status string    `json:"status"`
	Photos *[]string `json:"photos"`
	Notes  string    `json:"notes"`
}

func (s *GearService) UpdateItem(id string, req UpdateGearItemRequest, actorID string) (*model.GearItem, error) {
	ma, err := chuanHoaMaGear(req.Code)
	if err != nil {
		return nil, err
	}
	if !tinhTrangMon[req.Status] {
		return nil, errors.New("tình trạng không hợp lệ")
	}
	if _, err := s.loai(s.db, req.TypeID); err != nil {
		return nil, err
	}
	updates := map[string]interface{}{
		"type_id": req.TypeID, "code": ma, "serial": strings.TrimSpace(req.Serial), "status": req.Status,
		"notes": req.Notes, "updated_at": time.Now(),
	}
	if req.Photos != nil {
		updates["photos"] = model.StringArray(*req.Photos)
	}
	var mon *model.GearItem
	err = s.db.Transaction(func(tx *gorm.DB) error {
		var err error
		if mon, err = khoaMonGear(tx, id); err != nil {
			return err
		}
		if err := kiemMaGearChuaDung(tx, ma, id); err != nil {
			return err
		}
		// Món đang ở tay khách: báo hỏng, mất hay đổi loại phải đi qua Nhận lại để ra tiền.
		if req.Status != mon.Status || req.TypeID != mon.TypeID {
			if dangThue, err := dangChoThue(tx, id); err != nil {
				return err
			} else if dangThue {
				return errors.New("món đang cho thuê: nhận lại trước rồi mới đổi tình trạng hoặc loại")
			}
		}
		return tx.Model(mon).Updates(updates).Error
	})
	if err != nil {
		return nil, err
	}
	s.ghi(actorID, "update", "gear_item", id, map[string]interface{}{"name": ma, "status": req.Status})
	return mon, nil
}

func (s *GearService) DeleteItem(id, actorID string) error {
	var ma string
	err := s.db.Transaction(func(tx *gorm.DB) error {
		mon, err := khoaMonGear(tx, id)
		if err != nil {
			return err
		}
		ma = mon.Code
		if err := kiemTraPhuThuoc(tx, id, []phuThuoc{
			{Bang: &model.GearRental{}, Cot: "item_id", Nhan: "lượt thuê"},
		}, "hãy chuyển tình trạng sang Ngưng dùng thay vì xoá, lịch sử thuê phải giữ lại"); err != nil {
			return err
		}
		return tx.Delete(mon).Error
	})
	if err != nil {
		return err
	}
	s.ghi(actorID, "delete", "gear_item", id, map[string]interface{}{"name": ma})
	return nil
}

// khoaMonGear khoá dòng món. Mọi thao tác trên lượt thuê đều khoá MÓN trước rồi mới tới lượt thuê;
// khoá ngược thì giao và nhận lại cùng lúc chờ nhau mãi.
func khoaMonGear(tx *gorm.DB, id string) (*model.GearItem, error) {
	if !laUUID(id) {
		return nil, ErrGearKhongThay
	}
	var mon model.GearItem
	if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).Where("id = ?", id).First(&mon).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, ErrGearKhongThay
		}
		return nil, err
	}
	return &mon, nil
}

func dangChoThue(tx *gorm.DB, itemID string) (bool, error) {
	var n int64
	err := tx.Model(&model.GearRental{}).Where("item_id = ? AND status = ?", itemID, model.GearRentalActive).Count(&n).Error
	return n > 0, err
}

func (s *GearService) ghi(actorID, action, entity, id string, meta map[string]interface{}) {
	_ = s.audit.Log(&LogAuditRequest{Action: action, EntityType: entity, EntityID: id, UserID: optionalUUID(actorID), Metadata: meta})
}

// laSanPhamGear: sản phẩm này do trang Thuê gear tự lập. Trang Sản phẩm không được xoá hay bật bán nó.
func laSanPhamGear(db *gorm.DB, p *model.Product) (bool, error) {
	if p.Name == tenSanPhamDenGear {
		return true, nil
	}
	var n int64
	err := db.Model(&model.GearType{}).Where("product_id = ?", p.ID).Count(&n).Error
	return n > 0, err
}
