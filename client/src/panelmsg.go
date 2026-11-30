package main

import (
	"log"
	"os"
	"os/exec"
	"strings"
)

// Lệnh cửa sổ phụ gửi thanh điều khiển chính.
//
// Cửa sổ phụ là một tiến trình riêng (OpenWindow). Có những việc chỉ thanh chính làm
// được: nói chuyện với dịch vụ nền (đường mạng đi trong báo cáo hai giây một lần,
// linkStatus) và dán chính nó vào mép phải sau khi màn hình đổi độ phân giải. Cửa sổ phụ
// nhờ thanh chính bằng cách chạy lại .exe với --dock <lệnh>: bản thứ hai đó gõ cửa
// SingleInstanceLock của thanh rồi thoát — y như lối tắt Menu Game (--open games).
//
// Lệnh đi qua dòng lệnh nên không mang gì bí mật; thanh chính tự kiểm lại mọi thứ
// (SetNetworkLine chỉ nhận đường có trong danh sách của quán).
const (
	dockFlag        = "--dock"
	lenhDoiDuong    = "line:"
	lenhCanLaiThanh = "redock"
)

// guiThanhChinh chạy bản thứ hai mang lệnh cho thanh chính. Không chờ nó xong.
func guiThanhChinh(lenh string) error {
	exe, err := os.Executable()
	if err != nil {
		return err
	}
	cmd := exec.Command(exe, dockFlag, lenh)
	if err := cmd.Start(); err != nil {
		return err
	}
	go cmd.Wait()
	return nil
}

// lenhChoThanh lấy giá trị của --dock trong dòng lệnh của lần gõ cửa.
func lenhChoThanh(args []string) string {
	for i, a := range args {
		if a == dockFlag && i+1 < len(args) {
			return args[i+1]
		}
		if v, ok := strings.CutPrefix(a, dockFlag+"="); ok {
			return v
		}
	}
	return ""
}

// nhanLenhCuaSoPhu chạy ở thanh chính.
func (a *App) nhanLenhCuaSoPhu(lenh string) {
	switch {
	case lenh == lenhCanLaiThanh:
		a.fitWindowToDisplay()
	case strings.HasPrefix(lenh, lenhDoiDuong):
		if err := a.SetNetworkLine(strings.TrimPrefix(lenh, lenhDoiDuong)); err != nil {
			log.Printf("[đường mạng] cửa sổ phụ chọn đường nhưng thanh chính không đổi được: %v", err)
		}
	default:
		log.Printf("[window] lệnh lạ từ cửa sổ phụ: %q", lenh)
	}
}
