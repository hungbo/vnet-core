package serverupdate

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"
)

// UpdaterFlag là tham số để vnet-server.exe chạy như trình cập nhật.
const UpdaterFlag = "--cap-nhat"

func updaterExe(root string) string { return filepath.Join(Dir(root), "vnet-updater.exe") }

// TryExe chạy tệp vừa tải với --version. Bắt được, TRƯỚC khi dừng máy chủ, exe không chạy nổi trên Windows này hay bị
// trình diệt virus chặn.
func TryExe(ctx context.Context, exe, version string) error {
	ctx, cancel := context.WithTimeout(ctx, time.Minute)
	defer cancel()
	out, err := exec.CommandContext(ctx, exe, "--version").Output()
	if err != nil {
		return fmt.Errorf("bản mới không chạy được trên máy này: %w", err)
	}
	if got := strings.TrimSpace(string(out)); got != version {
		return fmt.Errorf("tệp tải về tự nhận là bản %q, không phải %s", got, version)
	}
	return nil
}

// Launch giao lượt st cho tác vụ Windows rồi trả về ngay; vài giây sau dịch vụ sẽ bị dừng.
//
// Trình cập nhật là bản sao của chính exe ĐANG chạy: bản này đã chạy ổn trên máy đó, và quay lui được cả khi exe mới
// không mở nổi.
func (u *Updater) Launch(st *State) error {
	self, err := os.Executable()
	if err != nil {
		return err
	}
	if err := copyFile(self, updaterExe(u.Root)); err != nil {
		return fmt.Errorf("không chép được trình cập nhật: %w", err)
	}
	// Tác vụ đăng ký TRƯỚC khi ghi "ready": có "ready" mà không có ai làm thì lượt này treo tới lần bật máy sau.
	if err := u.sys.createTask(updaterExe(u.Root)); err != nil {
		return fmt.Errorf("không tạo được tác vụ Windows: %w", err)
	}
	st.Phase, st.StartedAt = PhaseReady, u.now()
	err = u.save(st)
	if err == nil {
		err = u.sys.runTask()
	}
	if err != nil {
		return errors.Join(u.Cancel(st, err), err)
	}
	return nil
}

// Cancel bỏ một lượt chưa đụng tới máy chủ.
func (u *Updater) Cancel(st *State, reason error) error {
	st.Phase, st.Error, st.FinishedAt = PhaseFailed, reason.Error(), u.now()
	return errors.Join(u.sys.deleteTask(), u.save(st))
}

// CleanLeftovers xoá exe đã tải và trình cập nhật của lượt trước; giữ state.json.
func CleanLeftovers(root string) {
	files, _ := filepath.Glob(filepath.Join(Dir(root), "vnet-*"))
	for _, f := range files {
		_ = os.Remove(f)
	}
}

func copyFile(src, dst string) error {
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer func() { _ = in.Close() }()
	if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
		return err
	}
	out, err := os.OpenFile(dst, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o755)
	if err != nil {
		return err
	}
	_, err = io.Copy(out, in)
	return errors.Join(err, out.Sync(), out.Close())
}
