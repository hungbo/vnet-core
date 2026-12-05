package main

import (
	"errors"
	"strings"
	"testing"
	"time"
)

// Đầu ra thật của `wevtutil qe Application /f:xml` trên Windows 10: <Data> không có tên, nhiều <Event> nối liền.
const wevtSample = `<Event xmlns='http://schemas.microsoft.com/win/2004/08/events/event'><System><Provider Name='Application Error'/><EventID Qualifiers='0'>1000</EventID><Version>0</Version><Level>2</Level><Task>100</Task><Opcode>0</Opcode><Keywords>0x80000000000000</Keywords><TimeCreated SystemTime='2026-12-05T07:20:11.1234567Z'/><EventRecordID>4211</EventRecordID><Correlation/><Execution ProcessID='0' ThreadID='0'/><Channel>Application</Channel><Computer>MAY22</Computer><Security/></System><EventData><Data>fczf.exe</Data><Data>1.0.0.1</Data><Data>6740a1b2</Data><Data>xcorona_x64.xem</Data><Data>3.6.2.1</Data><Data>65f0aa11</Data><Data>c0000005</Data><Data>00000000001a2b3c</Data><Data>1f2c</Data><Data>01db65aa</Data><Data>E:\Games\FIFA Online 4\32837\fczf.exe</Data><Data>E:\Games\FIFA Online 4\32837\xcorona_x64.xem</Data><Data>abc-123</Data><Data></Data><Data></Data></EventData></Event><Event xmlns='http://schemas.microsoft.com/win/2004/08/events/event'><System><Provider Name='Application Hang'/><EventID Qualifiers='0'>1002</EventID><TimeCreated SystemTime='2026-12-05T07:25:00.5Z'/><EventRecordID>4215</EventRecordID></System><EventData><Data>GTA5VN.exe</Data><Data>2.0.0.1</Data><Data>2a10</Data><Data>01db65ab</Data><Data>4294967295</Data><Data>E:\Games\GTA5VN\GTA5VN.exe</Data><Data>r-1</Data></EventData></Event><Event xmlns='http://schemas.microsoft.com/win/2004/08/events/event'><System><Provider Name='MsiInstaller'/><EventID Qualifiers='0'>1000</EventID><TimeCreated SystemTime='2026-12-05T07:26:00Z'/><EventRecordID>4216</EventRecordID></System><EventData><Data>khac</Data></EventData></Event>`

func TestParseCrashEvents(t *testing.T) {
	cs := parseCrashEvents([]byte(wevtSample))
	if len(cs) != 2 {
		t.Fatalf("muốn 2 sự kiện (bỏ MsiInstaller), có %d: %+v", len(cs), cs)
	}
	f := cs[0]
	if f.Hang || f.App != "fczf.exe" || f.Module != "xcorona_x64.xem" || f.Code != "c0000005" || f.RecordID != 4211 ||
		f.AppPath != `E:\Games\FIFA Online 4\32837\fczf.exe` || f.ModVersion != "3.6.2.1" {
		t.Fatalf("sự kiện 1000 đọc sai: %+v", f)
	}
	if f.At.UTC().Format("15:04:05") != "07:20:11" {
		t.Fatalf("giờ sai: %v", f.At)
	}
	h := cs[1]
	if !h.Hang || h.App != "GTA5VN.exe" || h.AppPath != `E:\Games\GTA5VN\GTA5VN.exe` || h.RecordID != 4215 {
		t.Fatalf("sự kiện 1002 đọc sai: %+v", h)
	}
	if parseCrashEvents(nil) != nil || parseCrashEvents([]byte("<khong-phai-xml")) != nil {
		t.Fatal("đầu ra rỗng hay hỏng phải ra rỗng")
	}
}

// Bản Windows mới ghi tên cho từng <Data>: đọc theo tên, không theo vị trí.
func TestParseCrashEvents_NamedData(t *testing.T) {
	x := `<Event><System><Provider Name='Application Error'/><EventID>1000</EventID><TimeCreated SystemTime='2026-12-05T07:20:11Z'/><EventRecordID>9</EventRecordID></System><EventData><Data Name='AppName'>a.exe</Data><Data Name='ExceptionCode'>0xC0000409</Data><Data Name='ModuleName'>b.dll</Data><Data Name='AppPath'>E:\x\a.exe</Data></EventData></Event>`
	cs := parseCrashEvents([]byte(x))
	if len(cs) != 1 || cs[0].App != "a.exe" || cs[0].Module != "b.dll" || cs[0].Code != "c0000409" || cs[0].AppPath != `E:\x\a.exe` {
		t.Fatalf("đọc theo tên sai: %+v", cs)
	}
}

func TestCrashMessage(t *testing.T) {
	cs := parseCrashEvents([]byte(wevtSample))
	msg, detail := crashMessage(cs[0])
	if msg != "fczf.exe bị crash ở xcorona_x64.xem (mã 0xC0000005)" {
		t.Fatalf("tin nhắn: %q", msg)
	}
	for _, want := range []string{`E:\Games\FIFA Online 4\32837\xcorona_x64.xem`, "0xC0000005 (truy cập bộ nhớ sai", "sự kiện 1000"} {
		if !strings.Contains(detail, want) {
			t.Fatalf("chi tiết thiếu %q:\n%s", want, detail)
		}
	}
	msg, detail = crashMessage(cs[1])
	if msg != "GTA5VN.exe bị treo, Windows đã tắt" || !strings.Contains(detail, "1002") {
		t.Fatalf("treo: %q\n%s", msg, detail)
	}
}

func TestCrashWatch_OnlyNewSinceStartAndNotSystem(t *testing.T) {
	start := time.Date(2026, 12, 5, 7, 0, 0, 0, time.UTC)
	w := newCrashWatch(start)
	ev := func(id uint64, at time.Time, path string) appCrash {
		return appCrash{App: exeBaseName(path), AppPath: path, At: at, RecordID: id}
	}
	in := []appCrash{
		ev(3, start.Add(5*time.Minute), `E:\Games\b.exe`),
		ev(1, start.Add(-time.Minute), `E:\Games\a.exe`), // trước lúc dịch vụ bật: sự kiện cũ trong image
		ev(2, start.Add(2*time.Minute), `C:\Windows\explorer.exe`),
		ev(4, start.Add(time.Minute), `E:\Games\c.exe`),
		{App: "d.exe", At: start.Add(time.Minute)}, // không có RecordID
	}
	now := start.Add(10 * time.Minute)
	got := w.fresh(in, now)
	if len(got) != 2 || got[0].RecordID != 4 || got[1].RecordID != 3 {
		t.Fatalf("muốn [4 3] theo thứ tự giờ, có %+v", got)
	}
	if again := w.fresh(in, now.Add(time.Minute)); len(again) != 0 {
		t.Fatalf("lượt sau không gửi lại: %+v", again)
	}
}

func TestLaTepHeThong(t *testing.T) {
	for path, want := range map[string]bool{
		`C:\Windows\explorer.exe`:                   true,
		`c:\WINDOWS\System32\svchost.exe`:           true,
		`E:\Games\Windows Game\a.exe`:               false,
		`C:\Program Files\Google\Chrome\chrome.exe`: false,
		``: false,
	} {
		if laTepHeThong(path) != want {
			t.Errorf("laTepHeThong(%q) != %v", path, want)
		}
	}
}

func TestExitCodeLaSap(t *testing.T) {
	for code, want := range map[uint32]bool{
		0: false, 1: false, 0x103: false, 0xC000013A: false,
		0xC0000005: true, 0xC0000409: true, 0xE06D7363: true, 0x80000003: true,
	} {
		if exitCodeLaSap(code) != want {
			t.Errorf("exitCodeLaSap(0x%X) != %v", code, want)
		}
	}
	if ntstatusHint("c0000409") == "" || ntstatusHint("0x12345678") != "" || ntstatusHint("zz") != "" {
		t.Error("ntstatusHint sai")
	}
}

type fakeProc struct {
	code   uint32
	done   bool
	closed bool
}

func (p *fakeProc) exited() (uint32, bool) { return p.code, p.done }
func (p *fakeProc) close()                 { p.closed = true }

func TestExitWatch(t *testing.T) {
	procs := map[uint32]*fakeProc{}
	open := func(pid uint32) (procWaiter, error) {
		if pid == 99 {
			return nil, errors.New("không mở được (tiến trình được bảo vệ)")
		}
		p := &fakeProc{}
		procs[pid] = p
		return p, nil
	}
	t0 := time.Date(2026, 12, 5, 13, 43, 0, 0, time.Local)
	w := newExitWatch("vnet-client.exe")
	w.track(10, `E:\Games\FIFA Online 4\32837\fczf.exe`, t0, open)
	w.track(10, `E:\Games\FIFA Online 4\32837\fczf.exe`, t0.Add(time.Minute), open) // đã theo dõi: giữ mốc đầu
	w.track(11, `E:\Games\Roblox\RobloxPlayerBeta.exe`, t0, open)
	w.track(12, `C:\Windows\explorer.exe`, t0, open)
	w.track(13, `C:\VNET\VNET-Client.exe`, t0, open)
	w.track(99, `E:\x\anticheat.exe`, t0, open)
	if len(w.procs) != 2 {
		t.Fatalf("chỉ theo dõi fczf và Roblox, có %d", len(w.procs))
	}
	if got := w.poll(t0.Add(time.Minute)); len(got) != 0 {
		t.Fatalf("chưa ai tắt: %+v", got)
	}
	procs[10].code, procs[10].done = 0xC0000005, true // sập
	procs[11].code, procs[11].done = 0, true          // khách tự tắt
	got := w.poll(t0.Add(43 * time.Minute))
	if len(got) != 1 || got[0].msg != "fczf.exe tự tắt với mã lỗi 0xC0000005" {
		t.Fatalf("chỉ báo lần sập: %+v", got)
	}
	if !strings.Contains(got[0].detail, "Đã chạy: 43m0s") || !strings.Contains(got[0].detail, "truy cập bộ nhớ sai") {
		t.Fatalf("chi tiết: %s", got[0].detail)
	}
	if !procs[10].closed || !procs[11].closed || len(w.procs) != 0 {
		t.Fatal("tắt rồi thì đóng handle và thôi theo dõi")
	}
}

func TestExitWatch_CapDropsOldest(t *testing.T) {
	var opened []*fakeProc
	open := func(uint32) (procWaiter, error) {
		p := &fakeProc{}
		opened = append(opened, p)
		return p, nil
	}
	w := newExitWatch("vnet-client.exe")
	t0 := time.Date(2026, 12, 5, 13, 0, 0, 0, time.Local)
	for i := 0; i <= exitWatchMax; i++ {
		w.track(uint32(i+1), `E:\x\a.exe`, t0.Add(time.Duration(i)*time.Second), open)
	}
	if len(w.procs) != exitWatchMax || !opened[0].closed || opened[1].closed {
		t.Fatalf("quá %d thì bỏ cái cũ nhất: %d đang theo dõi", exitWatchMax, len(w.procs))
	}
	w.closeAll()
	if len(w.procs) != 0 || !opened[exitWatchMax].closed {
		t.Fatal("closeAll đóng hết")
	}
}

// Sự kiện thật còn trong image máy trạm (đọc trên MAY06 05/12/2026): từ lúc làm image trên MAY12 tháng 6, của tệp trong
// thư mục Windows. Đọc đúng, và không bao giờ được gửi.
func TestCrashWatch_ImageLeftover(t *testing.T) {
	x := `<Event xmlns='http://schemas.microsoft.com/win/2004/08/events/event'><System><Provider Name='Application Error'/><EventID Qualifiers='0'>1000</EventID><Version>0</Version><Level>2</Level><Task>100</Task><Opcode>0</Opcode><Keywords>0x80000000000000</Keywords><TimeCreated SystemTime='2026-06-18T23:24:45.7992326Z'/><EventRecordID>1290</EventRecordID><Correlation/><Execution ProcessID='0' ThreadID='0'/><Channel>Application</Channel><Computer>MAY12</Computer><Security/></System><EventData><Data>rundll32.exe_shell32.dll</Data><Data>10.0.19041.5794</Data><Data>35bf59d8</Data><Data>prochook.dll</Data><Data>1.0.0.1</Data><Data>5559b8cd</Data><Data>c0000005</Data><Data>00000000000030ab0</Data><Data>1894</Data><Data>01dcff79a6239a38</Data><Data>C:\windows\System32\rundll32.exe</Data><Data>C:\Program Files (x86)\GBillingClient\x64\prochook.dll</Data><Data>31734cd0-998a-456c-8f24-b42a3181718d</Data><Data></Data><Data></Data></EventData></Event>`
	cs := parseCrashEvents([]byte(x))
	if len(cs) != 1 || cs[0].Module != "prochook.dll" || cs[0].Code != "c0000005" || cs[0].RecordID != 1290 {
		t.Fatalf("đọc sai: %+v", cs)
	}
	w := newCrashWatch(time.Date(2026, 12, 5, 18, 20, 0, 0, time.Local))
	if got := w.fresh(cs, time.Date(2026, 12, 5, 18, 30, 0, 0, time.Local)); len(got) != 0 {
		t.Fatalf("sự kiện cũ trong image không được gửi: %+v", got)
	}
}

// Trường đọc từ máy khách không tin được: không chèn được dòng báo giả, không dài vô hạn, không lộ tên tài khoản Windows.
func TestCrashFieldsSanitized(t *testing.T) {
	x := `<Event><System><Provider Name='Application Error'/><EventID>1000</EventID><TimeCreated SystemTime='2026-12-05T07:20:11Z'/><EventRecordID>9</EventRecordID></System><EventData><Data Name='AppName'>a.exe&#10;Nguồn: giả</Data><Data Name='ModuleName'>` + strings.Repeat("m", 500) + `</Data><Data Name='AppPath'>C:\Users\nguyenvana\AppData\Local\Game\a.exe</Data><Data Name='ModulePath'>C:\Users\nguyenvana</Data></EventData></Event>`
	cs := parseCrashEvents([]byte(x))
	if len(cs) != 1 || strings.ContainsAny(cs[0].App, "\n\r") || len([]rune(cs[0].Module)) != truongToiDa {
		t.Fatalf("chưa làm sạch: %+v", cs)
	}
	msg, detail := crashMessage(cs[0])
	if strings.Contains(msg, "\n") || strings.Contains(detail, "nguyenvana") || !strings.Contains(detail, `C:\Users\…\AppData\Local\Game\a.exe`) {
		t.Fatalf("tin nhắn/chi tiết:\n%q\n%s", msg, detail)
	}
	if !strings.Contains(detail, `C:\Users\…`) {
		t.Fatalf("đường dẫn chỉ có thư mục hồ sơ: %s", detail)
	}
	_, d := exitMessage("a.exe", `C:\Users\khach\Desktop\b.exe`, 0xC0000005, time.Minute)
	if strings.Contains(d, "khach") {
		t.Fatalf("lộ tên tài khoản: %s", d)
	}
	if !laTepHeThong(`\\?\C:\Windows\System32\svchost.exe`) {
		t.Fatal(`tiền tố \\?\ vẫn là thư mục Windows`)
	}
}

// Ký tự Unicode đổi độ dài khi chuyển chữ thường (İ) đứng trước không làm lệch chỗ cắt; ngắt dòng Unicode và C1 bị bỏ.
func TestAnNguoiDung_UnicodeAndSeparators(t *testing.T) {
	for in, want := range map[string]string{
		`İİİİ\C:\Users\khach\b.exe`:    `İİİİ\C:\Users\…\b.exe`,
		`c:/USERS/khach/Desktop/a.exe`: `c:\USERS\…\Desktop\a.exe`,
		`C:\Users\khach`:               `C:\Users\…`,
		`E:\Games\a.exe`:               `E:\Games\a.exe`,
		`C:\Users\`:                    `C:\Users\…`,
	} {
		if got := anNguoiDung(in); got != want {
			t.Errorf("anNguoiDung(%q) = %q, muốn %q", in, got, want)
		}
	}
	if got := sachTruong("a\u2028b\u2029c\u0085d\u009be"); strings.ContainsAny(got, "\u2028\u2029\u0085\u009b") {
		t.Fatalf("còn ký tự ngắt dòng: %q", got)
	}
}
