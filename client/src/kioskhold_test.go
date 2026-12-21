package main

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

func traLoiMa(t time.Time) string {
	return fmt.Sprintf(`{"request_id":"r1","status":"pending","expires_at":%q}`, t.Format(time.RFC3339))
}

// Hạn giữ máy tính từ việc cuối cùng khách làm, và lần giữ nào cũng có hạn.
func TestGiuMayQR(t *testing.T) {
	phut := func(n int) time.Time { return t0.Add(time.Duration(n) * time.Minute) }
	cases := []struct {
		ten  string
		lam  func(g *giuMayQR)
		giu  int // còn giữ ở phút này
		thoi int // thôi giữ ở phút này
	}{
		{"chưa mở màn QR", func(g *giuMayQR) {}, -1, 0},
		{"mở rồi bỏ đi", func(g *giuMayQR) { g.mo(t0) }, 9, 10},
		{"tạo mã 10 phút", func(g *giuMayQR) { g.mo(t0); g.taoMa(t0, traLoiMa(phut(10))) }, 11, 12},
		{"tạo mã 30 phút", func(g *giuMayQR) { g.taoMa(t0, traLoiMa(phut(30))) }, 31, 32},
		{"đồng hồ máy chạy nhanh, mã trông như đã hết hạn", func(g *giuMayQR) { g.taoMa(t0, traLoiMa(phut(-120))) }, 11, 12},
		{"đồng hồ máy chạy chậm, mã trông như còn hai ngày", func(g *giuMayQR) { g.taoMa(t0, traLoiMa(phut(2880))) }, 61, 62},
		{"trả lời lạ", func(g *giuMayQR) { g.taoMa(t0, "không phải json") }, 11, 12},
		{"tiền về ở phút 11", func(g *giuMayQR) {
			g.taoMa(t0, traLoiMa(phut(10)))
			g.trangThai(phut(5), "r1", `{"status":"pending"}`)
			g.trangThai(phut(11), "r1", `{"status":"paid"}`)
		}, 15, 16},
		{"hỏi trạng thái mãi sau khi tiền về", func(g *giuMayQR) {
			g.taoMa(t0, traLoiMa(phut(10)))
			for i := 10; i < 60; i++ {
				g.trangThai(phut(i), "r1", `{"status":"paid"}`)
			}
		}, 14, 15},
		{"đóng màn QR", func(g *giuMayQR) { g.mo(t0); g.dong() }, -1, 0},
	}
	for _, c := range cases {
		var g giuMayQR
		c.lam(&g)
		if c.giu >= 0 && !g.dangGiu(phut(c.giu)) {
			t.Errorf("%s: phút %d phải còn giữ", c.ten, c.giu)
		}
		if g.dangGiu(phut(c.thoi)) {
			t.Errorf("%s: phút %d phải thôi giữ", c.ten, c.thoi)
		}
	}
}

// Cả đường đi: hàm của màn QR → báo cáo của giao diện. Vào máy rồi thì không còn giữ.
func TestGiuMayQR_TuManQRToiBaoCao(t *testing.T) {
	trangThai := "pending"
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodPost {
			fmt.Fprintf(w, `{"code":0,"data":%s}`, traLoiMa(time.Now().Add(10*time.Minute)))
			return
		}
		fmt.Fprintf(w, `{"code":0,"data":{"status":%q}}`, trangThai)
	}))
	defer srv.Close()
	a := &App{cfg: &Config{ServerURL: srv.URL}, machineCode: "MAY01"}

	if a.linkStatus().QR {
		t.Fatal("chưa ai mở màn QR")
	}
	a.SetKioskQROpen(true)
	if st := a.linkStatus(); !st.QR || !st.Locked {
		t.Fatalf("mở màn QR: %+v", st)
	}
	a.SetKioskQROpen(false)
	if a.linkStatus().QR {
		t.Fatal("đóng màn QR rồi")
	}
	if _, err := a.RequestKioskQR("topup", 10000, "", "", ""); err != nil {
		t.Fatal(err)
	}
	if !a.linkStatus().QR {
		t.Fatal("còn mã chưa hết hạn phải giữ máy")
	}
	a.SetKioskQROpen(false)
	trangThai = "paid"
	if _, err := a.GetKioskQR("r1", "bi-mat"); err != nil {
		t.Fatal(err)
	}
	if !a.linkStatus().QR {
		t.Fatal("tiền vừa về: khách còn đọc mật khẩu")
	}
	a.token = "x"
	a.verified.Store(true)
	if a.linkStatus().QR {
		t.Fatal("đã vào máy thì báo cáo không còn là khách ở màn QR")
	}
}
