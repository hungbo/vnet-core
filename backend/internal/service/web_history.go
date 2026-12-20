package service

import (
	"errors"
	"fmt"
	"net"
	"regexp"
	"sort"
	"strings"
	"time"

	"github.com/vnet/core/internal/model"
	"github.com/vnet/core/pkg/pagination"
	"github.com/vnet/core/pkg/utils"
	"golang.org/x/net/publicsuffix"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

// Lịch sử duyệt web của máy trạm.
//
// Máy trạm (dịch vụ nền) đọc lịch sử của trình duyệt, bỏ hết phần sau tên miền rồi gửi về theo lô. Máy chủ gắn mỗi lượt
// với hội viên đang ngồi máy LÚC ĐÓ, gộp theo giờ và tự xoá sau số ngày quán đặt.

// Hai khoá trong nhóm cài đặt "client": công tắc ghi lịch sử và số ngày giữ.
const (
	WebHistoryEnabledKey = "web_history_enabled"
	WebHistoryDaysKey    = "web_history_days"

	defaultWebHistoryDays = 30
	maxWebHistoryDays     = 365
)

// webHistoryDaysKept là số ngày giữ, không kể công tắc: tắt ghi thì dòng cũ vẫn phải hết hạn và bị xoá.
func webHistoryDaysKept(m map[string]string) int {
	d := settingInt(m, WebHistoryDaysKey, defaultWebHistoryDays)
	if d < 1 {
		return 1
	}
	if d > maxWebHistoryDays {
		return maxWebHistoryDays
	}
	return int(d)
}

// webHistoryDays là con số gửi xuống máy trạm: số ngày giữ, hoặc 0 khi quán tắt ghi lịch sử.
func webHistoryDays(m map[string]string) int {
	if !settingBool(m, WebHistoryEnabledKey, true) {
		return 0
	}
	return webHistoryDaysKept(m)
}

type WebHistoryService struct {
	db    *gorm.DB
	audit *AuditService
}

func NewWebHistoryService(db *gorm.DB, audit *AuditService) *WebHistoryService {
	return &WebHistoryService{db: db, audit: audit}
}

// --- nhận từ máy trạm --------------------------------------------------------

// ErrWebHistoryMayLa: lô không tới từ IP của máy mang mã đó. Máy trạm giữ lô lại gửi sau (IP vừa đổi thì nhịp tim kế
// tiếp mới báo lên).
var ErrWebHistoryMayLa = errors.New("lịch sử web không tới từ địa chỉ IP của máy này")

type WebVisitInput struct {
	Domain string    `json:"domain"`
	At     time.Time `json:"at"`
	Visits int       `json:"visits"`
}

type WebHistoryReport struct {
	// BatchID: mã lô do máy trạm sinh. Gửi lại vì không nhận được câu trả lời thì vẫn mã cũ, và không bị đếm hai lần.
	BatchID string `json:"batch_id" binding:"required,max=36"`
	// SentAt là giờ của máy trạm lúc gửi: lệch bao nhiêu so với giờ máy chủ thì At của cả lô được bù bấy nhiêu.
	SentAt time.Time       `json:"sent_at" binding:"required"`
	Items  []WebVisitInput `json:"items" binding:"required,min=1,max=500"`
}

// Chỉ nhận tên miền thật. Route không cần đăng nhập nên chuỗi gửi lên có thể là bất cứ thứ gì, và nó sẽ hiện trên trang
// quản trị rồi được đem đi chặn.
var tenMienHopLe = regexp.MustCompile(`^([a-z0-9_]([a-z0-9_-]{0,61}[a-z0-9_])?\.)+[a-z0-9]([a-z0-9-]{0,61}[a-z0-9])?$`)

func chuanHoaTenMienVao(raw string) (string, bool) {
	d := normalizeDomain(raw)
	if len(d) > 253 || !tenMienHopLe.MatchString(d) || net.ParseIP(d) != nil {
		return "", false
	}
	return d, true
}

const maxVisitsPerItem = 1000

// Giờ của từng lượt do máy trạm khai, mà đúng IP chỉ chứng minh là gửi từ máy đó: khách đang ngồi cũng tự gửi được. Để tự
// do thì họ gửi lượt lùi ngày và gán trang web cho hội viên đã ngồi máy này tuần trước. Ba mốc chặn việc đó:
const (
	// Lượt cũ hơn chừng này thì bỏ. Máy trạm giữ phần chưa gửi trong bộ nhớ, đủ cho một ngày mất mạng.
	webHistoryMaxAge = 24 * time.Hour
	// Chỉ gắn hội viên của phiên đang chạy, hoặc phiên vừa kết thúc trong chừng này (lượt cuối gửi sau khi khách trả máy).
	// Không mất gì khi mất mạng lâu: máy im quá 2 phút là máy chủ đã đóng phiên tại nhịp tim cuối, lượt sau đó vốn không
	// thuộc phiên nào.
	webHistoryEndedSession = 10 * time.Minute
	// Với phiên đã kết thúc, chỉ nhận lượt trong chừng này cuối phiên: máy trạm gửi mỗi nửa phút nên phần chưa kịp gửi không
	// bao giờ dài hơn. Không có mốc này thì người ngồi ngay sau bịa được lượt cho cả buổi của khách vừa về.
	webHistoryEndedTail = 5 * time.Minute
)

// Record ghi một lô của máy mang mã code, gửi từ ip. Trả số dòng đã ghi (0 khi quán tắt ghi lịch sử hoặc lô đã nhận rồi).
func (s *WebHistoryService) Record(code, ip string, req *WebHistoryReport) (int, error) {
	var machine model.Machine
	if err := s.db.Select("id, ip_address").Where("machine_code = ?", code).First(&machine).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return 0, ErrWebHistoryMayLa
		}
		return 0, err
	}
	if ip == "" || machine.IPAddress != ip {
		return 0, ErrWebHistoryMayLa
	}
	if webHistoryDays(settingsGroup(s.db, ClientGroup)) == 0 {
		return 0, nil
	}

	now := time.Now()
	lech := now.Sub(req.SentAt)
	cutoff := now.Add(-webHistoryMaxAge)
	var items []WebVisitInput
	for _, it := range req.Items {
		d, ok := chuanHoaTenMienVao(it.Domain)
		at := it.At.Add(lech)
		if !ok || at.Before(cutoff) {
			continue
		}
		if at.After(now) {
			at = now
		}
		items = append(items, WebVisitInput{Domain: d, At: at, Visits: min(max(it.Visits, 1), maxVisitsPerItem)})
	}
	if len(items) == 0 {
		return 0, nil
	}
	sort.Slice(items, func(i, j int) bool { return items[i].At.Before(items[j].At) })

	var sessions []model.MachineSession
	if err := s.db.Select("id, member_id, started_at, ended_at").
		Where("machine_id = ? AND started_at <= ? AND (ended_at IS NULL OR ended_at >= ?)",
			machine.ID, items[len(items)-1].At, now.Add(-webHistoryEndedSession)).
		Order("started_at desc").Find(&sessions).Error; err != nil {
		return 0, err
	}

	rows := gopLuotVaoWeb(machine.ID, items, sessions)
	err := s.db.Transaction(func(tx *gorm.DB) error {
		// Không dùng giuKhoaIdempotency: nó coi MỌI lỗi chèn là trùng, mà ở đây "trùng" nghĩa là báo máy trạm bỏ lô đi.
		khoa := tx.Clauses(clause.OnConflict{DoNothing: true}).
			Create(&model.IdempotencyKey{Key: "web:" + req.BatchID, Scope: "web_history"})
		if khoa.Error != nil {
			return khoa.Error
		}
		if khoa.RowsAffected == 0 {
			return ErrDuplicateRequest
		}
		return tx.Clauses(clause.OnConflict{
			Columns: []clause.Column{{Name: "machine_id"}, {Name: "session_id"}, {Name: "domain"}, {Name: "hour_start"}},
			DoUpdates: clause.Assignments(map[string]interface{}{
				"visits":   gorm.Expr("web_visits.visits + excluded.visits"),
				"first_at": gorm.Expr("LEAST(web_visits.first_at, excluded.first_at)"),
				"last_at":  gorm.Expr("GREATEST(web_visits.last_at, excluded.last_at)"),
			}),
		}).Create(&rows).Error
	})
	if errors.Is(err, ErrDuplicateRequest) {
		return 0, nil
	}
	if err != nil {
		return 0, err
	}
	return len(rows), nil
}

// gopLuotVaoWeb gộp các lượt (đã xếp theo giờ) thành dòng của bảng: một dòng cho mỗi phiên + tên miền + giờ.
//
// Phiên tìm theo giờ của LƯỢT, không theo phiên đang chạy lúc nhận: lượt cuối của khách vừa trả máy hay tới sau khi khách
// mới đã ngồi vào. sessions chỉ gồm phiên còn được phép gắn (webHistoryEndedSession).
func gopLuotVaoWeb(machineID string, items []WebVisitInput, sessions []model.MachineSession) []model.WebVisit {
	var rows []model.WebVisit
	viTri := map[string]int{}
	for _, it := range items {
		sid, member := "", (*string)(nil)
		for _, ss := range sessions { // mới nhất trước
			if !ss.StartedAt.After(it.At) && (ss.EndedAt == nil ||
				!ss.EndedAt.Before(it.At) && ss.EndedAt.Sub(it.At) <= webHistoryEndedTail) {
				sid, member = ss.ID, ss.MemberID
				break
			}
		}
		gio := it.At.Truncate(time.Hour)
		key := sid + "|" + it.Domain + "|" + gio.Format(time.RFC3339)
		if i, ok := viTri[key]; ok {
			rows[i].Visits += it.Visits
			rows[i].LastAt = it.At
			continue
		}
		viTri[key] = len(rows)
		rows = append(rows, model.WebVisit{
			MachineID: machineID, SessionID: sid, MemberID: member, Domain: it.Domain,
			HourStart: gio, FirstAt: it.At, LastAt: it.At, Visits: it.Visits,
		})
	}
	return rows
}

// --- trang quản trị ----------------------------------------------------------

type WebHistoryFilter struct {
	Machine  string `form:"machine" json:"machine,omitempty"` // một phần mã máy
	Member   string `form:"member" json:"member,omitempty"`   // một phần tên đăng nhập, họ tên hoặc số điện thoại
	Domain   string `form:"domain" json:"domain,omitempty"`   // một phần tên miền
	DateFrom string `form:"date_from" json:"date_from,omitempty"`
	DateTo   string `form:"date_to" json:"date_to,omitempty"`
}

// WebHistoryRow là một dòng của danh sách chi tiết.
type WebHistoryRow struct {
	ID             string    `json:"id"`
	MachineCode    string    `json:"machine_code"`
	MemberUsername string    `json:"member_username"`
	MemberName     string    `json:"member_name"`
	Domain         string    `json:"domain"`
	FirstAt        time.Time `json:"first_at"`
	LastAt         time.Time `json:"last_at"`
	Visits         int       `json:"visits"`

	Site  string         `gorm:"-" json:"site"`
	Block *WebBlockState `gorm:"-" json:"block"`
}

// WebHistoryTopRow là một tên miền trong bảng "vào nhiều nhất".
type WebHistoryTopRow struct {
	Domain   string    `json:"domain"`
	Visits   int64     `json:"visits"`
	Machines int64     `json:"machines"`
	Members  int64     `json:"members"`
	LastAt   time.Time `json:"last_at"`

	Site  string         `gorm:"-" json:"site"`
	Block *WebBlockState `gorm:"-" json:"block"`
}

// timLichSuWeb là câu truy vấn chung của hai danh sách, đã lọc. Dùng Table chứ không dùng Model nên không lọc
// deleted_at: máy hay hội viên đã xoá thì dòng cũ vẫn phải hiện đúng tên.
func (s *WebHistoryService) timLichSuWeb(f *WebHistoryFilter) *gorm.DB {
	q := s.db.Table("web_visits AS v").
		Joins("LEFT JOIN machines m ON m.id = v.machine_id").
		Joins("LEFT JOIN members mb ON mb.id = v.member_id")
	like := func(v string) string { return "%" + strings.TrimSpace(v) + "%" }
	if strings.TrimSpace(f.Machine) != "" {
		q = q.Where("m.machine_code ILIKE ?", like(f.Machine))
	}
	if strings.TrimSpace(f.Member) != "" {
		v := like(f.Member)
		q = q.Where("(mb.username ILIKE ? OR mb.full_name ILIKE ? OR mb.phone ILIKE ?)", v, v, v)
	}
	if strings.TrimSpace(f.Domain) != "" {
		q = q.Where("v.domain ILIKE ?", like(f.Domain))
	}
	// Mốc ngày theo giờ Việt Nam, cùng khuôn với AuditService.List.
	if t, err := time.ParseInLocation("2006-01-02", f.DateFrom, utils.VietnamLocation()); err == nil {
		q = q.Where("v.first_at >= ?", utils.StartOfDay(t))
	}
	if t, err := time.ParseInLocation("2006-01-02", f.DateTo, utils.VietnamLocation()); err == nil {
		q = q.Where("v.first_at <= ?", utils.EndOfDay(t))
	}
	return q
}

func (s *WebHistoryService) List(p *pagination.Params, f *WebHistoryFilter) (*pagination.Result, error) {
	var total int64
	if err := s.timLichSuWeb(f).Count(&total).Error; err != nil {
		return nil, err
	}
	rows := []WebHistoryRow{}
	if err := s.timLichSuWeb(f).
		Select(`v.id, COALESCE(m.machine_code, '') AS machine_code, COALESCE(mb.username, '') AS member_username,
			COALESCE(mb.full_name, '') AS member_name, v.domain, v.first_at, v.last_at, v.visits`).
		Order(pagination.OrderBy(p, map[string]string{
			"machine_code":    "m.machine_code",
			"member_username": "mb.username",
			"domain":          "v.domain",
			"first_at":        "v.first_at",
			"last_at":         "v.last_at",
			"visits":          "v.visits",
		}, "v.last_at desc, v.id")).
		Offset((p.Page - 1) * p.PageSize).Limit(p.PageSize).Scan(&rows).Error; err != nil {
		return nil, err
	}
	domains := make([]string, len(rows))
	for i := range rows {
		domains[i] = rows[i].Domain
	}
	daChan, err := s.trangThaiChan(domains)
	if err != nil {
		return nil, err
	}
	for i := range rows {
		rows[i].Site, rows[i].Block = tenMienGoc(rows[i].Domain), daChan[rows[i].Domain]
	}
	return pagination.NewResult(rows, total, p), nil
}

func (s *WebHistoryService) Top(p *pagination.Params, f *WebHistoryFilter) (*pagination.Result, error) {
	var total int64
	if err := s.timLichSuWeb(f).Distinct("v.domain").Count(&total).Error; err != nil {
		return nil, err
	}
	rows := []WebHistoryTopRow{}
	if err := s.timLichSuWeb(f).
		Select(`v.domain, SUM(v.visits) AS visits, COUNT(DISTINCT v.machine_id) AS machines,
			COUNT(DISTINCT v.member_id) AS members, MAX(v.last_at) AS last_at`).
		Group("v.domain").
		Order(pagination.OrderBy(p, map[string]string{
			"domain":   "v.domain",
			"visits":   "visits",
			"machines": "machines",
			"members":  "members",
			"last_at":  "last_at",
		}, "visits desc, v.domain")).
		Offset((p.Page - 1) * p.PageSize).Limit(p.PageSize).Scan(&rows).Error; err != nil {
		return nil, err
	}
	domains := make([]string, len(rows))
	for i := range rows {
		domains[i] = rows[i].Domain
	}
	daChan, err := s.trangThaiChan(domains)
	if err != nil {
		return nil, err
	}
	for i := range rows {
		rows[i].Site, rows[i].Block = tenMienGoc(rows[i].Domain), daChan[rows[i].Domain]
	}
	return pagination.NewResult(rows, total, p), nil
}

// LogView ghi một lần xem vào Nhật ký hoạt động: đây là dữ liệu riêng tư của khách, chủ quán phải biết ai đã xem gì.
// middleware.StaffActionLog chỉ ghi thao tác thay đổi dữ liệu nên không bao giờ thấy lần xem.
func (s *WebHistoryService) LogView(userID, ip, view string, page int, f *WebHistoryFilter) {
	var actor *string
	if userID != "" {
		actor = &userID
	}
	_ = s.audit.Log(&LogAuditRequest{
		Action: "view", EntityType: "web_history", UserID: actor, IPAddress: ip,
		Description: "Xem lịch sử web của máy trạm",
		Metadata:    map[string]interface{}{"view": view, "page": page, "filter": f},
	})
}

// tenMienGoc: "m.facebook.com" → "facebook.com", "tin.bao.com.vn" → "bao.com.vn". Để nút Thêm chặn đề nghị chặn cả trang
// chứ không chỉ đúng tên con vừa thấy. Không tách được thì trả chính nó.
func tenMienGoc(domain string) string {
	if g, err := publicsuffix.EffectiveTLDPlusOne(domain); err == nil {
		return g
	}
	return domain
}

// --- trang này đã bị chặn chưa -------------------------------------------------

// WebBlockState: những luật đang bật phủ lên một tên miền. nil là chưa bị chặn.
type WebBlockState struct {
	Scope     string   `json:"scope"`               // "all": mọi máy; "groups": chỉ các nhóm trong Groups
	Groups    []string `json:"groups"`              // tên nhóm máy, khi Scope là "groups"
	Scheduled bool     `json:"scheduled,omitempty"` // chỉ chặn trong khung giờ đã đặt
}

// tenMienThuoc: name là chính pattern hoặc một tên con của nó.
func tenMienThuoc(name, pattern string) bool {
	return name == pattern || strings.HasSuffix(name, "."+pattern)
}

type luatChan struct {
	model.WebsiteBlockingRule
	nhom  []string // tên nhóm máy; rỗng là mọi máy
	coGio bool     // có lịch áp dụng, tức không phải 24/7
}

func (s *WebHistoryService) trangThaiChan(domains []string) (map[string]*WebBlockState, error) {
	out := map[string]*WebBlockState{}
	if len(domains) == 0 {
		return out, nil
	}
	var rules []model.WebsiteBlockingRule
	if err := s.db.Where("is_active = ?", true).Find(&rules).Error; err != nil {
		return nil, err
	}
	if len(rules) == 0 {
		return out, nil
	}
	var nhom []struct{ RuleID, Name string }
	if err := s.db.Table("website_rule_mappings AS w").Select("w.rule_id, COALESCE(g.name, '') AS name").
		Joins("LEFT JOIN machine_groups g ON g.id = w.machine_group_id").
		Where("w.machine_group_id IS NOT NULL").Order("g.name").Scan(&nhom).Error; err != nil {
		return nil, err
	}
	var coGio []string
	if err := s.db.Model(&model.WebsiteBlockingSchedule{}).Where("is_active = ?", true).
		Distinct().Pluck("rule_id", &coGio).Error; err != nil {
		return nil, err
	}
	luat := make([]luatChan, len(rules))
	for i, r := range rules {
		luat[i].WebsiteBlockingRule = r
		for _, n := range nhom {
			if n.RuleID == r.ID {
				luat[i].nhom = append(luat[i].nhom, n.Name)
			}
		}
		for _, id := range coGio {
			luat[i].coGio = luat[i].coGio || id == r.ID
		}
	}
	for _, d := range domains {
		if _, ok := out[d]; !ok {
			out[d] = tinhTrangThaiChan(d, luat)
		}
	}
	return out, nil
}

// tinhTrangThaiChan: luật áp cho mọi máy thắng luật theo nhóm, luật 24/7 thắng luật theo giờ. Luật Cho phép áp cho mọi
// máy, 24/7 và cụ thể ít nhất bằng luật chặn thì mở lại trang (cùng cách máy trạm chọn, webBlocker.chan).
func tinhTrangThaiChan(domain string, luat []luatChan) *WebBlockState {
	choPhep := -1
	for _, l := range luat {
		if l.RuleType == RuleTypeAllow && len(l.nhom) == 0 && !l.coGio && tenMienThuoc(domain, l.Pattern) {
			choPhep = max(choPhep, len(l.Pattern))
		}
	}
	var kq *WebBlockState
	for _, l := range luat {
		if l.RuleType != RuleTypeBlock || !tenMienThuoc(domain, l.Pattern) || len(l.Pattern) <= choPhep {
			continue
		}
		moi := &WebBlockState{Scope: "all", Groups: l.nhom, Scheduled: l.coGio}
		if len(l.nhom) > 0 {
			moi.Scope = "groups"
		}
		switch {
		case kq == nil, kq.Scope == "groups" && moi.Scope == "all":
			kq = moi
		case kq.Scope == moi.Scope:
			kq.Scheduled = kq.Scheduled && moi.Scheduled
			for _, g := range moi.Groups {
				if !coTrong(kq.Groups, g) {
					kq.Groups = append(kq.Groups, g)
				}
			}
		}
	}
	if kq != nil && kq.Groups == nil {
		kq.Groups = []string{}
	}
	return kq
}

func coTrong(list []string, v string) bool {
	for _, x := range list {
		if x == v {
			return true
		}
	}
	return false
}

// --- dọn và kiểm cài đặt -------------------------------------------------------

// PruneWebHistory xoá lịch sử web và nhật ký vi phạm quá hạn giữ. Vi phạm cũng là tên trang khách đã mở, nên theo cùng
// một hạn.
func PruneWebHistory(db *gorm.DB) (int64, error) {
	cutoff := time.Now().AddDate(0, 0, -webHistoryDaysKept(settingsGroup(db, ClientGroup)))
	a := db.Where("first_at < ?", cutoff).Delete(&model.WebVisit{})
	if a.Error != nil {
		return 0, a.Error
	}
	b := db.Where("blocked_at < ?", cutoff).Delete(&model.WebsiteBlockingViolation{})
	return a.RowsAffected + b.RowsAffected, b.Error
}

// kiemTraCaiDatLichSuWeb từ chối số ngày ngoài khoảng ngay lúc lưu, để quản trị viên thấy lỗi thay vì bị ép ngầm.
func kiemTraCaiDatLichSuWeb(in map[string]interface{}) error {
	v, ok := in[WebHistoryDaysKey]
	if !ok || v == nil {
		return nil
	}
	n := settingInt(map[string]string{"v": strings.TrimSpace(fmt.Sprint(v))}, "v", -1)
	if n < 1 || n > maxWebHistoryDays {
		return fmt.Errorf("số ngày giữ lịch sử web phải từ 1 đến %d", maxWebHistoryDays)
	}
	return nil
}
