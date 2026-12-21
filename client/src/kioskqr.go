package main

import (
	"encoding/json"
	"errors"
	"log"
	"net/url"
	"time"

	wailsruntime "github.com/wailsapp/wails/v2/pkg/runtime"
)

// Nạp tiền / mua combo bằng QR ngay ở màn hình khoá, khi CHƯA ai đăng nhập.
//
// Đường công khai /api/kiosk/*: không có token, máy chủ chỉ nhận lời gọi từ đúng IP của
// máy này. Màn hình khoá chưa có WebSocket (chỉ nối sau khi đăng nhập) nên giao diện tự
// hỏi trạng thái mã mỗi vài giây bằng mã nhận (claim_token) máy chủ trả lúc tạo mã. Tiền
// về thì giao diện đăng nhập bằng đúng đường Login: tài khoản cũ thì mật khẩu khách vừa
// gõ (máy chủ đã kiểm trước khi cho mã), khách mới thì mật khẩu máy chủ vừa sinh.

// kiosk gọi một đường /api/kiosk/* không kèm token. Không với tới máy chủ thì báo một câu
// khách đọc được thay cho lỗi mạng.
func (a *App) kiosk(method, path string, body interface{}) (string, error) {
	data, err := a.doRequestWith("", uiTimeout, method, path, body)
	if err != nil {
		if errors.Is(err, errServerUnreachable) {
			return "", errors.New("Không kết nối được máy chủ, vui lòng thử lại")
		}
		return "", err
	}
	return string(data), nil
}

// GetKioskQROptions: màn hình khoá có nhận nạp/mua bằng QR lúc này không ("ready", kèm
// "reason" khi không), các mệnh giá nạp, và các combo mua được ngay bây giờ ở máy này.
func (a *App) GetKioskQROptions() (string, error) {
	return a.kiosk("GET", "/api/kiosk/qr-options?machine_code="+url.QueryEscape(a.machineCode), nil)
}

// RequestKioskQR tạo mã QR ở màn hình khoá. kind "topup" dùng amount, "combo" dùng
// comboID. username + password của tài khoản đã có; để trống cả hai là khách mới (máy chủ
// tạo tài khoản khi tiền về và trả mật khẩu mới ngay trong lần này).
func (a *App) RequestKioskQR(kind string, amount int64, comboID, username, password string) (string, error) {
	body := map[string]interface{}{
		"machine_code": a.machineCode,
		"kind":         kind,
		"username":     username,
		"password":     password,
	}
	if kind == "combo" {
		body["combo_id"] = comboID
	} else {
		body["amount"] = amount
	}
	out, err := a.kiosk("POST", "/api/kiosk/qr", body)
	if err == nil {
		a.qrGiu.taoMa(time.Now(), out)
	}
	return out, err
}

// GetKioskQR đọc trạng thái mã QR của màn hình khoá. Đã trả thì "username" là tài khoản
// để đăng nhập.
func (a *App) GetKioskQR(id, token string) (string, error) {
	q := url.Values{"machine_code": {a.machineCode}, "token": {token}}
	out, err := a.kiosk("GET", "/api/kiosk/qr/"+url.PathEscape(id)+"?"+q.Encode(), nil)
	if err == nil {
		a.qrGiu.trangThai(time.Now(), id, out)
	}
	return out, err
}

// CancelKioskQR huỷ mã QR khách ở màn hình khoá không dùng nữa.
func (a *App) CancelKioskQR(id, token string) (string, error) {
	return a.kiosk("POST", "/api/kiosk/qr/"+url.PathEscape(id)+"/cancel", map[string]string{
		"machine_code": a.machineCode,
		"token":        token,
	})
}

// ---- Nút QR của màn khoá native ----

// nativeQRChoTrang: nút QR của màn khoá native chờ trang web nạp xong tối đa chừng này.
// Trang dùng được chừng 14 giây sau màn khoá native (curtain.go); máy khởi động nặng thì
// lâu hơn. Là biến để test rút ngắn được.
var nativeQRChoTrang = 60 * time.Second

// nativeMoQR là nút "Nạp tiền / Mua combo bằng QR" của màn khoá native, chạy trên
// goroutine riêng của nó. Màn QR (mã, đếm ngược, hỏi trạng thái, hiện tài khoản mới) chỉ
// có ở màn hình khoá web, nên nút này TRAO KHOÁ cho màn hình khoá web rồi bảo trang mở màn
// QR. Không mở khoá gì: máy khoá suốt, chỉ đổi cửa sổ phủ màn hình — y như lúc Startup thôi
// chờ màn khoá native.
//
// Thứ tự dưới lockMu: màn khoá native thôi giữ khoá trước (nativeLockRelease, không thì
// nhịp 150 ms của nó giành bàn phím lại); cửa sổ Wails phủ màn hình (applyLoginLock(true)
// thấy !nativeLockOwns nên hiện nó toàn màn hình, luôn nổi, bật hook chặn phím); chờ hàng
// việc của luồng giao diện Wails chạy tới, tức cửa sổ Wails đã hiện và có bàn phím; rồi
// mới đóng màn khoá native. Desktop không lộ ra lúc nào. dockHidden về false vì cửa sổ đã
// hiện: lần đăng nhập sau đi đường của màn hình khoá web (SetLoggedIn → applyLoginLock(false)
// dán thanh vào mép phải).
//
// Trả nil là đã trao, hoặc máy đã mở bằng đường khác và màn khoá native đang đóng. Trả lỗi
// thì màn khoá native hiện câu lỗi và nhận lần bấm kế.
func (a *App) nativeMoQR() error {
	<-a.startupDone
	if !choDen(a.domSan.Load, nativeQRChoTrang, 300*time.Millisecond) {
		return errors.New("Màn hình nạp tiền chưa sẵn sàng, vui lòng thử lại")
	}
	a.lockMu.Lock()
	defer a.lockMu.Unlock()
	trao, err := traoKhoaChoQR(nativeLockOwns(), a.nativeDangGui, nativeLockDangKhoiPhuc() || a.loggedIn())
	if !trao {
		return err
	}
	log.Printf("[ui] màn khoá native: khách bấm nạp/mua bằng QR — trao khoá cho màn hình khoá web")
	nativeLockRelease()
	a.dockHidden = false
	a.applyLoginLock(true)
	// WindowShow chỉ xếp việc vào hàng của luồng giao diện Wails. Hỏi màn hình qua đúng hàng
	// đó (chờ trả lời) để việc hiện cửa sổ chạy xong trước khi màn khoá native biến mất:
	// cửa sổ đang có bàn phím mà biến mất thì Windows trao bàn phím cho cửa sổ bên dưới.
	_, _ = wailsruntime.ScreenGetAll(a.ctx)
	nativeLockClose()
	wailsruntime.EventsEmit(a.ctx, "vnet:lock:qr")
	return nil
}

// traoKhoaChoQR: nút QR của màn khoá native được bấm, có trao khoá cho màn hình khoá web
// không. Đọc dưới lockMu. Hàm thuần để kiểm bằng bảng (kioskqr_test.go).
//
//	nativeGiu:    màn khoá native còn giữ khoá. Không còn là máy đã mở bằng đường khác
//	              (đăng nhập, bảo trì): không làm gì, không báo lỗi.
//	dangGui:      một lần Vào máy đang gọi máy chủ: lần đó đi trước.
//	dangKhoiPhuc: giao diện đang khôi phục phiên cũ, hoặc Go đã giữ một lần đăng nhập mà
//	              trang chưa nhận: trao cho màn hình khoá web lúc này là hiện trang đang
//	              ở trạng thái đăng nhập ra toàn màn hình.
func traoKhoaChoQR(nativeGiu, dangGui, dangKhoiPhuc bool) (bool, error) {
	switch {
	case !nativeGiu:
		return false, nil
	case dangGui:
		return false, errors.New("Đang vào máy, vui lòng chờ")
	case dangKhoiPhuc:
		return false, errors.New("Máy đang khôi phục phiên trước, vui lòng chờ giây lát")
	}
	return true, nil
}

// choDen chờ tới khi dk() đúng, hỏi mỗi nhip, tối đa han. false là hết hạn mà vẫn sai.
func choDen(dk func() bool, han, nhip time.Duration) bool {
	het := time.Now().Add(han)
	for !dk() {
		if time.Now().After(het) {
			return false
		}
		time.Sleep(nhip)
	}
	return true
}

// hoiQRChoManKhoaNative hỏi máy chủ quán có nhận nạp/mua bằng QR ở màn hình khoá không, để
// màn khoá native chỉ hiện nút QR khi có. Chạy suốt lúc màn khoá native còn (đang dựng hoặc
// đang giữ khoá). Hỏi hỏng (mạng chưa lên lúc vừa bật máy) thì 5 giây sau hỏi lại; hỏi được
// thì mỗi phút hỏi lại — nguồn báo tiền rớt thì nút phải ẩn đi, máy ngồi ở màn khoá native
// có khi hàng giờ.
func (a *App) hoiQRChoManKhoaNative() {
	for nativeLockConDung() {
		cho := time.Minute
		if san, err := a.qrManKhoaSan(); err != nil {
			cho = 5 * time.Second
		} else {
			nativeLockQR(san)
		}
		time.Sleep(cho)
	}
}

// qrManKhoaSan: "ready" của GetKioskQROptions.
func (a *App) qrManKhoaSan() (bool, error) {
	data, err := a.GetKioskQROptions()
	if err != nil {
		return false, err
	}
	var opt struct {
		Ready bool `json:"ready"`
	}
	if err := json.Unmarshal([]byte(data), &opt); err != nil {
		return false, err
	}
	return opt.Ready, nil
}
