package model

import (
	"time"

	"gorm.io/gorm"
)

// Cho thuê gear: chuột, bàn phím, tai nghe, tay cầm quán để ở quầy cho khách thuê.
//
// Không dùng chung bảng machine_assets: tài sản máy gắn cứng với một máy và bị xoá theo máy,
// còn gear nằm ở quầy và đi theo khách.

// Cách tính tiền của một loại gear.
const (
	GearPricePerUse  = "per_use"  // một giá cho tới khi khách rời máy, thu lúc giao
	GearPricePerHour = "per_hour" // tính lúc nhận lại, làm tròn lên từng 30 phút
)

// Tình trạng của một món. "Đang cho thuê" KHÔNG nằm ở đây: nó suy ra từ gear_rentals, để hai nơi
// không lệch nhau.
const (
	GearGood    = "good"
	GearWorn    = "worn" // cũ nhưng vẫn cho thuê
	GearBroken  = "broken"
	GearLost    = "lost"
	GearRetired = "retired"
)

const (
	GearRentalActive    = "active"
	GearRentalReturned  = "returned"
	GearRentalLost      = "lost"
	GearRentalCancelled = "cancelled"
)

// GearType là một loại gear: giá thuê và giá đền đặt ở đây, dùng chung cho mọi món cùng loại.
type GearType struct {
	ID        string `gorm:"type:uuid;default:gen_random_uuid();primaryKey" json:"id"`
	Name      string `gorm:"type:varchar(100);not null;uniqueIndex:idx_gear_types_name,where:deleted_at IS NULL" json:"name"`
	Category  string `gorm:"type:varchar(20);not null" json:"category"` // mouse | keyboard | headset | gamepad | other
	ImageURL  string `gorm:"type:text" json:"image_url"`
	PriceMode string `gorm:"type:varchar(10);not null" json:"price_mode"`
	// Giá một lượt, hoặc giá một giờ, tuỳ PriceMode. 0 là cho mượn không lấy tiền.
	Price            int64 `gorm:"not null;default:0" json:"price"`
	ReplacementValue int64 `gorm:"not null;default:0" json:"replacement_value"`
	// Sản phẩm ẩn mang tên loại gear này: tiền thuê đi thành đơn hàng thường, mà mỗi dòng đơn
	// phải trỏ vào một sản phẩm. Nhờ nó Báo cáo xem theo món ra đúng doanh thu từng loại.
	ProductID string         `gorm:"type:uuid;not null;index" json:"product_id"`
	IsActive  bool           `gorm:"default:true" json:"is_active"`
	CreatedAt time.Time      `gorm:"default:now()" json:"created_at,omitempty"`
	UpdatedAt time.Time      `gorm:"default:now()" json:"updated_at,omitempty"`
	DeletedAt gorm.DeletedAt `gorm:"index" json:"deleted_at,omitempty"`
}

// GearItem là một món thật, nhận ra bằng mã dán trên món ("TN-03").
type GearItem struct {
	ID        string         `gorm:"type:uuid;default:gen_random_uuid();primaryKey" json:"id"`
	TypeID    string         `gorm:"type:uuid;not null;index" json:"type_id"`
	Code      string         `gorm:"type:varchar(30);not null;uniqueIndex:idx_gear_items_code,where:deleted_at IS NULL" json:"code"`
	Serial    string         `gorm:"type:varchar(100)" json:"serial"`
	Status    string         `gorm:"type:varchar(20);not null;default:good" json:"status"`
	Photos    StringArray    `gorm:"type:jsonb" json:"photos"`
	Notes     string         `gorm:"type:text" json:"notes"`
	CreatedAt time.Time      `gorm:"default:now()" json:"created_at,omitempty"`
	UpdatedAt time.Time      `gorm:"default:now()" json:"updated_at,omitempty"`
	DeletedAt gorm.DeletedAt `gorm:"index" json:"deleted_at,omitempty"`
}

// GearRental là một lượt thuê một món. Chứng từ tiền nên không có xoá mềm.
type GearRental struct {
	ID string `gorm:"type:uuid;default:gen_random_uuid();primaryKey" json:"id"`
	// Chỉ mục duy nhất một phần: hai người cùng giao một món thì database chặn người thứ hai.
	ItemID   string `gorm:"type:uuid;not null;index;uniqueIndex:uniq_gear_rental_active,where:status = 'active'" json:"item_id"`
	TypeID   string `gorm:"type:uuid;not null;index" json:"type_id"`
	MemberID string `gorm:"type:uuid;not null;index" json:"member_id"`
	// Máy khách đang ngồi; rỗng là giao lúc khách chưa ngồi máy, tự điền khi khách đăng nhập.
	MachineID *string `gorm:"type:uuid;index" json:"machine_id"`

	// Chụp lại lúc giao: đổi giá sau này không làm sai lượt đang thuê.
	ItemCode         string `gorm:"type:varchar(30);not null" json:"item_code"`
	TypeName         string `gorm:"type:varchar(100);not null" json:"type_name"`
	PriceMode        string `gorm:"type:varchar(10);not null" json:"price_mode"`
	Price            int64  `gorm:"not null;default:0" json:"price"`
	ReplacementValue int64  `gorm:"not null;default:0" json:"replacement_value"`

	Status    string    `gorm:"type:varchar(20);not null;default:active;index" json:"status"`
	StartedAt time.Time `gorm:"type:timestamptz;not null;index" json:"started_at"`
	// Lúc khách rời máy mà chưa trả gear; nil khi khách đang ngồi. Nhận lại muộn thì tiền giờ
	// tính được tới mốc này, khách không phải trả cho quãng quầy chưa kịp thu đồ.
	LeftAt     *time.Time `gorm:"type:timestamptz" json:"left_at"`
	ReturnedAt *time.Time `gorm:"type:timestamptz" json:"returned_at"`

	// Số phút đã dùng để tính tiền: tới lúc nhận lại, hoặc tới LeftAt nếu quầy chọn tính tới đó.
	BilledMinutes int `gorm:"not null;default:0" json:"billed_minutes"`

	RentalFee int64 `gorm:"not null;default:0" json:"rental_fee"`
	DamageFee int64 `gorm:"not null;default:0" json:"damage_fee"`
	// Phần quản lý đã giảm so với số máy tính ra (tiền thuê và tiền đền).
	Discount        int64       `gorm:"not null;default:0" json:"discount"`
	ReturnCondition string      `gorm:"type:varchar(20)" json:"return_condition"`
	ReturnPhotos    StringArray `gorm:"type:jsonb" json:"return_photos"`

	// Đơn tiền thuê lập lúc giao (tính theo lượt), và đơn lập lúc nhận lại (tiền giờ, tiền đền).
	HandoverOrderID *string `gorm:"type:uuid;index" json:"handover_order_id"`
	ReturnOrderID   *string `gorm:"type:uuid;index" json:"return_order_id"`

	Note         string    `gorm:"type:text" json:"note"`
	CancelReason string    `gorm:"type:text" json:"cancel_reason"`
	CreatedBy    *string   `gorm:"type:uuid" json:"created_by"`
	ReturnedBy   *string   `gorm:"type:uuid" json:"returned_by"`
	CreatedAt    time.Time `gorm:"default:now();index" json:"created_at,omitempty"`
	UpdatedAt    time.Time `gorm:"default:now()" json:"updated_at,omitempty"`
}
