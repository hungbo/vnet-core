package main

import (
	"database/sql"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// Lược đồ lấy từ tệp History của Chrome 159, bỏ các cột không dùng.
const luocDoChrome = `
CREATE TABLE urls(id INTEGER PRIMARY KEY AUTOINCREMENT,url LONGVARCHAR,title LONGVARCHAR);
CREATE TABLE visits(id INTEGER PRIMARY KEY AUTOINCREMENT,url INTEGER NOT NULL,visit_time INTEGER NOT NULL,from_visit INTEGER,transition INTEGER DEFAULT 0 NOT NULL);
CREATE TABLE visit_source(id INTEGER PRIMARY KEY,source INTEGER NOT NULL);`

// lichSuGia là một tệp History giả, mở ở chế độ khoá độc quyền như trình duyệt đang chạy.
type lichSuGia struct {
	t    *testing.T
	path string
	db   *sql.DB
}

func taoLichSu(t *testing.T) *lichSuGia {
	t.Helper()
	path := filepath.Join(t.TempDir(), "Hồ sơ 1", "History") // dấu cách và chữ có dấu như trên máy thật
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	db, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	db.SetMaxOpenConns(1)
	t.Cleanup(func() { db.Close() })
	l := &lichSuGia{t, path, db}
	l.chay(`PRAGMA locking_mode=EXCLUSIVE`)
	l.chay(luocDoChrome)
	return l
}

func (l *lichSuGia) chay(q string, args ...any) int64 {
	l.t.Helper()
	res, err := l.db.Exec(q, args...)
	if err != nil {
		l.t.Fatalf("%s: %v", q, err)
	}
	id, _ := res.LastInsertId()
	return id
}

// Các kiểu lượt của Chromium. Số âm như trong tệp thật: cột là int32 có dấu.
const (
	lutBam       = 0x30000000         // bấm liên kết, một lượt là trọn chuỗi
	lutDauChuoi  = 0x10000001         // trang chuyển hướng đi chỗ khác
	lutCuoiChuoi = 0xa8000001 - 1<<32 // tới nơi sau khi máy chủ chuyển hướng
	lutTaiLai    = 0x30000008
	lutKhungPhu  = 0x30000003
)

func (l *lichSuGia) vao(u string, at time.Time, kieu int64) int64 {
	l.t.Helper()
	uid := l.chay(`INSERT INTO urls(url) VALUES(?)`, u)
	return l.chay(`INSERT INTO visits(url, visit_time, transition) VALUES(?,?,?)`, uid, thanhGioChrome(at), kieu)
}

func tenCac(vs []webVisit) string {
	var out []string
	for _, v := range vs {
		out = append(out, v.Domain)
	}
	return strings.Join(out, " ")
}

func TestDocLichSu_ChiLayTrangKhachMo(t *testing.T) {
	l := taoLichSu(t)
	gio := time.Date(2026, 12, 21, 10, 0, 0, 0, time.UTC)
	l.vao("https://cu.vn/", gio.Add(-time.Hour), lutBam) // trước khi quán bật ghi
	l.vao("https://www.facebook.com/tin-nhan?q=bi-mat#doan", gio.Add(time.Minute), lutBam)
	l.vao("http://chuyen.vn/x", gio.Add(2*time.Minute), lutDauChuoi)
	l.vao("https://toi-noi.vn/y", gio.Add(2*time.Minute), lutCuoiChuoi)
	l.vao("https://toi-noi.vn/y", gio.Add(3*time.Minute), lutTaiLai)
	l.vao("https://quang-cao.net/", gio.Add(3*time.Minute), lutKhungPhu)
	dongBo := l.vao("https://may-o-nha.vn/", gio.Add(4*time.Minute), lutBam)
	l.chay(`INSERT INTO visit_source(id, source) VALUES(?, 0)`, dongBo) // đồng bộ từ điện thoại của khách
	l.vao("chrome://settings/", gio.Add(5*time.Minute), lutBam)
	l.vao("http://192.168.1.2/admin", gio.Add(5*time.Minute), lutBam)
	l.vao("https://m.youtube.com/watch?v=1", gio.Add(6*time.Minute), lutBam)

	vs, pos, err := docLichSu(l.path, viTriDoc{}, gio, gio.Add(10*time.Minute))
	if err != nil {
		t.Fatalf("đọc tệp đang bị khoá: %v", err)
	}
	if got, want := tenCac(vs), "facebook.com toi-noi.vn m.youtube.com"; got != want {
		t.Errorf("lấy %q, mong %q", got, want)
	}
	if !vs[0].At.Equal(gio.Add(time.Minute)) {
		t.Errorf("giờ vào %v", vs[0].At)
	}
	// Đọc lại không có gì mới.
	vs, _, err = docLichSu(l.path, pos, gio, gio.Add(11*time.Minute))
	if err != nil || len(vs) != 0 {
		t.Errorf("đọc lần hai ra %q, lỗi %v", tenCac(vs), err)
	}
	// Không để lại tệp nào cạnh hồ sơ của khách.
	if files, _ := os.ReadDir(filepath.Dir(l.path)); len(files) > 2 { // History và History-journal của chính trình duyệt
		t.Errorf("thư mục hồ sơ có thêm tệp: %v", files)
	}
}

// Khách xoá "1 giờ qua": mã lớn nhất tụt xuống. Phần còn lại không được gửi lần nữa, lượt mở sau đó vẫn phải có.
func TestDocLichSu_XoaMotPhanKhongGuiTrung(t *testing.T) {
	l := taoLichSu(t)
	gio := time.Date(2026, 12, 21, 10, 0, 0, 0, time.UTC)
	l.vao("https://a.vn/", gio.Add(time.Minute), lutBam)
	b := l.vao("https://b.vn/", gio.Add(2*time.Minute), lutBam)
	_, pos, err := docLichSu(l.path, viTriDoc{}, gio, gio.Add(3*time.Minute))
	if err != nil {
		t.Fatal(err)
	}
	l.chay(`DELETE FROM visits WHERE id = ?`, b)
	vs, pos, err := docLichSu(l.path, pos, gio, gio.Add(4*time.Minute))
	if err != nil || len(vs) != 0 {
		t.Fatalf("sau khi xoá gửi lại %q, lỗi %v", tenCac(vs), err)
	}
	l.vao("https://c.vn/", gio.Add(5*time.Minute), lutBam)
	vs, _, err = docLichSu(l.path, pos, gio, gio.Add(6*time.Minute))
	if err != nil || tenCac(vs) != "c.vn" {
		t.Errorf("lượt mở sau khi xoá: %q, lỗi %v", tenCac(vs), err)
	}
}

func TestDocLichSu_TepHongKhongLamSapDichVu(t *testing.T) {
	path := filepath.Join(t.TempDir(), "History")
	if err := os.WriteFile(path, []byte("SQLite format 3\x00"+strings.Repeat("rác", 4000)), 0o644); err != nil {
		t.Fatal(err)
	}
	pos := viTriDoc{ID: 7}
	if _, p, err := docLichSu(path, pos, time.Now(), time.Now()); err == nil || p != pos {
		t.Errorf("tệp hỏng phải báo lỗi và giữ nguyên vị trí, được %v, %v", p, err)
	}
}

func TestTenMienCuaURL(t *testing.T) {
	for vao, ra := range map[string]string{
		"https://www.Facebook.com/a?b=c": "facebook.com",
		"http://m.zing.vn:8080/x":        "m.zing.vn",
		"https://bao.vn./":               "bao.vn",
		"ftp://tep.vn/":                  "",
		"https://localhost/":             "",
		"https://may-chu/":               "",
		"http://10.0.0.1/":               "",
		"http://[::1]/":                  "",
		"http://may-in.local/":           "",
		"about:blank":                    "",
	} {
		if got, ok := tenMienCuaURL(vao); got != ra || ok != (ra != "") {
			t.Errorf("%s → %q, mong %q", vao, got, ra)
		}
	}
}

func TestThuMucTuDongLenh(t *testing.T) {
	abs := filepath.Join(t.TempDir(), "du lieu")
	for _, c := range []struct {
		args  []string
		dir   string
		chinh bool
	}{
		{[]string{"chrome.exe", "--user-data-dir=" + abs}, abs, true},
		{[]string{"chrome.exe", `--user-data-dir="` + abs + `"`}, abs, true},
		{[]string{"chrome.exe"}, "", true},
		{[]string{"chrome.exe", "--user-data-dir=" + abs, "--type=renderer"}, "", false},
		{[]string{"chrome.exe", "--user-data-dir=tuong-doi"}, "", true},
		{[]string{"chrome.exe", "--user-data-dir=" + abs + "*"}, "", true},
	} {
		if dir, chinh := thuMucTuDongLenh(c.args); dir != c.dir || chinh != c.chinh {
			t.Errorf("%v → %q %v", c.args, dir, chinh)
		}
	}
}

// mayChuGia nhận lô và trả mã HTTP đặt sẵn.
type mayChuGia struct {
	ma int
	lo []webHistoryBatch
}

func moMayChuGia(t *testing.T) (*mayChuGia, *Config) {
	m := &mayChuGia{ma: 200}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/machines/by-code/MAY01/web-history" {
			t.Errorf("gửi tới %s", r.URL.Path)
		}
		var b webHistoryBatch
		if err := json.NewDecoder(r.Body).Decode(&b); err != nil {
			t.Error(err)
		}
		m.lo = append(m.lo, b)
		w.WriteHeader(m.ma)
	}))
	t.Cleanup(srv.Close)
	return m, &Config{ServerURL: srv.URL + "/", MachineCode: "MAY01"}
}

func TestWebHistory_MatMangThiGiuLaiVaGuiBu(t *testing.T) {
	m, cfg := moMayChuGia(t)
	l := taoLichSu(t)
	state := filepath.Join(t.TempDir(), "webhistory.json")
	h := newWebHistory(cfg, state, func() []string { return []string{l.path} })
	gio := time.Now().Truncate(time.Minute)

	h.tick(true, gio) // lượt đầu: ghi mốc bắt đầu, chưa có gì
	if len(m.lo) != 0 {
		t.Fatal("chưa có lượt nào mà đã gửi")
	}
	l.vao("https://a.vn/1", gio.Add(time.Second), lutBam)
	l.vao("https://a.vn/2", gio.Add(2*time.Second), lutBam)
	m.ma = 503
	h.tick(true, gio.Add(30*time.Second))
	l.vao("https://b.vn/", gio.Add(40*time.Second), lutBam)
	m.ma = 403 // máy chủ chưa biết IP mới của máy
	h.tick(true, gio.Add(60*time.Second))
	m.ma = 200
	h.tick(true, gio.Add(90*time.Second))

	if len(m.lo) != 4 {
		t.Fatalf("gửi %d lần, mong 4 (hỏng, hỏng, gửi lại, lô mới)", len(m.lo))
	}
	if m.lo[0].BatchID != m.lo[1].BatchID || m.lo[1].BatchID != m.lo[2].BatchID {
		t.Error("gửi lại phải giữ nguyên mã lô, không thì máy chủ đếm hai lần")
	}
	if it := m.lo[2].Items; len(it) != 1 || it[0].Domain != "a.vn" || it[0].Visits != 2 {
		t.Errorf("hai lượt cùng phút phải gộp: %+v", it)
	}
	if it := m.lo[3].Items; len(it) != 1 || it[0].Domain != "b.vn" || m.lo[3].BatchID == m.lo[2].BatchID {
		t.Errorf("lô sau: %+v", m.lo[3])
	}

	// Dịch vụ khởi động lại (tự cập nhật): đọc tiếp từ chỗ cũ, không gửi lại.
	h2 := newWebHistory(cfg, state, h.files)
	h2.tick(true, gio.Add(120*time.Second))
	if len(m.lo) != 4 {
		t.Errorf("khởi động lại dịch vụ gửi trùng: %+v", m.lo[4:])
	}
	// Tệp nằm trong thư mục khách đọc được: không được có tên miền nào.
	if data, _ := os.ReadFile(state); strings.Contains(string(data), "a.vn") || strings.Contains(string(data), "b.vn") {
		t.Errorf("tệp mốc lộ tên trang: %s", data)
	}
}

// Quán tắt ghi: không đọc, không gửi, quên phần đang chờ. Bật lại thì không lôi ra những gì khách xem trong lúc tắt.
func TestWebHistory_TatGhi(t *testing.T) {
	m, cfg := moMayChuGia(t)
	l := taoLichSu(t)
	state := filepath.Join(t.TempDir(), "webhistory.json")
	h := newWebHistory(cfg, state, func() []string { return []string{l.path} })
	gio := time.Now()
	h.tick(true, gio)
	m.ma = 500
	l.vao("https://a.vn/", gio.Add(time.Second), lutBam)
	h.tick(true, gio.Add(2*time.Second))
	m.ma, m.lo = 200, nil
	h.tick(false, gio.Add(3*time.Second))
	if _, err := os.Stat(state); !os.IsNotExist(err) {
		t.Error("tắt ghi mà tệp mốc còn")
	}
	l.vao("https://luc-tat.vn/", gio.Add(4*time.Second), lutBam)
	h.tick(false, gio.Add(5*time.Second))
	h.tick(true, gio.Add(6*time.Second))
	l.vao("https://bat-lai.vn/", gio.Add(7*time.Second), lutBam)
	h.tick(true, gio.Add(8*time.Second))
	if len(m.lo) != 1 || tenCac(m.lo[0].Items) != "bat-lai.vn" {
		t.Errorf("sau khi bật lại gửi %+v", m.lo)
	}
}

func TestWebHistory_MatMangLauThiBoLuotCu(t *testing.T) {
	m, cfg := moMayChuGia(t)
	m.ma = 500
	h := newWebHistory(cfg, filepath.Join(t.TempDir(), "s.json"), func() []string { return nil })
	gio := time.Now()
	for i := range webHistoryPendingMax + 10 {
		h.pending = append(h.pending, webVisit{Domain: "a.vn", At: gio.Add(time.Duration(i) * time.Minute), Visits: 1})
	}
	h.tick(true, gio)
	if n := len(h.pending) + len(h.inflight.Items); n != webHistoryPendingMax {
		t.Errorf("giữ %d lượt, mong %d", n, webHistoryPendingMax)
	}
	if !h.inflight.Items[0].At.Equal(gio.Add(10 * time.Minute)) {
		t.Error("phải bỏ lượt cũ nhất")
	}
	m.ma = 200
	h.tick(true, gio)
	if len(m.lo) < 11 || len(m.lo[len(m.lo)-1].Items) > webHistoryBatchMax {
		t.Errorf("chia lô sai: %d lô", len(m.lo))
	}
}

func TestWebHistoryNotice(t *testing.T) {
	if webHistoryNotice(0) != "" {
		t.Error("quán không ghi thì không có dòng báo")
	}
	if s := webHistoryNotice(30); !strings.Contains(s, "30 ngày") {
		t.Error(s)
	}
}
