package service

import (
	"context"
	"errors"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"sync"
	"time"

	"github.com/vnet/core/internal/hub"
	"github.com/vnet/core/internal/model"
	"github.com/vnet/core/internal/serverupdate"
	"gorm.io/gorm"
)

// Tự cập nhật máy chủ: hỏi GitHub có bản mới đã ký không, báo chủ quán, và khi chủ quán bấm thì tải, sao lưu rồi giao
// việc thay exe cho một tác vụ Windows. Phần tìm, kiểm chữ ký, tải và thay tệp nằm ở internal/serverupdate; tệp này
// nối nó với trang quản trị, database và nhật ký.

// ServerUpdateTopic là chủ đề realtime của khung Cập nhật máy chủ ("server-update:changed").
const ServerUpdateTopic = "server-update"

// EventServerRestarting báo mọi trang quản trị đang mở: máy chủ sắp tắt vài giây.
const EventServerRestarting = "server:restarting"

const (
	// minFreeSpace: zip, hai bản exe và một bản sao lưu database.
	minFreeSpace = 1 << 30
	// launchTimeout: tác vụ Windows phải bắt tay vào việc trong quãng này, không thì coi như không chạy được.
	launchTimeout = time.Minute
)

// releaseSource là serverupdate.Client; test thay bằng bản giả.
type releaseSource interface {
	Latest(ctx context.Context, current string) (*serverupdate.Available, error)
	Download(ctx context.Context, a *serverupdate.Available, dir string, onProgress func(done int64)) (string, error)
}

// updateLauncher là serverupdate.Updater.
type updateLauncher interface {
	Launch(st *serverupdate.State) error
	Cancel(st *serverupdate.State, reason error) error
}

type ServerUpdateService struct {
	db     *gorm.DB
	src    releaseSource
	hub    *hub.Hub
	audit  *AuditService
	errs   *ErrorReportService
	backup func(notes string, createdBy *string) (*model.BackupLog, error)
	// root là thư mục cài (C:\VNET). supported: máy chủ này tự thay exe được.
	root      string
	supported bool
	launcher  updateLauncher
	tryExe    func(ctx context.Context, exe, version string) error
	freeSpace func(dir string) (uint64, error)

	// checking giữ một lượt hỏi GitHub tại một thời điểm, tách khỏi mu để trang vẫn đọc được tình trạng lúc đang hỏi.
	checking  sync.Mutex
	mu        sync.Mutex
	checkedAt time.Time
	checkErr  string
	available *serverupdate.Available
	job       *ServerUpdateJob
	notified  time.Time
}

func NewServerUpdateService(db *gorm.DB, h *hub.Hub, audit *AuditService, backup *BackupService, port int) *ServerUpdateService {
	root := ""
	if exe, err := os.Executable(); err == nil {
		root = filepath.Dir(exe)
	}
	return &ServerUpdateService{
		db: db, src: serverupdate.NewClient(), hub: h, audit: audit, errs: NewErrorReportService(db), backup: backup.CreateNow,
		root: root, supported: serverupdate.Supported() && root != "", launcher: serverupdate.NewUpdater(root, port),
		tryExe: serverupdate.TryExe, freeSpace: serverupdate.FreeSpace,
	}
}

// ServerUpdateAvailable là phần của bản mới mà trang quản trị cần.
type ServerUpdateAvailable struct {
	Version        string `json:"version"`
	Size           int64  `json:"size"`
	Notes          string `json:"notes"`
	SignedAt       string `json:"signed_at"`
	PageURL        string `json:"page_url"`
	NeedsInstaller bool   `json:"needs_installer"`
}

// Các bước của một lượt cập nhật, theo thứ tự trang quản trị hiện ra.
const (
	JobDownloading = "downloading"
	JobChecking    = "checking"
	JobBackingUp   = "backing_up"
	JobRestarting  = "restarting"
	JobVerifying   = "verifying" // máy chủ đã lên lại, trình cập nhật còn đang kiểm
	JobFailed      = "failed"    // hỏng trước khi đụng tới máy chủ
)

type ServerUpdateJob struct {
	Phase   string `json:"phase"`
	Version string `json:"version"`
	Done    int64  `json:"done"`
	Total   int64  `json:"total"`
	Error   string `json:"error"`
}

func (j *ServerUpdateJob) running() bool { return j != nil && j.Phase != JobFailed }

// ServerUpdateResult là kết quả của lượt gần nhất, đọc từ state.json.
type ServerUpdateResult struct {
	From       string    `json:"from"`
	To         string    `json:"to"`
	Result     string    `json:"result"` // done | rolled_back | failed
	Error      string    `json:"error"`
	BackupFile string    `json:"backup_file"`
	FinishedAt time.Time `json:"finished_at"`
}

// ServerUpdateImpact để chủ quán cân nhắc trước khi bấm.
type ServerUpdateImpact struct {
	ActiveSessions   int64    `json:"active_sessions"`
	DownloadingGames []string `json:"downloading_games"`
}

type ServerUpdateStatus struct {
	Current string `json:"current"`
	// Blocked: vì sao bản này không bao giờ tìm được bản mới. "" | "custom_build" | "no_key".
	Blocked    string                 `json:"blocked"`
	CanInstall bool                   `json:"can_install"`
	CheckedAt  *time.Time             `json:"checked_at"`
	CheckErr   string                 `json:"check_error"`
	Available  *ServerUpdateAvailable `json:"available"`
	Impact     *ServerUpdateImpact    `json:"impact"`
	Job        *ServerUpdateJob       `json:"job"`
	Last       *ServerUpdateResult    `json:"last"`
}

func (s *ServerUpdateService) Status() ServerUpdateStatus {
	out := s.memoryStatus()
	if !s.supported {
		return out
	}
	st, err := serverupdate.LoadState(s.root)
	if err != nil {
		log.Printf("[cập nhật] %v", err)
	}
	switch {
	case st == nil:
	case !st.Final():
		if out.Job == nil {
			out.Job = &ServerUpdateJob{Phase: JobVerifying, Version: st.To}
		}
	default:
		out.Last = &ServerUpdateResult{From: st.From, To: st.To, Result: st.Phase, Error: st.Error,
			BackupFile: filepath.Base(st.BackupFile), FinishedAt: st.FinishedAt}
	}
	if out.Available != nil && s.db != nil {
		im := &ServerUpdateImpact{DownloadingGames: []string{}}
		s.db.Model(&model.MachineSession{}).Where("is_active = ?", true).Count(&im.ActiveSessions)
		s.db.Model(&model.Game{}).Where("status = ?", model.GameStatusDownloading).Order("name").Pluck("name", &im.DownloadingGames)
		out.Impact = im
	}
	return out
}

func (s *ServerUpdateService) memoryStatus() ServerUpdateStatus {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := ServerUpdateStatus{Current: CoreVersion, CheckErr: s.checkErr, CanInstall: s.supported}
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
			Version: a.Version, Size: a.Size, Notes: a.Notes, SignedAt: a.SignedAt,
			PageURL: a.PageURL(), NeedsInstaller: a.NeedsInstaller,
		}
	}
	if s.job != nil {
		j := *s.job
		out.Job = &j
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
	if s.memoryStatus().Blocked != "" {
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

// Install bắt đầu cập nhật lên đúng bản chủ quán đang nhìn thấy rồi trả về ngay; tiến độ xem ở Status.
func (s *ServerUpdateService) Install(version, userID string) error {
	if !s.supported {
		return errors.New("máy chủ này không cài bằng bộ cài Windows nên không tự cập nhật được")
	}
	// Reported chứ không chỉ Final: ReportLastRun còn ghi lại state.json của lượt trước, chen vào giữa là lượt mới mất
	// tệp trạng thái của mình.
	if st, err := serverupdate.LoadState(s.root); err == nil && st != nil && (!st.Final() || !st.Reported) {
		return errors.New("lượt cập nhật trước chưa xong, đợi vài giây rồi bấm lại")
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	a := s.available
	switch {
	case s.job.running():
		return errors.New("đang cập nhật rồi")
	case a == nil || a.Version != version:
		return errors.New("bản này không còn là bản mới nhất, bấm Kiểm ngay rồi thử lại")
	case a.NeedsInstaller:
		return errors.New("bản này phải cài bằng bộ cài đầy đủ")
	}
	if free, err := s.freeSpace(s.root); err != nil {
		return fmt.Errorf("không xem được chỗ trống trên ổ đĩa: %w", err)
	} else if free < minFreeSpace {
		return fmt.Errorf("ổ đĩa máy chủ chỉ còn %d MB, cần ít nhất %d MB", free>>20, minFreeSpace>>20)
	}
	s.job = &ServerUpdateJob{Phase: JobDownloading, Version: version, Total: a.Size}
	s.log(userID, "start_server_update", fmt.Sprintf("Cập nhật máy chủ %s → %s: bắt đầu", CoreVersion, version), version)
	go func() {
		if err := s.runInstall(context.Background(), version, userID); err != nil {
			s.failJob(version, userID, err)
		}
	}()
	return nil
}

func (s *ServerUpdateService) runInstall(ctx context.Context, version, userID string) error {
	// Hỏi lại: lần kiểm gần nhất có thể từ sáu giờ trước, và bản lỗi đã bị rút thì không được cài.
	if err := s.Check(ctx); err != nil {
		return err
	}
	s.mu.Lock()
	a := s.available
	s.mu.Unlock()
	if a == nil || a.Version != version {
		return errors.New("bản này vừa được rút lại hoặc đã có bản mới hơn")
	}

	exe, err := s.src.Download(ctx, a, serverupdate.Dir(s.root), func(done int64) {
		s.setJob(ServerUpdateJob{Phase: JobDownloading, Version: version, Done: done, Total: a.Size})
	})
	if err != nil {
		return fmt.Errorf("tải bản mới: %w", err)
	}
	s.setJob(ServerUpdateJob{Phase: JobChecking, Version: version})
	if err := s.tryExe(ctx, exe, version); err != nil {
		return err
	}
	s.setJob(ServerUpdateJob{Phase: JobBackingUp, Version: version})
	var by *string
	if userID != "" {
		by = &userID
	}
	backup, err := s.backup("Trước khi cập nhật máy chủ lên "+version, by)
	if err != nil {
		return err
	}

	s.setJob(ServerUpdateJob{Phase: JobRestarting, Version: version})
	s.hub.BroadcastToType(hub.Event{Type: EventServerRestarting, Data: map[string]string{"version": version}}, hub.ClientTypeAdmin)
	st := &serverupdate.State{From: CoreVersion, To: version, ExeSHA256: a.ExeSHA256, BackupFile: backup.FilePath,
		UserID: userID, SchemaBad: SchemaError != ""}
	if err := s.launcher.Launch(st); err != nil {
		return err
	}
	return s.waitForUpdater(st)
}

// waitForUpdater: bình thường dịch vụ bị dừng trước khi hàm này trả về. Trả về được là trình cập nhật đã bỏ cuộc mà
// chưa đụng tới máy chủ, hoặc không hề chạy.
func (s *ServerUpdateService) waitForUpdater(st *serverupdate.State) error {
	for deadline := time.Now().Add(launchTimeout); ; time.Sleep(500 * time.Millisecond) {
		cur, err := serverupdate.LoadState(s.root)
		if err == nil && cur != nil && cur.Final() {
			return errors.New(cur.Error)
		}
		if err == nil && cur != nil && cur.Phase == serverupdate.PhaseReady && time.Now().After(deadline) {
			reason := errors.New("tác vụ Windows \"VNET Server Update\" không chạy, chưa thay đổi gì")
			return errors.Join(reason, s.launcher.Cancel(st, reason))
		}
	}
}

func (s *ServerUpdateService) setJob(j ServerUpdateJob) {
	s.mu.Lock()
	samePhase := s.job != nil && s.job.Phase == j.Phase
	s.job = &j
	// Tiến độ tải báo tối đa mỗi giây một lần: mỗi tin là mọi trang đang mở gọi lại API.
	quiet := samePhase && time.Since(s.notified) < time.Second
	if !quiet {
		s.notified = time.Now()
	}
	s.mu.Unlock()
	if !quiet {
		s.hub.Changed(ServerUpdateTopic, nil)
	}
}

func (s *ServerUpdateService) failJob(version, userID string, err error) {
	log.Printf("[cập nhật] lên %s không thành: %v", version, err)
	// Lượt này đã báo xong ở đây: lần khởi động sau không báo lại từ state.json.
	if st, lerr := serverupdate.LoadState(s.root); lerr == nil && st != nil && st.Final() && !st.Reported {
		st.Reported = true
		_ = serverupdate.SaveState(s.root, st)
	}
	s.log(userID, "server_update_failed", fmt.Sprintf("Cập nhật máy chủ %s → %s không thành, máy chủ không bị thay đổi: %s", CoreVersion, version, err), version)
	s.setJob(ServerUpdateJob{Phase: JobFailed, Version: version, Error: err.Error()})
}

func (s *ServerUpdateService) log(userID, action, description, version string) {
	var by *string
	if userID != "" {
		by = &userID
	}
	_ = s.audit.Log(&LogAuditRequest{Action: action, EntityType: "server", UserID: by, Description: description,
		Metadata: map[string]interface{}{"from": CoreVersion, "to": version}})
}

// ReportLastRun chạy một lần lúc máy chủ khởi động: nếu nó vừa được thay exe thì đợi trình cập nhật kết luận rồi ghi
// kết quả vào nhật ký và báo trang quản trị.
func (s *ServerUpdateService) ReportLastRun(ctx context.Context) {
	if !s.supported {
		return
	}
	st, err := serverupdate.LoadState(s.root)
	if err != nil || st == nil || st.Reported {
		s.cleanLeftovers()
		return
	}
	if st.Phase == serverupdate.PhaseReady {
		// Trình cập nhật ghi bước kế tiếp TRƯỚC khi dừng dịch vụ, nên khởi động lên mà còn "ready" nghĩa là có ai đó
		// hay Windows tắt dịch vụ trước khi nó kịp làm.
		if err := s.launcher.Cancel(st, errors.New("máy chủ khởi động lại trước khi kịp cài, chưa thay đổi gì")); err != nil {
			log.Printf("[cập nhật] %v", err)
		}
	}
	for !st.Final() {
		select {
		case <-ctx.Done():
			return
		case <-time.After(time.Second):
		}
		if cur, err := serverupdate.LoadState(s.root); err == nil && cur != nil {
			st = cur
		}
	}

	switch st.Phase {
	case serverupdate.PhaseDone:
		s.log(st.UserID, "server_update_done", fmt.Sprintf("Đã cập nhật máy chủ %s → %s", st.From, st.To), st.To)
	case serverupdate.PhaseRolledBack:
		s.log(st.UserID, "server_update_failed", fmt.Sprintf("Cập nhật máy chủ lên %s hỏng, đã về bản %s: %s", st.To, st.From, st.Error), st.To)
	default:
		s.log(st.UserID, "server_update_failed", fmt.Sprintf("Cập nhật máy chủ lên %s hỏng: %s", st.To, st.Error), st.To)
	}
	if st.Phase != serverupdate.PhaseDone && st.Touched {
		if err := s.errs.Record(ErrorReportInput{Source: ErrorSourceServer, Kind: "error", Location: "server-update",
			Message: fmt.Sprintf("Cập nhật máy chủ %s → %s hỏng: %s", st.From, st.To, st.Error),
			Detail:  "Bản sao lưu trước khi cập nhật: " + st.BackupFile + "\nXem thêm logs\\update.log và logs\\server.log.", Version: CoreVersion}); err != nil {
			log.Printf("[cập nhật] không ghi được nhật ký lỗi: %v", err)
		}
		s.hub.Changed("error-reports", nil)
	}
	st.Reported = true
	if err := serverupdate.SaveState(s.root, st); err != nil {
		log.Printf("[cập nhật] không ghi được state.json: %v", err)
	}
	s.hub.Changed(ServerUpdateTopic, nil)
	// Trình cập nhật thoát ngay sau khi ghi kết quả; đợi nó nhả tệp của chính nó.
	select {
	case <-ctx.Done():
	case <-time.After(10 * time.Second):
		s.cleanLeftovers()
	}
}

// cleanLeftovers không dọn khi lượt mới đã bắt đầu: tệp nó vừa tải nằm cùng thư mục.
func (s *ServerUpdateService) cleanLeftovers() {
	s.mu.Lock()
	defer s.mu.Unlock()
	if !s.job.running() {
		serverupdate.CleanLeftovers(s.root)
	}
}
