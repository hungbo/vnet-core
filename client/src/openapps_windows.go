//go:build windows

package main

import (
	"path/filepath"
	"unsafe"

	"golang.org/x/sys/windows"
)

var (
	akUser32                       = windows.NewLazySystemDLL("user32.dll")
	akProcEnumWindows              = akUser32.NewProc("EnumWindows")
	akProcIsWindowVisible          = akUser32.NewProc("IsWindowVisible")
	akProcGetWindowTextLengthW     = akUser32.NewProc("GetWindowTextLengthW")
	akProcGetWindowThreadProcessID = akUser32.NewProc("GetWindowThreadProcessId")
	akProcGetWindowLongPtrW        = akUser32.NewProc("GetWindowLongPtrW")
	akProcGetWindow                = akUser32.NewProc("GetWindow")
)

const (
	akGwlExStyle     = ^uintptr(19) // GWL_EXSTYLE = -20
	akWsExToolWindow = 0x00000080
	akGwOwner        = 4
)

// osListOpenApps trả các tiến trình có cửa sổ cấp cao đang hiện, có tiêu đề, không phải cửa sổ công cụ và không thuộc cửa
// sổ khác (cửa sổ phụ/hộp thoại có chủ). Đó là thứ khách nhìn thấy là "ứng dụng đang mở"; dịch vụ nền không có cửa sổ nên
// không bị tính.
func osListOpenApps() []openApp {
	seen := map[uint32]bool{}
	var apps []openApp
	cb := windows.NewCallback(func(hwnd, _ uintptr) uintptr {
		if vis, _, _ := akProcIsWindowVisible.Call(hwnd); vis == 0 {
			return 1
		}
		if n, _, _ := akProcGetWindowTextLengthW.Call(hwnd); n == 0 {
			return 1
		}
		if owner, _, _ := akProcGetWindow.Call(hwnd, akGwOwner); owner != 0 {
			return 1
		}
		if ex, _, _ := akProcGetWindowLongPtrW.Call(hwnd, akGwlExStyle); ex&akWsExToolWindow != 0 {
			return 1
		}
		var pid uint32
		akProcGetWindowThreadProcessID.Call(hwnd, uintptr(unsafe.Pointer(&pid)))
		if pid == 0 || seen[pid] {
			return 1
		}
		seen[pid] = true
		if name := processImageName(pid); name != "" {
			apps = append(apps, openApp{PID: pid, Name: name})
		}
		return 1
	})
	akProcEnumWindows.Call(cb, 0)
	return apps
}

// processImageName: tên tệp chạy của tiến trình pid, hoặc "" nếu không đọc được (tiến trình của phiên khác, hệ thống).
func processImageName(pid uint32) string {
	h, err := windows.OpenProcess(windows.PROCESS_QUERY_LIMITED_INFORMATION, false, pid)
	if err != nil {
		return ""
	}
	defer windows.CloseHandle(h)
	buf := make([]uint16, windows.MAX_PATH*2)
	size := uint32(len(buf))
	if err := windows.QueryFullProcessImageName(h, 0, &buf[0], &size); err != nil {
		return ""
	}
	return filepath.Base(windows.UTF16ToString(buf[:size]))
}

// osCungPhienKhach: tiến trình pid nằm trong phiên màn hình đang hoạt động (phiên của khách), không phải phiên dịch vụ.
func osCungPhienKhach(pid uint32) bool {
	phien := windows.WTSGetActiveConsoleSessionId()
	if phien == 0xFFFFFFFF {
		return false
	}
	var s uint32
	if err := windows.ProcessIdToSessionId(pid, &s); err != nil {
		return false
	}
	return s == phien
}
