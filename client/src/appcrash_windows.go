//go:build windows

package main

import (
	"context"
	"os/exec"
	"syscall"
	"time"

	"golang.org/x/sys/windows"
)

// crashQuery: sự kiện 1000 "Application Error" và 1002 "Application Hang" trong 15 phút gần nhất. Vòng đọc mỗi phút nên
// 15 phút đủ bù cho lúc dịch vụ bận hay máy vừa thức dậy; sự kiện đã gửi thì crashWatch nhớ.
const crashQuery = "*[System[Provider[@Name='Application Error' or @Name='Application Hang'] and " +
	"(EventID=1000 or EventID=1002) and TimeCreated[timediff(@SystemTime) <= 900000]]]"

// osQueryCrashEvents đọc các sự kiện sập/treo mới nhất bằng wevtutil (có sẵn trên mọi Windows), dạng XML.
func osQueryCrashEvents(ctx context.Context) ([]byte, error) {
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, "wevtutil", "qe", "Application", "/q:"+crashQuery, "/f:xml", "/rd:true", "/c:50")
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true}
	return cmd.Output()
}

type winProcWaiter struct{ h windows.Handle }

func (p winProcWaiter) exited() (uint32, bool) {
	ev, err := windows.WaitForSingleObject(p.h, 0)
	if err != nil || ev != windows.WAIT_OBJECT_0 {
		return 0, false
	}
	var code uint32
	if err := windows.GetExitCodeProcess(p.h, &code); err != nil {
		return 0, true
	}
	return code, true
}

func (p winProcWaiter) close() { _ = windows.CloseHandle(p.h) }

// osOpenProcWaiter mở handle đủ để đợi tiến trình tắt và đọc mã thoát của nó.
func osOpenProcWaiter(pid uint32) (procWaiter, error) {
	h, err := windows.OpenProcess(windows.SYNCHRONIZE|windows.PROCESS_QUERY_LIMITED_INFORMATION, false, pid)
	if err != nil {
		return nil, err
	}
	return winProcWaiter{h: h}, nil
}
