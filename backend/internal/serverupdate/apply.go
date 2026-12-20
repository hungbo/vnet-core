package serverupdate

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"net/http"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"
)

// Giới hạn thời gian. Máy trạm có khách khoá màn hình khi mất máy chủ 60 giây, máy chủ vừa lên đóng phiên của máy im
// lặng quá 120 giây, và máy trạm tự khởi động lại ở 300 giây (client/src/supervise.go, scheduler/jobs.go). Dừng chậm
// nhất + chờ bản mới hết giờ + trả bản cũ phải nằm dưới 120 giây, nên tăng một số ở đây phải giảm số khác.
const (
	// stopTimeout: vnet-server cho HTTP 15 giây rồi đợi phần tải game tối đa 30 giây (cmd/server/main.go).
	stopTimeout   = 45 * time.Second
	healthTimeout = 45 * time.Second
	// Máy vừa bật lại sau khi mất điện: PostgreSQL còn đang phục hồi, và không còn khách nào để giữ giờ.
	bootHealthTimeout = 4 * time.Minute
	maxRuns           = 3
	keepBackups       = 2
)

// platform là những việc phải nhờ hệ điều hành. Windows: platform_windows.go. Test thay bằng bản giả.
type platform interface {
	// stopService dừng dịch vụ và đợi tiến trình thoát hẳn; quá timeout thì kết thúc tiến trình. Đã dừng sẵn không
	// phải lỗi.
	stopService(timeout time.Duration) error
	// startService bật dịch vụ; đang chạy sẵn không phải lỗi.
	startService() error
	serviceRunning() (bool, error)
	// bootTime là lúc máy bật.
	bootTime() time.Time
	// setInstalledVersion sửa số bản ở mục gỡ cài đặt của Windows.
	setInstalledVersion(version string) error
	createTask(exe string) error
	runTask() error
	deleteTask() error
}

// Updater thay exe của máy chủ. Nó chạy ở tiến trình riêng (tác vụ Windows) vì dịch vụ phải tắt trong lúc đó.
type Updater struct {
	Root string // thư mục cài, C:\VNET
	Port int    // SERVER_PORT

	sys    platform
	health func(ctx context.Context) (*healthInfo, error)
	sleep  func(time.Duration)
	now    func() time.Time
	// rename và save tách ra để test tắt ngang được ở giữa mọi thao tác ghi đĩa.
	rename func(from, to string) error
	save   func(*State) error
}

// NewUpdater dựng trình cập nhật cho máy đang chạy.
func NewUpdater(root string, port int) *Updater {
	u := &Updater{Root: root, Port: port, sys: newPlatform(), sleep: time.Sleep, now: time.Now}
	u.health = u.httpHealth
	u.rename = retryRename
	u.save = func(st *State) error { return SaveState(root, st) }
	return u
}

func (u *Updater) exe() string            { return filepath.Join(u.Root, ExeName) }
func (u *Updater) backup(v string) string { return u.exe() + ".bak-" + v }
func (u *Updater) staged(v string) string { return stagedExe(u.Root, v) }

func stagedExe(root, version string) string {
	return filepath.Join(Dir(root), "vnet-server-"+version+".exe")
}

// Run làm tiếp lượt đang dở trong state.json cho tới khi xong. Gọi lại bao nhiêu lần, ngắt ở đâu cũng được: mỗi bước
// nhìn tệp thật trên đĩa chứ không chỉ tin state.json.
func (u *Updater) Run() error {
	// Tác vụ còn mốc "chạy khi bật máy": xoá nó ở MỌI đường ra, trừ khi tiến trình bị tắt ngang.
	defer func() {
		if err := u.sys.deleteTask(); err != nil {
			log.Printf("không xoá được tác vụ: %v", err)
		}
	}()
	st, err := LoadState(u.Root)
	if err != nil {
		return err
	}
	if st == nil || st.Final() {
		return nil
	}
	log.Printf("=== %s → %s, đang ở bước %s", st.From, st.To, st.Phase)

	rebooted := u.sys.bootTime().After(st.StartedAt)
	if st.Phase == PhaseReady && rebooted {
		// Máy tắt trước khi đụng tới máy chủ. Không tự cài lúc bật máy: chủ quán bấm từ hôm trước, giờ có thể đang
		// mở cửa. Bấm lại là xong.
		return u.finish(st, PhaseFailed, errors.New("máy tắt trước khi kịp cài, chưa thay đổi gì"))
	}
	st.Runs++
	if err := u.save(st); err != nil {
		log.Printf("không ghi được state.json: %v", err)
	}
	limit := healthTimeout
	if rebooted {
		limit = bootHealthTimeout
	}

	if st.Phase != PhaseRollingBack {
		err = errors.New("máy tắt ngang quá nhiều lần trong lúc cập nhật")
		if st.Runs <= maxRuns {
			err = u.install(st, limit)
		}
		if err == nil {
			return u.finish(st, PhaseDone, nil)
		}
		if !st.Touched {
			return u.finish(st, PhaseFailed, err)
		}
		log.Printf("bản mới không dùng được: %v", err)
		st.Phase, st.Error = PhaseRollingBack, err.Error()
		if err := u.save(st); err != nil {
			log.Printf("không ghi được state.json: %v", err) // vẫn phải trả bản cũ về
		}
	}
	reason := errors.New(st.Error)
	if err := u.rollback(st, limit); err != nil {
		return u.finish(st, PhaseFailed, fmt.Errorf("%w; trả bản cũ về cũng hỏng: %w", reason, err))
	}
	return u.finish(st, PhaseRolledBack, reason)
}

// install đưa exe mới vào chỗ và chờ nó khoẻ.
func (u *Updater) install(st *State, limit time.Duration) error {
	if st.Phase != PhaseVerifying {
		in, err := u.isNew(u.exe(), st)
		if err != nil {
			return err
		}
		if !in {
			// Kiểm lại đúng tệp sắp chạy bằng SYSTEM, trước khi dừng máy chủ.
			if ok, err := u.isNew(u.staged(st.To), st); err != nil || !ok {
				return errors.Join(errors.New("tệp bản mới không còn đúng như lúc tải về"), err)
			}
			// Exe cũ còn ở chỗ mà đã có .bak cùng số bản: đó là bản của một lượt trước. Để lại thì lúc quay lui sẽ
			// lấy nhầm nó.
			if exists(u.exe()) {
				if err := os.Remove(u.backup(st.From)); err != nil && !errors.Is(err, os.ErrNotExist) {
					return fmt.Errorf("không dọn được bản sao lưu cũ: %w", err)
				}
			}
		}
		st.Phase, st.Touched = PhaseSwapping, true
		if err := u.save(st); err != nil {
			st.Touched = false // chưa dừng gì cả
			return fmt.Errorf("không ghi được state.json: %w", err)
		}
		log.Print("dừng dịch vụ")
		if err := u.sys.stopService(stopTimeout); err != nil {
			return fmt.Errorf("không dừng được dịch vụ: %w", err)
		}
		if !in {
			// Mất điện giữa hai lần đổi tên thì exe đã ở tên .bak, chỉ còn việc đưa bản mới vào.
			if exists(u.exe()) {
				if err := u.rename(u.exe(), u.backup(st.From)); err != nil {
					return fmt.Errorf("không cất được bản cũ: %w", err)
				}
			}
			if err := u.rename(u.staged(st.To), u.exe()); err != nil {
				return fmt.Errorf("không đưa được bản mới vào: %w", err)
			}
		}
		st.Phase = PhaseVerifying
		if err := u.save(st); err != nil {
			return fmt.Errorf("không ghi được state.json: %w", err)
		}
		log.Print("đã thay exe")
	}
	if err := u.sys.startService(); err != nil {
		return fmt.Errorf("không bật được dịch vụ: %w", err)
	}
	return u.waitHealthy(st.To, limit, !st.SchemaBad)
}

// rollback trả exe cũ về và chờ nó khoẻ.
func (u *Updater) rollback(st *State, limit time.Duration) error {
	log.Printf("trả bản %s về", st.From)
	if err := u.sys.stopService(stopTimeout); err != nil {
		return fmt.Errorf("không dừng được dịch vụ: %w", err)
	}
	bak := u.backup(st.From)
	// Không còn .bak nghĩa là exe cũ đã ở đúng chỗ: hoặc chưa kịp cất đi, hoặc lần chạy trước đã trả về rồi.
	if exists(bak) {
		if err := u.rename(bak, u.exe()); err != nil {
			return fmt.Errorf("không trả được tệp: %w", err)
		}
	}
	if err := u.sys.startService(); err != nil {
		return fmt.Errorf("không bật được dịch vụ: %w", err)
	}
	return u.waitHealthy(st.From, limit, false)
}

func (u *Updater) finish(st *State, phase string, reason error) error {
	st.Phase, st.FinishedAt, st.Error = phase, u.now(), ""
	if reason != nil {
		st.Error = reason.Error()
	}
	log.Printf("=== kết quả: %s %s", phase, st.Error)
	if err := u.save(st); err != nil {
		return err
	}
	if phase == PhaseDone {
		if err := u.sys.setInstalledVersion(st.To); err != nil {
			log.Printf("không sửa được số bản ở mục gỡ cài đặt: %v", err)
		}
		u.pruneBackups()
	}
	return reason
}

// pruneBackups giữ vài bản cũ gần nhất. Chỉ đụng tệp .bak-X.Y.Z do chính nó tạo: bản sao lưu tay của quán
// (.bak-truoc-v1130…) không bao giờ bị xoá.
func (u *Updater) pruneBackups() {
	files, _ := filepath.Glob(u.exe() + ".bak-*")
	prefix := ExeName + ".bak-"
	var versions []string
	for _, f := range files {
		if v := strings.TrimPrefix(filepath.Base(f), prefix); ValidVersion(v) {
			versions = append(versions, v)
		}
	}
	sort.Slice(versions, func(i, j int) bool { return CompareVersions(versions[i], versions[j]) > 0 })
	for i, v := range versions {
		if i >= keepBackups {
			_ = os.Remove(u.backup(v))
		}
	}
}

func (u *Updater) isNew(path string, st *State) (bool, error) {
	if !exists(path) {
		return false, nil
	}
	sum, err := FileSHA256(path)
	return sum == st.ExeSHA256, err
}

type healthInfo struct {
	Version string `json:"version"`
	Schema  string `json:"schema"`
}

// waitHealthy chờ đúng bản version trả lời. Không đợi hết giờ khi đã biết chắc là hỏng: dịch vụ tắt ngang, hay (với
// needSchema) nâng database không được.
func (u *Updater) waitHealthy(version string, limit time.Duration, needSchema bool) error {
	deadline := u.now().Add(limit)
	var last error
	stopped := 0
	for u.now().Before(deadline) {
		ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
		h, err := u.health(ctx)
		cancel()
		switch {
		case err != nil:
			last = err
		case h.Version != version:
			last = fmt.Errorf("máy chủ đang trả lời là bản %s", h.Version)
		case needSchema && h.Schema != "ok":
			return fmt.Errorf("bản %s không nâng được database, xem logs\\server.log", version)
		default:
			log.Printf("bản %s khoẻ", version)
			return nil
		}
		if running, err := u.sys.serviceRunning(); err == nil && !running {
			// Hai lần liền: lần đầu có thể rơi đúng lúc dịch vụ đang bật.
			if stopped++; stopped >= 2 {
				return fmt.Errorf("bản %s tắt ngay sau khi bật, xem logs\\server.log", version)
			}
		} else {
			stopped = 0
		}
		u.sleep(500 * time.Millisecond)
	}
	log.Printf("câu trả lời cuối: %v", last)
	return fmt.Errorf("bản %s không trả lời sau %d giây, xem logs\\server.log", version, int(limit.Seconds()))
}

// localClient không dùng proxy của hệ thống: hỏi chính máy này.
var localClient = &http.Client{Transport: &http.Transport{Proxy: nil, DisableKeepAlives: true}}

func (u *Updater) httpHealth(ctx context.Context) (*healthInfo, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, fmt.Sprintf("http://127.0.0.1:%d/api/health", u.Port), nil)
	if err != nil {
		return nil, err
	}
	resp, err := localClient.Do(req)
	if err != nil {
		return nil, err
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("/api/health trả mã %d", resp.StatusCode)
	}
	var body struct {
		Data healthInfo `json:"data"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&body); err != nil {
		return nil, err
	}
	return &body.Data, nil
}

func exists(path string) bool {
	_, err := os.Stat(path)
	return err == nil
}

// retryRename: trình diệt virus hay giữ tệp .exe vừa ghi vài giây để quét, và Windows từ chối đổi tên lúc đó.
func retryRename(from, to string) error {
	var err error
	for range 20 {
		if err = os.Rename(from, to); err == nil || errors.Is(err, os.ErrNotExist) {
			return err
		}
		time.Sleep(250 * time.Millisecond)
	}
	return err
}
