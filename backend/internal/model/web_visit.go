package model

import "time"

// WebVisit là một ô lịch sử duyệt web: một máy, trong một phiên chơi, vào một tên miền, trong một giờ đồng hồ.
//
// Gộp theo giờ để bảng không phình: vào cùng trang mười lần trong giờ đó vẫn là một dòng, chỉ tăng Visits. Chỉ giữ tên
// miền, không giữ địa chỉ đầy đủ: đường dẫn và từ khoá tìm kiếm là chuyện riêng của khách.
type WebVisit struct {
	ID        string `gorm:"type:uuid;default:gen_random_uuid();primaryKey" json:"id"`
	MachineID string `gorm:"type:uuid;not null;uniqueIndex:idx_web_visits_bucket,priority:1" json:"machine_id"`
	// SessionID là mã phiên chơi, rỗng khi máy không có phiên nào. Chuỗi rỗng chứ không phải NULL: PostgreSQL coi hai
	// NULL là khác nhau trong chỉ mục duy nhất, dùng NULL thì máy không có hội viên mỗi lần gửi lại đẻ thêm dòng.
	SessionID string    `gorm:"type:varchar(36);not null;default:'';uniqueIndex:idx_web_visits_bucket,priority:2" json:"session_id"`
	Domain    string    `gorm:"type:varchar(253);not null;uniqueIndex:idx_web_visits_bucket,priority:3" json:"domain"`
	HourStart time.Time `gorm:"type:timestamptz;not null;uniqueIndex:idx_web_visits_bucket,priority:4" json:"hour_start"`
	MemberID  *string   `gorm:"type:uuid;index" json:"member_id"`
	FirstAt   time.Time `gorm:"type:timestamptz;not null;index" json:"first_at"`
	LastAt    time.Time `gorm:"type:timestamptz;not null" json:"last_at"`
	Visits    int       `gorm:"not null;default:1" json:"visits"`
}
