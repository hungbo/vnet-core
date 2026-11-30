package main

import (
	"encoding/json"
	"errors"
	"log"
	"net"
	"strings"
	"sync"
	"time"
	"unicode"
	"unicode/utf8"
)

// Đổi đường mạng: quán có nhiều đường Internet, mỗi đường một router (gateway) trong mạng LAN. Danh sách do quán đặt ở
// trang Cài đặt > Máy trạm và đến qua chính sách ("Tên=IP" mỗi dòng, dòng đầu là đường mặc định).
//
// Khách chọn đường ở trang Cài đặt của giao diện. Giao diện chạy với quyền của khách nên không đổi được bảng định tuyến:
// nó chỉ ghi đường muốn dùng vào báo cáo gửi dịch vụ nền mỗi hai giây (uiStatus.Line), và dịch vụ (SYSTEM) đổi default
// gateway. Báo cáo nói "đang muốn gì" chứ không phải "hãy làm gì": dịch vụ khởi động lại hay lỡ một nhịp thì nhịp sau
// tự làm cho khớp. Khách đăng xuất (màn hình khoá) thì đường muốn dùng thành rỗng và dịch vụ đặt lại đường mặc định,
// để khách sau không ngồi nhầm đường của khách trước. Máy diskless khởi động lại thì về gateway của image.

const (
	maxDuongMang       = 5
	maxTenDuongMang    = 40
	choThuLaiDuongMang = 30 * time.Second
)

type duongMang struct {
	Ten     string `json:"name"`
	Gateway string `json:"gateway"`
}

// danhSachDuongMang đọc chuỗi chính sách, cùng luật với máy chủ (backend network_lines.go): bỏ dòng sai, gateway
// trùng, tối đa maxDuongMang. Dòng đầu là đường mặc định.
func danhSachDuongMang(s string) []duongMang {
	var out []duongMang
	seen := map[string]bool{}
	for _, line := range strings.Split(strings.ReplaceAll(s, "\r", "\n"), "\n") {
		ten, ip, ok := strings.Cut(line, "=")
		ten, ip = strings.TrimSpace(ten), strings.TrimSpace(ip)
		if !ok || ten == "" || utf8.RuneCountInString(ten) > maxTenDuongMang || strings.ContainsFunc(ten, unicode.IsControl) {
			continue
		}
		p := net.ParseIP(ip)
		if p == nil || p.To4() == nil || strings.Contains(ip, ":") || !p.IsPrivate() {
			continue
		}
		gw := p.To4().String()
		if seen[gw] {
			continue
		}
		seen[gw] = true
		out = append(out, duongMang{Ten: ten, Gateway: gw})
		if len(out) == maxDuongMang {
			break
		}
	}
	return out
}

func chuoiDuongMang(ds []duongMang) string {
	parts := make([]string, len(ds))
	for i, d := range ds {
		parts[i] = d.Ten + "=" + d.Gateway
	}
	return strings.Join(parts, "\n")
}

func coDuongMang(ds []duongMang, gw string) bool {
	for _, d := range ds {
		if d.Gateway == gw {
			return true
		}
	}
	return false
}

// doiDuongMang là phần quyết định của dịch vụ nền, tách khỏi Windows để kiểm thử.
type doiDuongMang struct {
	mu sync.Mutex
	// daDat: gateway dịch vụ đã đặt theo yêu cầu của khách; rỗng là đang để nguyên đường của image.
	daDat   string
	loi     string
	loiDich string
	loiLuc  time.Time

	apply func(gw string) error
	now   func() time.Time
}

var duongMangDichVu = &doiDuongMang{apply: osDoiGateway, now: time.Now}

// dongBo chạy ở mỗi báo cáo của giao diện; trả lỗi của lần đổi gần nhất (rỗng là không lỗi) để giao diện báo khách.
func (d *doiDuongMang) dongBo(st uiStatus, p clientPolicy) string {
	d.mu.Lock()
	defer d.mu.Unlock()
	ds := danhSachDuongMang(p.NetworkLines)
	muon := ""
	if !st.Locked && st.Line != "" && len(ds) >= 2 && coDuongMang(ds, st.Line) {
		muon = st.Line
	}
	if muon == d.daDat {
		d.loi = ""
		return ""
	}
	dich := muon
	if dich == "" {
		if len(ds) == 0 {
			// Quán xoá danh sách lúc máy đang ở đường khác: không biết đường mặc định là gì, để nguyên tới lần khởi
			// động lại (máy diskless về gateway của image).
			d.daDat, d.loi = "", ""
			return ""
		}
		dich = ds[0].Gateway
	}
	// Đổi hỏng thì không thử lại mỗi hai giây: route.exe và nhật ký sẽ chạy liên tục suốt lượt chơi.
	if d.loi != "" && d.loiDich == dich && d.now().Sub(d.loiLuc) < choThuLaiDuongMang {
		return d.loi
	}
	if err := d.apply(dich); err != nil {
		d.loi, d.loiDich, d.loiLuc = err.Error(), dich, d.now()
		log.Printf("[đường mạng] không đổi được gateway sang %s: %v", dich, err)
		return d.loi
	}
	log.Printf("[đường mạng] đã đổi gateway sang %s", dich)
	d.daDat, d.loi = muon, ""
	return ""
}

// duongMangGiaoDien giữ phần của giao diện: đường khách muốn dùng, và lỗi dịch vụ nền báo về.
var duongMangGiaoDien struct {
	mu   sync.Mutex
	muon string
	loi  string
}

func duongMangMuon() string {
	duongMangGiaoDien.mu.Lock()
	defer duongMangGiaoDien.mu.Unlock()
	return duongMangGiaoDien.muon
}

func datDuongMangMuon(gw string) {
	duongMangGiaoDien.mu.Lock()
	defer duongMangGiaoDien.mu.Unlock()
	duongMangGiaoDien.muon = gw
	duongMangGiaoDien.loi = ""
}

func nhanLoiDuongMang(loi string) {
	duongMangGiaoDien.mu.Lock()
	defer duongMangGiaoDien.mu.Unlock()
	duongMangGiaoDien.loi = loi
}

// GetNetworkLines trả JSON cho mục Đổi đường mạng ở trang Cài đặt: danh sách đường, đường đang dùng (đọc thẳng bảng
// định tuyến), đường khách vừa chọn và lỗi nếu có. supported=false thì giao diện ẩn mục này.
func (a *App) GetNetworkLines() (string, error) {
	ds := danhSachDuongMang(currentPolicy().NetworkLines)
	duongMangGiaoDien.mu.Lock()
	muon, loi := duongMangGiaoDien.muon, duongMangGiaoDien.loi
	duongMangGiaoDien.mu.Unlock()
	out, err := json.Marshal(map[string]interface{}{
		"supported": len(ds) >= 2 && osCoDoiGateway(),
		"service":   dangNoiDichVu(),
		"lines":     ds,
		"current":   osGatewayHienTai(),
		"want":      muon,
		"error":     loi,
	})
	return string(out), err
}

// SetNetworkLine ghi đường khách muốn dùng; dịch vụ nền đổi ở nhịp báo cáo kế (tối đa hai giây). Chỉ nhận gateway có
// trong danh sách của quán: giao diện không được tự đặt một router bất kỳ.
func (a *App) SetNetworkLine(gateway string) error {
	if !a.loggedIn() {
		return errors.New("chưa đăng nhập")
	}
	if !coDuongMang(danhSachDuongMang(currentPolicy().NetworkLines), gateway) {
		return errors.New("đường mạng này không có trong danh sách của quán")
	}
	if a.windowMode != "" {
		// Cửa sổ phụ không nói chuyện với dịch vụ nền: thanh chính đưa đường này vào báo
		// cáo của nó (panelmsg.go). Ghi cả ở đây để GetNetworkLines của cửa sổ này trả đúng.
		if err := guiThanhChinh(lenhDoiDuong + gateway); err != nil {
			return errors.New("không chuyển được lệnh đổi đường mạng: " + err.Error())
		}
		datDuongMangMuon(gateway)
		log.Printf("[đường mạng] %s chọn gateway %s (chuyển cho thanh chính)", a.username, gateway)
		return nil
	}
	if !dangNoiDichVu() {
		return errors.New("dịch vụ VNET trên máy chưa chạy, không đổi được đường mạng")
	}
	datDuongMangMuon(gateway)
	log.Printf("[đường mạng] %s chọn gateway %s", a.username, gateway)
	return nil
}
