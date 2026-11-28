package service

import (
	"fmt"
	"net"
	"strings"
	"unicode"
	"unicode/utf8"
)

// Đổi đường mạng: quán có nhiều đường Internet, mỗi đường một router (gateway) trong mạng LAN. Khách chọn đường ở
// trang Cài đặt của máy trạm; dịch vụ nền máy trạm (quyền SYSTEM) đổi default gateway, và đặt lại đường mặc định khi
// khách đăng xuất. Thay cho GWChanger của Kzone.
//
// Cài đặt nằm trong nhóm client, mỗi dòng "Tên = IP gateway". Dòng ĐẦU là đường mặc định: đường máy trạm quay về
// khi khách đăng xuất, nên phải là gateway sẵn có trong image. Ít hơn hai dòng thì máy trạm không hiện mục này.

const (
	NetworkLinesKey    = "network_lines"
	maxNetworkLines    = 5
	maxNetworkLineName = 40
)

// duongMangHopLe kiểm MỘT dòng "Tên = 192.168.1.1" và trả tên, gateway đã chuẩn hoá.
//
// Gateway phải là IPv4 riêng (192.168.x, 10.x, 172.16–31.x): router của quán nằm trong mạng LAN. Máy trạm còn kiểm
// thêm gateway có cùng mạng với card mạng của nó không.
func duongMangHopLe(raw string) (ten, gateway string, err error) {
	ten, ip, ok := strings.Cut(raw, "=")
	if !ok {
		return "", "", fmt.Errorf("thiếu dấu =, viết dạng \"Tên = 192.168.1.1\"")
	}
	ten = strings.TrimSpace(ten)
	ip = strings.TrimSpace(ip)
	if ten == "" {
		return "", "", fmt.Errorf("thiếu tên đường")
	}
	if utf8.RuneCountInString(ten) > maxNetworkLineName {
		return "", "", fmt.Errorf("tên dài quá %d ký tự", maxNetworkLineName)
	}
	for _, r := range ten {
		if unicode.IsControl(r) {
			return "", "", fmt.Errorf("tên có ký tự điều khiển")
		}
	}
	p := net.ParseIP(ip)
	if p == nil || p.To4() == nil || strings.Contains(ip, ":") {
		return "", "", fmt.Errorf("%q không phải địa chỉ IPv4", ip)
	}
	if !p.IsPrivate() {
		return "", "", fmt.Errorf("gateway %s không phải địa chỉ trong mạng LAN (192.168.x.x, 10.x.x.x, 172.16–31.x.x)", ip)
	}
	return ten, p.To4().String(), nil
}

// chuanHoaDuongMang: nhiều dòng → "Tên=IP" hợp lệ, bỏ dòng trống, dòng sai và gateway trùng, tối đa maxNetworkLines.
// Dòng sai bị bỏ ở đây (máy trạm cũng kiểm lại); kiemTraDuongMang từ chối chúng ngay lúc lưu để quản trị viên thấy lỗi.
func chuanHoaDuongMang(raw string) []string {
	var out []string
	seen := map[string]bool{}
	for _, line := range strings.Split(strings.ReplaceAll(raw, "\r", "\n"), "\n") {
		ten, gw, err := duongMangHopLe(line)
		if err != nil || seen[gw] {
			continue
		}
		seen[gw] = true
		out = append(out, ten+"="+gw)
		if len(out) == maxNetworkLines {
			break
		}
	}
	return out
}

// kiemTraDuongMang từ chối giá trị sai của NetworkLinesKey lúc lưu, kèm số dòng.
func kiemTraDuongMang(in map[string]interface{}) error {
	v, ok := in[NetworkLinesKey]
	if !ok || v == nil {
		return nil
	}
	raw, isStr := v.(string)
	if !isStr {
		return fmt.Errorf("%s phải là chuỗi", NetworkLinesKey)
	}
	n := 0
	seen := map[string]int{}
	for i, line := range strings.Split(strings.ReplaceAll(raw, "\r", "\n"), "\n") {
		if strings.TrimSpace(line) == "" {
			continue
		}
		if n++; n > maxNetworkLines {
			return fmt.Errorf("đường mạng: tối đa %d đường", maxNetworkLines)
		}
		_, gw, err := duongMangHopLe(line)
		if err != nil {
			return fmt.Errorf("đường mạng, dòng %d: %w", i+1, err)
		}
		if truoc, trung := seen[gw]; trung {
			return fmt.Errorf("đường mạng, dòng %d: gateway %s trùng với dòng %d", i+1, gw, truoc)
		}
		seen[gw] = i + 1
	}
	return nil
}
