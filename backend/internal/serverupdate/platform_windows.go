//go:build windows

package serverupdate

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/registry"
	"golang.org/x/sys/windows/svc"
	"golang.org/x/sys/windows/svc/mgr"
)

// Supported: chỉ bản chạy như dịch vụ Windows (cài bằng bộ cài) mới tự thay được. Chạy tay từ cửa sổ lệnh thì không có
// dịch vụ nào để dừng và bật lại.
func Supported() bool {
	ok, err := svc.IsWindowsService()
	return err == nil && ok
}

// FreeSpace là số byte còn trống của ổ chứa dir.
func FreeSpace(dir string) (uint64, error) {
	p, err := windows.UTF16PtrFromString(dir)
	if err != nil {
		return 0, err
	}
	var free uint64
	err = windows.GetDiskFreeSpaceEx(p, &free, nil, nil)
	return free, err
}

type windowsPlatform struct{}

func newPlatform() platform { return windowsPlatform{} }

func withService(fn func(*mgr.Service) error) error {
	m, err := mgr.Connect()
	if err != nil {
		return fmt.Errorf("không mở được Service Control Manager: %w", err)
	}
	defer func() { _ = m.Disconnect() }()
	s, err := m.OpenService(ServiceName)
	if err != nil {
		return fmt.Errorf("không thấy dịch vụ %s: %w", ServiceName, err)
	}
	defer func() { _ = s.Close() }()
	return fn(s)
}

func (windowsPlatform) stopService(timeout time.Duration) error {
	return withService(func(s *mgr.Service) error {
		st, err := s.Query()
		if err != nil {
			return err
		}
		if st.State == svc.Stopped {
			return nil
		}
		// Giữ handle tiến trình trước khi dừng: SCM báo "đã dừng" trước khi tiến trình thoát hẳn, mà còn tiến trình
		// là Windows còn khoá tệp exe.
		var proc windows.Handle
		if st.ProcessId != 0 {
			proc, err = windows.OpenProcess(windows.SYNCHRONIZE|windows.PROCESS_TERMINATE, false, st.ProcessId)
			if err != nil {
				proc = 0
			}
		}
		if proc != 0 {
			defer func() { _ = windows.CloseHandle(proc) }()
		}

		deadline := time.Now().Add(timeout)
		// Đang bật dở thì dịch vụ chưa nhận lệnh dừng: gửi lại ở vòng sau.
		asked := false
		for st.State != svc.Stopped && time.Now().Before(deadline) {
			if !asked {
				_, err := s.Control(svc.Stop)
				asked = err == nil
				if errors.Is(err, windows.ERROR_SERVICE_NOT_ACTIVE) {
					break
				}
			}
			time.Sleep(250 * time.Millisecond)
			if st, err = s.Query(); err != nil {
				return err
			}
		}
		if proc == 0 {
			if st.State != svc.Stopped {
				return errors.New("quá giờ mà dịch vụ chưa dừng")
			}
			return nil
		}
		// Quá giờ mà chưa dừng thì kết thúc tiến trình, như Task Manager.
		wait := uint32(10_000)
		if st.State != svc.Stopped {
			wait = 0
		}
		if ev, _ := windows.WaitForSingleObject(proc, wait); ev == windows.WAIT_OBJECT_0 {
			return nil
		}
		if err := windows.TerminateProcess(proc, 1); err != nil {
			return fmt.Errorf("dịch vụ không dừng và không kết thúc được tiến trình: %w", err)
		}
		if ev, err := windows.WaitForSingleObject(proc, 10_000); ev != windows.WAIT_OBJECT_0 {
			return errors.Join(errors.New("tiến trình cũ không thoát"), err)
		}
		return nil
	})
}

func (windowsPlatform) startService() error {
	return withService(func(s *mgr.Service) error {
		err := s.Start()
		if errors.Is(err, windows.ERROR_SERVICE_ALREADY_RUNNING) {
			return nil
		}
		return err
	})
}

func (windowsPlatform) serviceRunning() (bool, error) {
	running := false
	err := withService(func(s *mgr.Service) error {
		st, err := s.Query()
		running = st.State != svc.Stopped
		return err
	})
	return running, err
}

func (windowsPlatform) bootTime() time.Time { return time.Now().Add(-windows.DurationSinceBoot()) }

func (windowsPlatform) setInstalledVersion(version string) error {
	k, err := registry.OpenKey(registry.LOCAL_MACHINE,
		`SOFTWARE\Microsoft\Windows\CurrentVersion\Uninstall\`+ServiceName, registry.SET_VALUE|registry.WOW64_64KEY)
	if errors.Is(err, registry.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	defer func() { _ = k.Close() }()
	return k.SetStringValue("DisplayVersion", version)
}

func (windowsPlatform) createTask(exe string) error {
	path := filepath.Join(filepath.Dir(exe), "task.xml")
	if err := os.WriteFile(path, utf16BOM(taskXML(exe)), 0o600); err != nil {
		return err
	}
	defer func() { _ = os.Remove(path) }()
	return schtasks("/Create", "/TN", taskName, "/XML", path, "/F")
}

func (windowsPlatform) runTask() error { return schtasks("/Run", "/TN", taskName) }

func (windowsPlatform) deleteTask() error {
	if exec.Command("schtasks.exe", "/Query", "/TN", taskName).Run() != nil {
		return nil // không có tác vụ
	}
	return schtasks("/Delete", "/TN", taskName, "/F")
}

func schtasks(args ...string) error {
	out, err := exec.Command("schtasks.exe", args...).CombinedOutput()
	if err != nil {
		return fmt.Errorf("schtasks %s: %w: %s", args[0], err, strings.TrimSpace(string(out)))
	}
	return nil
}
