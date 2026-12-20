package service

import (
	"context"
	"errors"
	"log"
	"sync"
	"time"

	"github.com/vnet/core/internal/hub"
	"github.com/vnet/core/internal/serverupdate"
)

// Tự cập nhật máy chủ: hỏi GitHub có bản mới đã ký không và báo chủ quán. Phần tìm, kiểm chữ ký, tải và thay tệp
// nằm ở internal/serverupdate; tệp này nối nó với trang quản trị.

// ServerUpdateTopic là chủ đề realtime của khung Cập nhật máy chủ ("server-update:changed").
const ServerUpdateTopic = "server-update"

// releaseSource là serverupdate.Client; test thay bằng bản giả.
type releaseSource interface {
	Latest(ctx context.Context, current string) (*serverupdate.Available, error)
}

type ServerUpdateService struct {
	src releaseSource
	hub *hub.Hub

	// checking giữ một lượt hỏi GitHub tại một thời điểm, tách khỏi mu để trang vẫn đọc được tình trạng lúc đang hỏi.
	checking  sync.Mutex
	mu        sync.Mutex
	checkedAt time.Time
	checkErr  string
	available *serverupdate.Available
}

func NewServerUpdateService(src releaseSource, h *hub.Hub) *ServerUpdateService {
	return &ServerUpdateService{src: src, hub: h}
}

// ServerUpdateAvailable là phần của bản mới mà trang quản trị cần.
type ServerUpdateAvailable struct {
	Version        string    `json:"version"`
	Size           int64     `json:"size"`
	Notes          string    `json:"notes"`
	PublishedAt    time.Time `json:"published_at"`
	PageURL        string    `json:"page_url"`
	SetupURL       string    `json:"setup_url"`
	NeedsInstaller bool      `json:"needs_installer"`
}

type ServerUpdateStatus struct {
	Current string `json:"current"`
	// Blocked: vì sao bản này không bao giờ tìm được bản mới. "" | "custom_build" | "no_key".
	Blocked   string                 `json:"blocked"`
	CheckedAt *time.Time             `json:"checked_at"`
	CheckErr  string                 `json:"check_error"`
	Available *ServerUpdateAvailable `json:"available"`
}

func (s *ServerUpdateService) Status() ServerUpdateStatus {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := ServerUpdateStatus{Current: CoreVersion, CheckErr: s.checkErr}
	switch {
	case !serverupdate.ValidVersion(CoreVersion):
		out.Blocked = "custom_build"
	case len(serverupdate.TrustedKeys()) == 0:
		out.Blocked = "no_key"
	}
	if !s.checkedAt.IsZero() {
		t := s.checkedAt
		out.CheckedAt = &t
	}
	if a := s.available; a != nil {
		out.Available = &ServerUpdateAvailable{
			Version: a.Version, Size: a.Size, Notes: a.Notes, PublishedAt: a.PublishedAt,
			PageURL: a.PageURL, SetupURL: a.SetupURL, NeedsInstaller: a.NeedsInstaller,
		}
	}
	return out
}

var errDangKiemBanMoi = errors.New("đang kiểm bản mới, đợi một chút")

// Check hỏi GitHub. Hỏng thì giữ bản mới đã biết từ lần trước: mất mạng không làm thông báo biến mất.
func (s *ServerUpdateService) Check(ctx context.Context) error {
	if !s.checking.TryLock() {
		return errDangKiemBanMoi
	}
	defer s.checking.Unlock()

	a, err := s.src.Latest(ctx, CoreVersion)

	s.mu.Lock()
	defer s.mu.Unlock()
	s.checkedAt = time.Now()
	if err != nil {
		s.checkErr = err.Error()
		return err
	}
	s.checkErr = ""
	s.available = a
	return nil
}

// RunCheck là tác vụ định kỳ. Bản dựng riêng hay chưa có khoá thì không hỏi GitHub làm gì.
func (s *ServerUpdateService) RunCheck(ctx context.Context) error {
	if s.Status().Blocked != "" {
		return nil
	}
	before := s.knownVersion()
	if err := s.Check(ctx); err != nil {
		log.Printf("[cập nhật] kiểm bản mới: %v", err)
		return nil // đã hiện trên trang; quán mất mạng thì không cần thêm lỗi của bộ lập lịch
	}
	if v := s.knownVersion(); v != before {
		log.Printf("[cập nhật] có bản máy chủ mới: %s (đang chạy %s)", v, CoreVersion)
		s.hub.Changed(ServerUpdateTopic, nil)
	}
	return nil
}

func (s *ServerUpdateService) knownVersion() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.available == nil {
		return ""
	}
	return s.available.Version
}
