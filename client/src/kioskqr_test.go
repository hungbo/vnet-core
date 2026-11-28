package main

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"
)

// Nút QR của màn khoá native chỉ trao khoá khi nó còn giữ khoá và không có lần vào máy
// nào khác đang chạy. Máy đã mở bằng đường khác thì im lặng thôi (cửa sổ đang đóng); còn
// lại thì báo câu tiếng Việt cho khách.
func TestTraoKhoaChoQR(t *testing.T) {
	cases := []struct {
		ten                      string
		nativeGiu, gui, khoiPhuc bool
		trao, coLoi              bool
	}{
		{"màn khoá native đang giữ, không có gì chạy chồng: trao", true, false, false, true, false},
		{"đã mở bằng đường khác: không làm gì, không lỗi", false, false, false, false, false},
		{"đã mở, kể cả còn cờ đang gửi: không lỗi", false, true, true, false, false},
		{"Vào máy đang gọi máy chủ: lần đó đi trước", true, true, false, false, true},
		{"đang khôi phục phiên cũ", true, false, true, false, true},
	}
	for _, c := range cases {
		trao, err := traoKhoaChoQR(c.nativeGiu, c.gui, c.khoiPhuc)
		if trao != c.trao || (err != nil) != c.coLoi {
			t.Errorf("%s: traoKhoaChoQR = %v, %v; mong %v, lỗi=%v", c.ten, trao, err, c.trao, c.coLoi)
		}
	}
}

func TestChoDen(t *testing.T) {
	if !choDen(func() bool { return true }, 0, time.Millisecond) {
		t.Error("điều kiện đúng ngay mà vẫn báo hết hạn")
	}
	var mu sync.Mutex
	dung := false
	time.AfterFunc(20*time.Millisecond, func() { mu.Lock(); dung = true; mu.Unlock() })
	if !choDen(func() bool { mu.Lock(); defer mu.Unlock(); return dung }, time.Second, time.Millisecond) {
		t.Error("điều kiện đúng sau 20ms mà báo hết hạn")
	}
	bd := time.Now()
	if choDen(func() bool { return false }, 30*time.Millisecond, time.Millisecond) {
		t.Error("điều kiện không bao giờ đúng mà báo xong")
	}
	if time.Since(bd) > time.Second {
		t.Error("chờ quá lâu so với hạn")
	}
}

// Trang chưa nạp xong trong hạn: báo lỗi, màn khoá native vẫn giữ khoá. Máy đã mở bằng
// đường khác: không làm gì. Cả hai đều không đụng tới cửa sổ Wails (a.ctx rỗng ở đây).
func TestNativeMoQR_KhongTraoKhiChuaDuocPhep(t *testing.T) {
	cu := nativeQRChoTrang
	t.Cleanup(func() {
		nativeQRChoTrang = cu
		nativeState.Store(nlChoHien)
		nativeLockRestoring(false)
	})
	nativeQRChoTrang = 30 * time.Millisecond
	a := &App{startupDone: make(chan struct{})}
	close(a.startupDone)

	nativeState.Store(nlGiuKhoa)
	if err := a.nativeMoQR(); err == nil {
		t.Error("trang chưa nạp mà vẫn trao khoá")
	}
	if !nativeLockOwns() {
		t.Error("trao hỏng mà màn khoá native thôi giữ khoá")
	}

	a.domSan.Store(true)
	nativeLockRestoring(true)
	if err := a.nativeMoQR(); err == nil || !nativeLockOwns() {
		t.Errorf("đang khôi phục phiên mà vẫn trao khoá (err=%v)", err)
	}
	nativeLockRestoring(false)

	a.token = "tok" // Go giữ một lần đăng nhập trang chưa nhận
	if err := a.nativeMoQR(); err == nil || !nativeLockOwns() {
		t.Errorf("đã có lần đăng nhập mà vẫn trao khoá (err=%v)", err)
	}
	a.token = ""

	nativeState.Store(nlDaTra)
	if err := a.nativeMoQR(); err != nil {
		t.Errorf("máy đã mở bằng đường khác mà báo lỗi: %v", err)
	}
}

// Mã nhận của mã QR màn hình khoá đi qua ?token=: nhật ký không được ghi nó.
func TestLogURL(t *testing.T) {
	cases := []struct{ vao, mong string }{
		{"http://may-chu/api/kiosk/qr/abc?machine_code=KT-01&token=bimat", "http://may-chu/api/kiosk/qr/abc?machine_code=KT-01&token=***"},
		{"http://may-chu/api/kiosk/qr-options?machine_code=KT-01", "http://may-chu/api/kiosk/qr-options?machine_code=KT-01"},
		{"http://may-chu/api/auth/me", "http://may-chu/api/auth/me"},
		{"http://may-chu/x?Token=a&claim_token=b&page=2", "http://may-chu/x?Token=***&claim_token=***&page=2"},
	}
	for _, c := range cases {
		if got := logURL(c.vao); got != c.mong {
			t.Errorf("logURL(%q) = %q, mong %q", c.vao, got, c.mong)
		}
	}
}

// Đường /api/kiosk/* là đường công khai của màn hình khoá: không bao giờ kèm token của ai,
// kể cả khi Go đang giữ một token. Thân yêu cầu đúng hợp đồng với máy chủ.
func TestKioskQR_DuongVaThan(t *testing.T) {
	type loiGoi struct {
		method, path, query, auth string
		body                      map[string]interface{}
	}
	var mu sync.Mutex
	var goi []loiGoi
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		var body map[string]interface{}
		_ = json.Unmarshal(b, &body)
		mu.Lock()
		goi = append(goi, loiGoi{r.Method, r.URL.Path, r.URL.RawQuery, r.Header.Get("Authorization"), body})
		mu.Unlock()
		w.Write([]byte(`{"code":0,"message":"ok","data":{"ready":true}}`))
	}))
	defer srv.Close()
	a := &App{cfg: &Config{ServerURL: srv.URL}, machineCode: "KT-01", token: "tok-cua-hoi-vien"}

	if _, err := a.GetKioskQROptions(); err != nil {
		t.Fatal(err)
	}
	if _, err := a.RequestKioskQR("topup", 50000, "", "an", "123"); err != nil {
		t.Fatal(err)
	}
	if _, err := a.RequestKioskQR("combo", 0, "c1", "", ""); err != nil {
		t.Fatal(err)
	}
	if _, err := a.GetKioskQR("q 1", "bi-mat"); err != nil {
		t.Fatal(err)
	}
	if _, err := a.CancelKioskQR("q1", "bi-mat"); err != nil {
		t.Fatal(err)
	}
	if san, err := a.qrManKhoaSan(); err != nil || !san {
		t.Errorf("qrManKhoaSan = %v, %v; mong true", san, err)
	}

	if len(goi) != 6 {
		t.Fatalf("%d lời gọi, mong 6", len(goi))
	}
	for _, g := range goi {
		if g.auth != "" {
			t.Errorf("%s %s kèm Authorization %q", g.method, g.path, g.auth)
		}
	}
	kiem := func(i int, method, path, query string) {
		if g := goi[i]; g.method != method || g.path != path || g.query != query {
			t.Errorf("lời gọi %d = %s %s ?%s, mong %s %s ?%s", i, g.method, g.path, g.query, method, path, query)
		}
	}
	kiem(0, "GET", "/api/kiosk/qr-options", "machine_code=KT-01")
	kiem(1, "POST", "/api/kiosk/qr", "")
	kiem(2, "POST", "/api/kiosk/qr", "")
	kiem(3, "GET", "/api/kiosk/qr/q 1", "machine_code=KT-01&token=bi-mat")
	kiem(4, "POST", "/api/kiosk/qr/q1/cancel", "")

	nap := goi[1].body
	if nap["kind"] != "topup" || nap["amount"] != float64(50000) || nap["username"] != "an" ||
		nap["password"] != "123" || nap["machine_code"] != "KT-01" || nap["combo_id"] != nil {
		t.Errorf("thân nạp tiền = %v", nap)
	}
	combo := goi[2].body
	if combo["kind"] != "combo" || combo["combo_id"] != "c1" || combo["amount"] != nil ||
		combo["username"] != "" || combo["password"] != "" {
		t.Errorf("thân mua combo (khách mới) = %v", combo)
	}
	huy := goi[4].body
	if huy["machine_code"] != "KT-01" || huy["token"] != "bi-mat" {
		t.Errorf("thân huỷ = %v", huy)
	}
}

// Không với tới máy chủ thì màn hình khoá hiện câu tiếng Việt, không phải lỗi mạng trần.
func TestKioskQR_KhongVoiToiMayChu(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {}))
	srv.Close()
	a := &App{cfg: &Config{ServerURL: srv.URL}, machineCode: "KT-01"}
	_, err := a.GetKioskQROptions()
	if err == nil || !strings.HasPrefix(err.Error(), "Không kết nối được máy chủ") {
		t.Errorf("lỗi = %v", err)
	}
}
