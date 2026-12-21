package main

import (
	"encoding/json"
	"sync"
	"time"
)

// Giữ máy cho khách đang nạp tiền / mua combo bằng QR ở màn hình khoá (kioskqr.go).
//
// Lúc đó chưa ai đăng nhập nên dịch vụ nền đếm "không ai đăng nhập" (supervise.go, luật
// 4) và tắt máy ngay giữa lúc khách chuyển khoản: mặc định 5 phút, trong khi mã sống 10
// phút. Giao diện báo "đang có khách trả QR" (uiStatus.QR) thì dịch vụ nền thôi đếm, hết
// giữ mới đếm lại từ đầu.
//
// Lần giữ nào cũng có hạn, tính từ việc cuối cùng khách LÀM (mở màn QR, tạo mã, huỷ mã)
// hoặc từ lúc tiền về. Mở màn QR rồi bỏ đi thì hết hạn là máy đếm tiếp và vẫn tắt, dù
// màn QR còn hiện.
const (
	qrGiuChon  = 10 * time.Minute // chưa có mã: chọn số tiền, combo, gõ tài khoản
	qrGiuSauMa = 2 * time.Minute  // mã vừa hết hạn: tiền về trễ, khách còn đọc câu báo
	qrGiuDaTra = 5 * time.Minute  // tiền đã về: khách mới chép tài khoản và mật khẩu chỉ hiện một lần
	// Đồng hồ máy trạm có thể lệch với máy chủ, nên hạn của mã bị kẹp: ít nhất chừng
	// thời gian chọn, nhiều nhất bằng hạn dài nhất trang quản trị cho đặt.
	qrMaToiDa = 60 * time.Minute
)

type giuMayQR struct {
	mu    sync.Mutex
	den   time.Time // giữ tới lúc này; zero = không giữ
	daTra string    // mã đã thấy trả tiền: giao diện hỏi trạng thái mỗi vài giây, chỉ cộng giờ một lần
}

func (g *giuMayQR) keoLocked(den time.Time) {
	if den.After(g.den) {
		g.den = den
	}
}

// mo: khách vừa mở màn QR, hoặc quay lại bước chọn.
func (g *giuMayQR) mo(now time.Time) {
	g.mu.Lock()
	defer g.mu.Unlock()
	g.keoLocked(now.Add(qrGiuChon))
}

// dong: khách đóng màn QR, hoặc đã vào máy.
func (g *giuMayQR) dong() {
	g.mu.Lock()
	defer g.mu.Unlock()
	g.den = time.Time{}
}

// taoMa nhận trả lời của RequestKioskQR.
func (g *giuMayQR) taoMa(now time.Time, traLoi string) {
	var r struct {
		ExpiresAt time.Time `json:"expires_at"`
	}
	_ = json.Unmarshal([]byte(traLoi), &r) // hỏng thì dùng mức tối thiểu
	con := r.ExpiresAt.Sub(now)
	if con < qrGiuChon {
		con = qrGiuChon
	}
	if con > qrMaToiDa {
		con = qrMaToiDa
	}
	g.mu.Lock()
	defer g.mu.Unlock()
	g.keoLocked(now.Add(con + qrGiuSauMa))
}

// trangThai nhận trả lời của GetKioskQR cho mã id.
func (g *giuMayQR) trangThai(now time.Time, id, traLoi string) {
	var r struct {
		Status string `json:"status"`
	}
	if json.Unmarshal([]byte(traLoi), &r) != nil || r.Status != "paid" {
		return
	}
	g.mu.Lock()
	defer g.mu.Unlock()
	if g.daTra == id {
		return
	}
	g.daTra = id
	g.keoLocked(now.Add(qrGiuDaTra))
}

func (g *giuMayQR) dangGiu(now time.Time) bool {
	g.mu.Lock()
	defer g.mu.Unlock()
	return now.Before(g.den)
}

// SetKioskQROpen: màn hình khoá mở hoặc đóng màn nạp/mua bằng QR.
func (a *App) SetKioskQROpen(open bool) {
	if open {
		a.qrGiu.mo(time.Now())
		return
	}
	a.qrGiu.dong()
}
