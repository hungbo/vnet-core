package main

import (
	"context"
	"encoding/xml"
	"fmt"
	"log"
	"sort"
	"strconv"
	"strings"
	"time"
	"unicode"
)

// Báo game tự tắt về "Nhật ký lỗi" của admin.
//
// Khách kể "đang chơi thì game tự tắt, không báo gì" (FC Online trên MAY22/MAY23, 05/12/2026), mà máy diskless khởi động
// lại là mất mọi dấu vết Windows ghi về lần tắt đó, nên không ai biết game sập ở đâu. Hai đường, bổ sung cho nhau:
//
//   - Dịch vụ nền (SYSTEM) đọc nhật ký Application của Windows mỗi phút: sự kiện 1000 "Application Error" (tiến trình sập,
//     có tệp gây lỗi và mã lỗi) và 1002 "Application Hang" (treo, Windows tắt nó). runAppCrashWatcher.
//   - Giao diện (phiên của khách) giữ một handle tới ứng dụng đang ở trên cùng màn hình và đọc mã thoát khi nó tắt. Game có
//     bộ bắt crash riêng (crashpad, BugTrap…) tự tắt mình bằng chính mã lỗi mà Windows không ghi sự kiện 1000; mã thoát dạng
//     NTSTATUS (0xC0000005…) là dấu hiệu sập. runGameExitWatcher.
//
// Chỉ gửi tên tệp, phiên bản, mã lỗi và đường dẫn, không gửi gì của khách.

// appCrash là một lần sập hay treo đọc được từ nhật ký Windows.
type appCrash struct {
	Hang       bool
	App        string
	AppVersion string
	AppPath    string
	Module     string
	ModVersion string
	ModulePath string
	Code       string
	Offset     string
	At         time.Time
	RecordID   uint64
}

// Cấu trúc XML của `wevtutil qe ... /f:xml`: nhiều <Event> nối liền, không có phần tử gốc.
type wevtEvent struct {
	System struct {
		Provider struct {
			Name string `xml:"Name,attr"`
		} `xml:"Provider"`
		EventID     string `xml:"EventID"`
		TimeCreated struct {
			SystemTime string `xml:"SystemTime,attr"`
		} `xml:"TimeCreated"`
		EventRecordID uint64 `xml:"EventRecordID"`
	} `xml:"System"`
	Data []struct {
		Name  string `xml:"Name,attr"`
		Value string `xml:",chardata"`
	} `xml:"EventData>Data"`
}

// Vị trí các trường khi <Data> không có tên (Windows 10 ghi như vậy cho cả hai sự kiện).
var (
	appErrorFields = []string{"AppName", "AppVersion", "AppTimeStamp", "ModuleName", "ModuleVersion", "ModuleTimeStamp",
		"ExceptionCode", "FaultingOffset", "ProcessId", "ProcessCreationTime", "AppPath", "ModulePath"}
	appHangFields = []string{"AppName", "AppVersion", "ProcessID", "StartTime", "TerminationTime", "AppPath"}
)

// parseCrashEvents đọc đầu ra XML của wevtutil. Sự kiện lạ (không phải 1000/1002 của hai nguồn trên) bị bỏ qua.
func parseCrashEvents(out []byte) []appCrash {
	dec := xml.NewDecoder(strings.NewReader("<Events>" + string(out) + "</Events>"))
	var root struct {
		Events []wevtEvent `xml:"Event"`
	}
	if err := dec.Decode(&root); err != nil {
		return nil
	}
	var res []appCrash
	for _, e := range root.Events {
		var names []string
		hang := false
		switch {
		case e.System.Provider.Name == "Application Error" && strings.TrimSpace(e.System.EventID) == "1000":
			names = appErrorFields
		case e.System.Provider.Name == "Application Hang" && strings.TrimSpace(e.System.EventID) == "1002":
			names, hang = appHangFields, true
		default:
			continue
		}
		f := map[string]string{}
		for i, d := range e.Data {
			key := d.Name
			if key == "" && i < len(names) {
				key = names[i]
			}
			f[key] = sachTruong(d.Value)
		}
		at, _ := time.Parse(time.RFC3339Nano, e.System.TimeCreated.SystemTime)
		res = append(res, appCrash{
			Hang: hang, App: f["AppName"],
			AppVersion: f["AppVersion"], AppPath: f["AppPath"], Module: f["ModuleName"], ModVersion: f["ModuleVersion"],
			ModulePath: f["ModulePath"], Code: strings.TrimPrefix(strings.ToLower(f["ExceptionCode"]), "0x"),
			Offset: f["FaultingOffset"], At: at, RecordID: e.System.EventRecordID,
		})
	}
	return res
}

// laTepHeThong: tệp chạy nằm trong thư mục Windows (explorer, dịch vụ hệ thống…): không phải việc của quán. Chỉ để bớt
// báo thừa: lọt qua thì chỉ là thêm một dòng báo.
func laTepHeThong(path string) bool {
	p := strings.ToLower(strings.ReplaceAll(strings.TrimSpace(path), "/", `\`))
	p = strings.TrimPrefix(strings.TrimPrefix(p, `\\?\`), `\\.\`)
	return len(p) > 3 && p[1] == ':' && strings.HasPrefix(p[2:], `\windows\`)
}

// truongToiDa: trường đọc từ nhật ký Windows hay từ tiến trình là dữ liệu của máy khách, không tin được: cắt ngắn.
const truongToiDa = 260

// sachTruong bỏ ký tự điều khiển (xuống dòng giả dạng một dòng báo khác) và cắt còn truongToiDa ký tự.
func sachTruong(s string) string {
	s = strings.Map(func(r rune) rune {
		// C0, DEL, C1 (có U+0085 NEL) và hai dấu ngắt dòng/đoạn của Unicode.
		if unicode.IsControl(r) || r == 0x2028 || r == 0x2029 {
			return ' '
		}
		return r
	}, strings.TrimSpace(s))
	if r := []rune(s); len(r) > truongToiDa {
		s = string(r[:truongToiDa])
	}
	return s
}

// anNguoiDung thay tên tài khoản Windows trong đường dẫn hồ sơ (C:\Users\<tên>\…) bằng "…": đường dẫn đủ để biết game nào.
func anNguoiDung(path string) string {
	// Tìm và cắt trên CÙNG một chuỗi: "/" → "\" giữ nguyên số byte, còn chuyển chữ thường thì không (vài ký tự Unicode
	// đổi độ dài), nên so khớp không phân biệt hoa thường từng đoạn bằng EqualFold thay vì ToLower cả chuỗi.
	p := strings.ReplaceAll(sachTruong(path), "/", `\`)
	const mau = `:\users\`
	for i := 0; i+len(mau) <= len(p); i++ {
		if !strings.EqualFold(p[i:i+len(mau)], mau) {
			continue
		}
		start := i + len(mau)
		end := strings.IndexByte(p[start:], '\\')
		if end < 0 {
			return p[:start] + "…"
		}
		return p[:start] + "…" + p[start+end:]
	}
	return p
}

// crashMessage dựng dòng báo lỗi cho một sự kiện: tin nhắn ngắn (máy chủ gộp các lần giống nhau theo nó) và chi tiết.
func crashMessage(c appCrash) (string, string) {
	var b strings.Builder
	add := func(k, v string) {
		if v != "" {
			fmt.Fprintf(&b, "%s: %s\n", k, v)
		}
	}
	add("Tệp chạy", anNguoiDung(c.AppPath))
	add("Phiên bản", c.AppVersion)
	if c.Hang {
		add("Lúc", c.At.Local().Format("2006-01-02 15:04:05"))
		b.WriteString("Nguồn: nhật ký Windows, sự kiện 1002 Application Hang (không phản hồi, Windows đã tắt)\n")
		return fmt.Sprintf("%s bị treo, Windows đã tắt", c.App), b.String()
	}
	code := strings.ToUpper(c.Code)
	add("Tệp gây lỗi", anNguoiDung(c.ModulePath))
	add("Phiên bản tệp gây lỗi", c.ModVersion)
	add("Mã lỗi", "0x"+code+ntstatusHint(c.Code))
	add("Vị trí", c.Offset)
	add("Lúc", c.At.Local().Format("2006-01-02 15:04:05"))
	b.WriteString("Nguồn: nhật ký Windows, sự kiện 1000 Application Error\n")
	return fmt.Sprintf("%s bị crash ở %s (mã 0x%s)", c.App, c.Module, code), b.String()
}

// ntstatusNames: các mã sập hay gặp, để người đọc nhật ký không phải tra.
var ntstatusNames = map[uint32]string{
	0xC0000005: "truy cập bộ nhớ sai (access violation)",
	0xC0000409: "chương trình tự dừng khẩn (fail fast / stack buffer overrun)",
	0xC0000374: "hỏng heap",
	0xC00000FD: "tràn stack",
	0xC0000017: "hết bộ nhớ",
	0xC0000135: "thiếu DLL",
	0xC0000142: "DLL không khởi tạo được",
	0xC000001D: "lệnh CPU không hợp lệ",
	0xC0000094: "chia cho 0",
	0xC0000420: "assertion",
	0xE06D7363: "ngoại lệ C++ không ai bắt",
	0x80000003: "breakpoint",
	0xC0000602: "ngoại lệ fail fast",
}

// ntstatusHint: " (truy cập bộ nhớ sai)" cho mã đã biết, rỗng cho mã lạ.
func ntstatusHint(code string) string {
	n, err := strconv.ParseUint(strings.TrimPrefix(strings.ToLower(strings.TrimSpace(code)), "0x"), 16, 32)
	if err != nil {
		return ""
	}
	if s, ok := ntstatusNames[uint32(n)]; ok {
		return " (" + s + ")"
	}
	return ""
}

// exitCodeLaSap: mã thoát dạng NTSTATUS lỗi/cảnh báo (bit cao bật) là tiến trình sập hay bị dừng khẩn, không phải tự
// thoát. 0xC000013A là Ctrl+C / đóng cửa sổ console: người dùng tự tắt.
func exitCodeLaSap(code uint32) bool {
	return code >= 0x80000000 && code != 0xC000013A && code != 0x103 // 0x103 = STILL_ACTIVE
}

// exitMessage dựng dòng báo lỗi cho một ứng dụng tắt với mã sập.
func exitMessage(exe, path string, code uint32, chay time.Duration) (string, string) {
	detail := fmt.Sprintf("Tệp chạy: %s\nMã thoát: 0x%08X%s\nĐã chạy: %s\nNguồn: VNET client theo dõi ứng dụng trên cùng màn hình\n",
		anNguoiDung(path), code, ntstatusHint(fmt.Sprintf("%x", code)), chay.Round(time.Second))
	return fmt.Sprintf("%s tự tắt với mã lỗi 0x%08X", sachTruong(exe), code), detail
}

// crashWatch nhớ những sự kiện đã gửi. Chỉ gửi sự kiện xảy ra từ lúc dịch vụ bật (since): nhật ký trong image có thể còn
// sự kiện cũ từ lúc lưu image, gửi chúng là báo sai về một lần chơi không có thật.
type crashWatch struct {
	since time.Time
	seen  map[uint64]time.Time
}

func newCrashWatch(since time.Time) *crashWatch {
	return &crashWatch{since: since, seen: map[uint64]time.Time{}}
}

// fresh trả các sự kiện cần gửi lần này, theo thứ tự thời gian, và nhớ chúng.
func (w *crashWatch) fresh(cs []appCrash, now time.Time) []appCrash {
	var out []appCrash
	for _, c := range cs {
		if c.RecordID == 0 || c.At.Before(w.since) || laTepHeThong(c.AppPath) || c.App == "" {
			continue
		}
		if _, ok := w.seen[c.RecordID]; ok {
			continue
		}
		w.seen[c.RecordID] = c.At
		out = append(out, c)
	}
	// Truy vấn chỉ lấy 15 phút gần nhất: quên các bản ghi cũ hơn để bảng không lớn mãi.
	for id, at := range w.seen {
		if now.Sub(at) > time.Hour {
			delete(w.seen, id)
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].At.Before(out[j].At) })
	return out
}

const crashPollEvery = time.Minute

// runAppCrashWatcher (dịch vụ nền) đọc nhật ký Windows mỗi phút và gửi các lần sập/treo mới về máy chủ.
func runAppCrashWatcher(ctx context.Context) {
	defer ghiPanic("crash")
	w := newCrashWatch(time.Now().Add(-crashPollEvery))
	t := time.NewTicker(crashPollEvery)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
		out, err := osQueryCrashEvents(ctx)
		if err != nil {
			log.Printf("[crash] không đọc được nhật ký Windows: %v", err)
			continue
		}
		for _, c := range w.fresh(parseCrashEvents(out), time.Now()) {
			msg, detail := crashMessage(c)
			log.Printf("[crash] %s", msg)
			reportError("crash", "game-crash", msg, detail)
		}
	}
}

// procWaiter là handle tới một tiến trình đang theo dõi (Windows: SYNCHRONIZE | PROCESS_QUERY_LIMITED_INFORMATION).
type procWaiter interface {
	// exited: tiến trình đã tắt chưa, và mã thoát của nó.
	exited() (code uint32, done bool)
	close()
}

type watchedProc struct {
	exe, path string
	since     time.Time
	p         procWaiter
}

// exitWatch theo dõi các ứng dụng từng ở trên cùng màn hình cho tới khi chúng tắt. Giữ handle từ lúc thấy ứng dụng: tiến
// trình tắt rồi mà không ai giữ handle thì mã thoát mất theo.
type exitWatch struct {
	self  string // tên tệp chạy của chính VNET, không theo dõi
	procs map[uint32]*watchedProc
}

// exitWatchMax: số tiến trình theo dõi cùng lúc; quá thì bỏ cái thấy sớm nhất (khách chuyển qua lại nhiều ứng dụng).
const exitWatchMax = 32

func newExitWatch(self string) *exitWatch {
	return &exitWatch{self: strings.ToLower(self), procs: map[uint32]*watchedProc{}}
}

// track bắt đầu theo dõi tiến trình pid (ứng dụng đang ở trên cùng) nếu chưa theo dõi.
func (w *exitWatch) track(pid uint32, path string, now time.Time, open func(uint32) (procWaiter, error)) {
	if pid == 0 || path == "" || laTepHeThong(path) {
		return
	}
	if _, ok := w.procs[pid]; ok {
		return
	}
	exe := exeBaseName(path)
	if strings.ToLower(exe) == w.self {
		return
	}
	p, err := open(pid)
	if err != nil {
		return
	}
	if len(w.procs) >= exitWatchMax {
		var oldest uint32
		for id, wp := range w.procs {
			if oldest == 0 || wp.since.Before(w.procs[oldest].since) {
				oldest = id
			}
		}
		w.procs[oldest].p.close()
		delete(w.procs, oldest)
	}
	w.procs[pid] = &watchedProc{exe: exe, path: path, since: now, p: p}
}

// exitReport là một ứng dụng vừa tắt với mã sập.
type exitReport struct {
	msg, detail string
}

// poll trả các ứng dụng vừa tắt với mã sập, và thôi theo dõi mọi ứng dụng đã tắt.
func (w *exitWatch) poll(now time.Time) []exitReport {
	var out []exitReport
	for pid, wp := range w.procs {
		code, done := wp.p.exited()
		if !done {
			continue
		}
		wp.p.close()
		delete(w.procs, pid)
		if !exitCodeLaSap(code) {
			continue
		}
		msg, detail := exitMessage(wp.exe, wp.path, code, now.Sub(wp.since))
		out = append(out, exitReport{msg: msg, detail: detail})
	}
	return out
}

func (w *exitWatch) closeAll() {
	for pid, wp := range w.procs {
		wp.p.close()
		delete(w.procs, pid)
	}
}

const exitPollEvery = 3 * time.Second

// runGameExitWatcher (giao diện, phiên của khách) theo dõi ứng dụng ở trên cùng màn hình và báo khi nó tắt với mã sập.
func runGameExitWatcher(ctx context.Context, self string) {
	defer ghiPanic("crash")
	w := newExitWatch(self)
	defer w.closeAll()
	t := time.NewTicker(exitPollEvery)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
		now := time.Now()
		if pid, path, ok := osForegroundProcess(); ok {
			w.track(pid, path, now, osOpenProcWaiter)
		}
		for _, r := range w.poll(now) {
			log.Printf("[crash] %s", r.msg)
			reportError("crash", "game-exit", r.msg, r.detail)
		}
	}
}
