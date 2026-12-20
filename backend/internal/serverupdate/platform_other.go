//go:build !windows

package serverupdate

import (
	"errors"
	"time"
)

var errWindowsOnly = errors.New("chỉ máy chủ Windows cài bằng bộ cài mới tự cập nhật được")

// Supported: Docker và máy phát triển cập nhật theo cách đã triển khai, không tự thay tệp của mình.
func Supported() bool { return false }

// FreeSpace chỉ cần trên Windows.
func FreeSpace(string) (uint64, error) { return 0, errWindowsOnly }

type noPlatform struct{}

func newPlatform() platform { return noPlatform{} }

func (noPlatform) stopService(time.Duration) error  { return errWindowsOnly }
func (noPlatform) startService() error              { return errWindowsOnly }
func (noPlatform) serviceRunning() (bool, error)    { return false, errWindowsOnly }
func (noPlatform) bootTime() time.Time              { return time.Time{} }
func (noPlatform) setInstalledVersion(string) error { return errWindowsOnly }
func (noPlatform) createTask(string) error          { return errWindowsOnly }
func (noPlatform) runTask() error                   { return errWindowsOnly }
func (noPlatform) deleteTask() error                { return nil }
