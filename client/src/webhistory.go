package main

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"io"
	"log"
	"net"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/shirou/gopsutil/v3/process"
	_ "modernc.org/sqlite"
)

// Lịch sử duyệt web gửi về quầy.
//
// Dịch vụ nền đọc tệp History của Chrome, Edge, Cốc Cốc, Brave mỗi nửa phút, lấy các lượt mới, bỏ hết phần sau tên miền
// rồi gửi về máy chủ. Vì sao đọc tệp này chứ không nghe DNS: trình duyệt nhân Chromium nay tự phân giải tên, Windows
// không thấy; và một trang gọi hàng chục tên phụ (quảng cáo, ảnh, đo đạc) không tách được khỏi trang khách thật sự mở.
//
// Không thấy được: cửa sổ ẩn danh và chế độ Khách (trình duyệt không ghi gì xuống đĩa), trình duyệt khác nhóm trên.
//
// Chỉ chạy khi máy chủ bật (clientPolicy.WebHistoryDays > 0). Trên đĩa của máy trạm chỉ lưu "đã đọc tới đâu", không lưu
// tên miền nào: khách ngồi sau đọc được thư mục cài.

const (
	webHistoryEvery = 30 * time.Second
	// Máy chủ nhận tối đa bấy nhiêu lượt mỗi lô (service.WebHistoryReport).
	webHistoryBatchMax = 500
	// Mất mạng thì giữ lại tối đa chừng này lượt (đã gộp theo phút), đầy thì bỏ lượt cũ nhất.
	webHistoryPendingMax = 5000
)

// webVisit là số lượt vào một tên miền trong một phút, theo đồng hồ máy trạm.
type webVisit struct {
	Domain string    `json:"domain"`
	At     time.Time `json:"at"`
	Visits int       `json:"visits"`
}

type webHistoryBatch struct {
	BatchID string     `json:"batch_id"`
	SentAt  time.Time  `json:"sent_at"`
	Items   []webVisit `json:"items"`
}

// webHistoryState là phần lưu xuống đĩa để dịch vụ khởi động lại giữa chừng (tự cập nhật) không gửi trùng.
type webHistoryState struct {
	// Since: chỉ lấy lượt từ lúc quán bật ghi lịch sử. Không có mốc này thì lần chạy đầu gửi cả lịch sử cũ trong image,
	// và bật tính năng là lôi ra những gì khách đã xem trước khi được báo.
	Since time.Time `json:"since"`
	// Files: đường dẫn tệp History → đã đọc tới đâu.
	Files map[string]viTriDoc `json:"files"`
}

type viTriDoc struct {
	ID   int64     `json:"id"`   // mã lượt lớn nhất thấy ở lần đọc gần nhất
	Read time.Time `json:"read"` // lúc đọc lần đó
}

type webHistory struct {
	cfg       *Config
	statePath string
	files     func() []string // các tệp History đang có trên máy

	state    webHistoryState
	pending  []webVisit
	inflight *webHistoryBatch // lô đã gửi mà chưa biết kết quả: gửi lại đúng mã cũ
	chuaLuu  bool             // đã đọc lượt mới mà mốc trên đĩa còn cũ: chỉ lưu khi gửi được hết
	baoLoi   map[string]bool  // tệp đã ghi lỗi đọc vào nhật ký, để không ghi lại mỗi nửa phút
}

func newWebHistory(cfg *Config, statePath string, files func() []string) *webHistory {
	h := &webHistory{cfg: cfg, statePath: statePath, files: files, baoLoi: map[string]bool{}}
	if data, err := os.ReadFile(statePath); err == nil {
		_ = json.Unmarshal(data, &h.state)
	}
	return h
}

func webHistoryStatePath() string {
	return filepath.Join(filepath.Dir(policyFilePath()), "webhistory.json")
}

// runWebHistory chạy trong dịch vụ nền (SYSTEM): đọc được hồ sơ trình duyệt của mọi tài khoản Windows trên máy.
func runWebHistory(ctx context.Context, cfg *Config) {
	defer ghiPanic("lịch sử web")
	h := newWebHistory(cfg, webHistoryStatePath(), tepLichSuTrinhDuyet)
	t := time.NewTicker(webHistoryEvery)
	defer t.Stop()
	for {
		h.tick(currentPolicy().WebHistoryDays > 0, time.Now())
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
	}
}

// tick là một lượt: đọc lượt mới, gửi đi, gửi được hết thì ghi nhớ đã đọc tới đâu.
func (h *webHistory) tick(bat bool, now time.Time) {
	if !bat {
		// Quán tắt: quên luôn phần chưa gửi. Bật lại sau này thì tính từ lúc bật lại.
		if !h.state.Since.IsZero() {
			h.state, h.pending, h.inflight = webHistoryState{}, nil, nil
			_ = os.Remove(h.statePath)
		}
		return
	}
	if h.state.Since.IsZero() {
		h.state.Since = now
		h.save()
	}
	if h.state.Files == nil {
		h.state.Files = map[string]viTriDoc{}
	}
	for _, path := range h.files() {
		visits, pos, err := docLichSu(path, h.state.Files[path], h.state.Since, now)
		if err != nil {
			// Đọc đúng lúc trình duyệt đang ghi thì có thể hỏng một lượt: lượt sau đọc lại từ chỗ cũ.
			if !h.baoLoi[path] {
				h.baoLoi[path] = true
				log.Printf("[lịch sử web] không đọc được %s: %v", anNguoiDung(path), err)
			}
			continue
		}
		delete(h.baoLoi, path)
		h.state.Files[path] = pos
		for _, v := range visits {
			h.pending = themLuot(h.pending, v)
		}
		h.chuaLuu = h.chuaLuu || len(visits) > 0
	}
	if bo := len(h.pending) - webHistoryPendingMax; bo > 0 {
		h.pending = append([]webVisit(nil), h.pending[bo:]...)
		log.Printf("[lịch sử web] mất kết nối quá lâu, bỏ %d lượt cũ nhất", bo)
	}
	if h.flush() && h.chuaLuu {
		h.chuaLuu = false
		h.save()
	}
}

// themLuot gộp lượt vào danh sách chờ: cùng tên miền, cùng phút là một dòng. Chỉ nhìn lại vài dòng cuối vì các lượt đọc
// ra theo thứ tự thời gian.
func themLuot(list []webVisit, v webVisit) []webVisit {
	for i := len(list) - 1; i >= 0 && i >= len(list)-50; i-- {
		if list[i].Domain == v.Domain && list[i].At.Truncate(time.Minute).Equal(v.At.Truncate(time.Minute)) {
			list[i].Visits += v.Visits
			return list
		}
	}
	return append(list, v)
}

// flush gửi hết phần đang chờ; false nếu còn lại (mất mạng, máy chủ bận).
func (h *webHistory) flush() bool {
	for h.inflight != nil || len(h.pending) > 0 {
		if h.inflight == nil {
			n := min(len(h.pending), webHistoryBatchMax)
			h.inflight = &webHistoryBatch{BatchID: uuid.NewString(), Items: append([]webVisit(nil), h.pending[:n]...)}
			h.pending = h.pending[n:]
		}
		retry, err := h.send(h.inflight)
		if err != nil {
			log.Printf("[lịch sử web] không gửi được %d dòng: %v", len(h.inflight.Items), err)
			if retry {
				return false
			}
		}
		h.inflight = nil
	}
	return true
}

func (h *webHistory) send(b *webHistoryBatch) (retry bool, err error) {
	// Giờ lúc GỬI, kể cả khi gửi lại: máy chủ lấy nó để bù đồng hồ lệch của máy trạm.
	b.SentAt = time.Now()
	body, err := json.Marshal(b)
	if err != nil {
		return false, err
	}
	endpoint := fmt.Sprintf("%s/api/machines/by-code/%s/web-history",
		strings.TrimRight(h.cfg.ServerURL, "/"), url.PathEscape(h.cfg.MachineCode))
	req, err := http.NewRequest(http.MethodPost, endpoint, bytes.NewReader(body))
	if err != nil {
		return false, err
	}
	req.Header.Set("Content-Type", "application/json")
	resp, err := httpClient.Do(req)
	if err != nil {
		return true, err
	}
	defer resp.Body.Close()
	_, _ = io.Copy(io.Discard, resp.Body)
	if resp.StatusCode < 300 {
		return false, nil
	}
	// 403: máy chủ chưa biết IP mới của máy này, nhịp tim kế tiếp sẽ báo lên. Còn lại dưới 500 là lô hỏng: gửi lại vô ích.
	return resp.StatusCode >= 500 || resp.StatusCode == http.StatusForbidden, fmt.Errorf("máy chủ trả %d", resp.StatusCode)
}

func (h *webHistory) save() {
	data, err := json.Marshal(h.state)
	if err == nil {
		err = os.WriteFile(h.statePath, data, 0o600)
	}
	if err != nil {
		log.Printf("[lịch sử web] không lưu được mốc đã đọc: %v", err)
	}
}

// --- đọc tệp History -----------------------------------------------------------

// Chromium đếm giờ bằng micro giây từ 01/01/1601.
const chromeEpochUnixMicro = 11644473600 * 1_000_000

func gioChrome(v int64) time.Time      { return time.UnixMicro(v - chromeEpochUnixMicro) }
func thanhGioChrome(t time.Time) int64 { return t.UnixMicro() + chromeEpochUnixMicro }

// Mỗi lượt bấm có thể là một chuỗi chuyển hướng (http → https → trang thật): chỉ lấy lượt cuối chuỗi (CHAIN_END). Bỏ
// khung phụ trong trang (3, 4) và tải lại (8). Bỏ lượt có trong visit_source: đó là lượt đồng bộ từ điện thoại hay máy ở
// nhà của khách, hoặc nhập từ trình duyệt khác, không phải mở trên máy này.
const lichSuSQL = `SELECT v.id, v.visit_time, u.url FROM visits v JOIN urls u ON u.id = v.url
	WHERE v.id > ? AND v.visit_time >= ? AND (v.transition & 0x20000000) != 0 AND (v.transition & 0xff) NOT IN (3, 4, 8)
	AND NOT EXISTS (SELECT 1 FROM visit_source s WHERE s.id = v.id)
	ORDER BY v.id LIMIT 5000` // = docMoiLuot

const docMoiLuot = 5000

// docLichSu đọc các lượt mới từ vị trí pos và không sớm hơn since, trả kèm vị trí mới.
//
// Mã lớn nhất tụt xuống nghĩa là khách vừa xoá một phần lịch sử, hoặc hồ sơ bị xoá rồi tạo lại. Không đoán được trường hợp
// nào, nên lần đó lấy theo giờ: chỉ những lượt sau lần đọc trước. Lấy lại theo mã từ đầu là gửi trùng phần chưa bị xoá.
//
// Trình duyệt giữ khoá độc quyền trên tệp suốt lúc chạy, mở bình thường là "database is locked". immutable=1 đọc thẳng
// tệp, không khoá, không chép ra chỗ khác, không ghi gì cạnh nó. Đổi lại, đọc đúng lúc trình duyệt đang ghi có thể ra lỗi.
func docLichSu(path string, pos viTriDoc, since, now time.Time) (visits []webVisit, moi viTriDoc, err error) {
	defer func() {
		if r := recover(); r != nil {
			visits, moi, err = nil, pos, fmt.Errorf("tệp lịch sử hỏng: %v", r)
		}
	}()
	slash := filepath.ToSlash(path)
	if !strings.HasPrefix(slash, "/") { // C:/Users/... → file:///C:/Users/...
		slash = "/" + slash
	}
	db, err := sql.Open("sqlite", (&url.URL{Scheme: "file", Path: slash, RawQuery: "mode=ro&immutable=1"}).String())
	if err != nil {
		return nil, pos, err
	}
	defer db.Close()

	var lonNhat sql.NullInt64
	if err := db.QueryRow(`SELECT MAX(id) FROM visits`).Scan(&lonNhat); err != nil {
		return nil, pos, err
	}
	moi = viTriDoc{ID: lonNhat.Int64, Read: now}
	after := pos.ID
	if moi.ID < after {
		after, since = 0, pos.Read
	}
	if moi.ID == after {
		return nil, moi, nil
	}
	rows, err := db.Query(lichSuSQL, after, thanhGioChrome(since))
	if err != nil {
		return nil, pos, err
	}
	defer rows.Close()
	n := 0
	for rows.Next() {
		var id, at int64
		var raw string
		if err := rows.Scan(&id, &at, &raw); err != nil {
			return nil, pos, err
		}
		if n++; n == docMoiLuot {
			moi.ID = id // còn nữa: lượt sau đọc tiếp từ đây
		}
		if d, ok := tenMienCuaURL(raw); ok {
			visits = append(visits, webVisit{Domain: d, At: gioChrome(at), Visits: 1})
		}
	}
	if err := rows.Err(); err != nil {
		return nil, pos, err
	}
	return visits, moi, nil
}

// tenMienCuaURL bỏ mọi thứ trừ tên miền. Địa chỉ trong mạng quán (máy chủ VNET, router) và địa chỉ IP thì không lấy.
func tenMienCuaURL(raw string) (string, bool) {
	u, err := url.Parse(raw)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") {
		return "", false
	}
	host := strings.TrimPrefix(strings.TrimSuffix(strings.ToLower(u.Hostname()), "."), "www.")
	if !strings.Contains(host, ".") || len(host) > 253 || net.ParseIP(host) != nil ||
		strings.HasSuffix(host, ".local") || strings.HasSuffix(host, ".localhost") {
		return "", false
	}
	return host, true
}

// --- tìm hồ sơ trình duyệt ------------------------------------------------------

// Thư mục "User Data" mặc định, tính từ %LOCALAPPDATA% của từng tài khoản Windows.
var thuMucTrinhDuyet = []string{
	`Google\Chrome\User Data`,
	`Microsoft\Edge\User Data`,
	`CocCoc\Browser\User Data`,
	`BraveSoftware\Brave-Browser\User Data`,
}

// tepLichSuTrinhDuyet liệt kê tệp History của mọi hồ sơ (Default, Profile 1…), gồm cả trình duyệt đang chạy với thư mục
// dữ liệu riêng (--user-data-dir), như bản chạy từ ổ game.
func tepLichSuTrinhDuyet() []string {
	var dirs []string
	if osIsWindows {
		o := os.Getenv("SystemDrive")
		if o == "" {
			o = "C:"
		}
		for _, d := range thuMucTrinhDuyet {
			dirs = append(dirs, o+`\Users\*\AppData\Local\`+d)
		}
	}
	dirs = append(dirs, thuMucDangChay()...)
	var out []string
	seen := map[string]bool{}
	for _, d := range dirs {
		files, _ := filepath.Glob(filepath.Join(d, "*", "History"))
		for _, f := range files {
			if k := strings.ToLower(f); !seen[k] {
				seen[k] = true
				out = append(out, f)
			}
		}
	}
	return out
}

// Tên tiến trình của các trình duyệt trên ("browser" là Cốc Cốc).
var tienTrinhTrinhDuyet = map[string]bool{"chrome": true, "msedge": true, "browser": true, "brave": true}

func thuMucDangChay() []string {
	procs, err := process.Processes()
	if err != nil {
		return nil
	}
	var out []string
	xong := map[string]bool{}
	for _, p := range procs {
		ten, err := p.Name()
		ten = chuanTenTienTrinh(ten)
		// Một trình duyệt đẻ hàng chục tiến trình con: thấy tiến trình chính của nó rồi thì thôi.
		if err != nil || !tienTrinhTrinhDuyet[ten] || xong[ten] {
			continue
		}
		args, err := p.CmdlineSlice()
		if err != nil {
			continue
		}
		if dir, chinh := thuMucTuDongLenh(args); chinh {
			xong[ten] = true
			if dir != "" {
				out = append(out, dir)
			}
		}
	}
	return out
}

// thuMucTuDongLenh đọc --user-data-dir từ dòng lệnh; chinh là false với tiến trình con (--type=renderer…).
func thuMucTuDongLenh(args []string) (dir string, chinh bool) {
	for _, a := range args {
		if strings.HasPrefix(a, "--type=") {
			return "", false
		}
		if v, ok := strings.CutPrefix(a, "--user-data-dir="); ok {
			dir = strings.Trim(v, `"`)
		}
	}
	// Đường dẫn tương đối tính từ thư mục của trình duyệt, không đoán được từ đây; ký tự đại diện thì Glob hiểu sai.
	if !filepath.IsAbs(dir) || strings.ContainsAny(dir, `*?[`) {
		dir = ""
	}
	return dir, true
}

// --- báo cho khách ---------------------------------------------------------------

// webHistoryNotice là dòng báo cho khách ở màn hình khoá, màn chính và mục Thông tin; rỗng khi quán không ghi lịch sử.
func webHistoryNotice(days int) string {
	if days <= 0 {
		return ""
	}
	return fmt.Sprintf("Quán lưu tên các trang web đã mở trên máy này kèm tài khoản đang chơi, giữ %d ngày. "+
		"Không lưu nội dung trang, từ khoá tìm kiếm hay mật khẩu.", days)
}

// GetWebHistoryNotice cho giao diện hỏi dòng báo theo chính sách đang áp.
func (a *App) GetWebHistoryNotice() string {
	return webHistoryNotice(currentPolicy().WebHistoryDays)
}
