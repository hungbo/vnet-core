package serverupdate

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"time"
)

// Các bước của một lượt thay exe, ghi vào state.json TRƯỚC khi làm việc của bước đó: mất điện ở đâu thì lần bật
// máy sau đọc tệp này là biết phải làm gì.
const (
	PhaseReady       = "ready"        // đã tải, kiểm và sao lưu xong; chưa đụng gì tới máy chủ
	PhaseSwapping    = "swapping"     // đang dừng dịch vụ và đổi tệp
	PhaseVerifying   = "verifying"    // exe mới đã vào chỗ, đang chờ nó khoẻ
	PhaseRollingBack = "rolling_back" // đang trả exe cũ về
	// Ba bước cuối.
	PhaseDone       = "done"
	PhaseRolledBack = "rolled_back" // bản mới không chạy được, đã về bản cũ và bản cũ khoẻ
	PhaseFailed     = "failed"      // xem Error; gồm cả lượt bị huỷ trước khi đụng tới máy chủ
)

// State là nội dung state.json, dùng chung giữa vnet-server (ghi lúc ready, đọc kết quả) và trình cập nhật.
type State struct {
	From      string `json:"from"`
	To        string `json:"to"`
	ExeSHA256 string `json:"exe_sha256"`
	Phase     string `json:"phase"`
	// Touched: đã dừng dịch vụ hay đổi tệp. Lượt failed mà chưa Touched là máy chủ chưa hề bị đụng tới.
	Touched    bool   `json:"touched"`
	Error      string `json:"error,omitempty"`
	BackupFile string `json:"backup_file"`
	// SchemaBad: ngay bản ĐANG chạy cũng không nâng được database. Khi đó không bắt bẻ bản mới cùng lỗi ấy, nếu
	// không thì quán này không bao giờ cập nhật được, kể cả lên bản sửa đúng lỗi đó.
	SchemaBad  bool      `json:"schema_bad"`
	UserID     string    `json:"user_id"`
	StartedAt  time.Time `json:"started_at"`
	FinishedAt time.Time `json:"finished_at"`
	// Runs đếm số lần trình cập nhật chạy cho lượt này; quá nhiều là máy cứ tắt ngang giữa chừng.
	Runs int `json:"runs"`
	// Reported: vnet-server đã ghi kết quả vào nhật ký.
	Reported bool `json:"reported"`
}

// Final: lượt này đã xong, dù kết quả ra sao.
func (s *State) Final() bool {
	return s.Phase == PhaseDone || s.Phase == PhaseRolledBack || s.Phase == PhaseFailed
}

// Dir là thư mục làm việc của việc cập nhật dưới thư mục cài (C:\VNET\update). Bộ cài đã khoá quyền thư mục cài nên
// chỉ SYSTEM và quản trị viên ghi được vào đây.
func Dir(root string) string { return filepath.Join(root, "update") }

func statePath(root string) string { return filepath.Join(Dir(root), "state.json") }

// LoadState đọc lượt gần nhất; nil là chưa có lượt nào.
func LoadState(root string) (*State, error) {
	b, err := os.ReadFile(statePath(root))
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var s State
	if err := json.Unmarshal(b, &s); err != nil {
		return nil, fmt.Errorf("state.json hỏng: %w", err)
	}
	return &s, nil
}

// SaveState ghi qua tệp tạm rồi đổi tên: mất điện lúc ghi thì còn nguyên bản trước.
func SaveState(root string, s *State) error {
	b, err := json.MarshalIndent(s, "", "  ")
	if err != nil {
		return err
	}
	if err := os.MkdirAll(Dir(root), 0o755); err != nil {
		return err
	}
	tmp := statePath(root) + ".tmp"
	f, err := os.OpenFile(tmp, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o644)
	if err != nil {
		return err
	}
	_, err = f.Write(b)
	if err == nil {
		err = f.Sync()
	}
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	if err != nil {
		return err
	}
	return retryRename(tmp, statePath(root))
}
