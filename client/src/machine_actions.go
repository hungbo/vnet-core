package main

import (
	"errors"
	"fmt"
	"os/exec"
	"strings"
	"unicode"
	"unicode/utf8"
)

// Những việc tác động lên chính cỗ máy, viết dưới dạng hàm tự do vì có HAI nơi
// gọi: giao diện (qua binding cho frontend) và tiến trình nền (qua WebSocket
// bằng khoá máy). Hai bản sao của cùng một lệnh là hai chỗ để lệch nhau.

func shutdownMachine() error {
	return exec.Command("shutdown", "/s", "/t", "5").Run()
}

func restartMachine() error {
	return exec.Command("shutdown", "/r", "/t", "5").Run()
}

// maxTenUngDung: tên dài hơn chắc là dán nhầm. Cùng mức với máy chủ.
const maxTenUngDung = 100

// safeProcessName nhận mọi tên tệp Windows ("League of Legends", "notepad++", "Trò chơi")
// và từ chối thứ không phải tên tệp: đường dẫn, ký tự Windows cấm, ký tự điều khiển hay
// ký tự ẩn. Tên chỉ đem so với tên tiến trình đang chạy, không bao giờ vào dòng lệnh.
// Cùng luật với chuanHoaTenUngDung ở máy chủ (service/blocked_apps.go).
func safeProcessName(raw string) (string, error) {
	name := chuanHoaTenApp(raw)
	if strings.Trim(name, ". ") == "" {
		return "", errors.New("thiếu tên ứng dụng")
	}
	if utf8.RuneCountInString(name) > maxTenUngDung {
		return "", fmt.Errorf("tên ứng dụng dài quá %d ký tự", maxTenUngDung)
	}
	for _, r := range name {
		if unicode.IsControl(r) || unicode.Is(unicode.Cf, r) || strings.ContainsRune(`\/:*?"<>|`, r) {
			return "", fmt.Errorf("tên ứng dụng %q có ký tự không hợp lệ", raw)
		}
	}
	return name, nil
}
