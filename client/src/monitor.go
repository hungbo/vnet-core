package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/shirou/gopsutil/v3/process"
)

// procInfo là một dòng bảng tiến trình đã GỘP theo tên. Trình duyệt đẻ ra hàng
// chục tiến trình con cùng tên; liệt kê thô thì bảng dài vô dụng và không nói
// được "Chrome đang ăn bao nhiêu RAM".
type procInfo struct {
	Name  string `json:"name"`
	Count int    `json:"count"`
	RAMMB int64  `json:"ram_mb"`
}

// camTat là những tiến trình KHÔNG được phép tắt từ xa.
//
// Hai nhóm: lõi Windows (tắt là máy sập xanh) và chính máy trạm VNET (tắt lớp
// khoá là khách dùng máy chùa). superviseUI có bật lại giao diện nếu nó chết,
// nhưng chặn ở đây tránh cả cú nhấp nháy lẫn việc một nhân viên nghịch dại.
var camTat = map[string]bool{
	"csrss":       true,
	"winlogon":    true,
	"wininit":     true,
	"services":    true,
	"lsass":       true,
	"smss":        true,
	"svchost":     true,
	"system":      true,
	"vnet-client": true,
}

func chuanTenTienTrinh(name string) string {
	return strings.ToLower(strings.TrimSuffix(name, ".exe"))
}

// khongDuocTat: tên cấm tắt từ xa (camTat) hoặc là phần của Windows và khung desktop mà Alt+K cũng không đóng
// (protectedApps). Tắt explorer từ xa là khách mất thanh tác vụ chứ không phải "đóng ứng dụng".
func khongDuocTat(name string) bool {
	k := chuanTenTienTrinh(name)
	return k == "" || camTat[k] || protectedApps[k]
}

// likeUngDungDangMo là bảng "Xem ứng dụng" của trang quản trị: chỉ những ứng dụng khách mở thêm (game, Chrome, Zalo...),
// tức tiến trình có cửa sổ đang hiện trên màn hình, trừ Windows, khung desktop và chính máy trạm VNET. Liệt kê mọi tiến
// trình thì cả trăm dòng dịch vụ nền che mất thứ nhân viên cần tìm.
func likeUngDungDangMo() []procInfo {
	exe, _ := os.Executable()
	apps := chonDeDong(osListOpenApps(), nil, uint32(os.Getpid()), filepath.Base(exe))
	return locUngDung(apps, likeTienTrinh())
}

// locUngDung giữ trong bảng tiến trình đã gộp (all) những tên có cửa sổ (apps). Số và RAM vẫn tính trên mọi tiến trình
// cùng tên, để thấy được "Chrome đang ăn bao nhiêu RAM" chứ không chỉ tiến trình giữ cửa sổ.
func locUngDung(apps []openApp, all []procInfo) []procInfo {
	coCuaSo := map[string]bool{}
	for _, a := range apps {
		coCuaSo[chuanTenTienTrinh(a.Name)] = true
	}
	out := []procInfo{}
	for _, p := range all {
		if coCuaSo[chuanTenTienTrinh(p.Name)] {
			out = append(out, p)
		}
	}
	return out
}

// likeTienTrinh gộp mọi tiến trình theo tên, kèm tổng RAM.
func likeTienTrinh() []procInfo {
	procs, err := process.Processes()
	if err != nil {
		return nil
	}
	gop := map[string]*procInfo{}
	for _, p := range procs {
		name, err := p.Name()
		if err != nil || name == "" {
			continue
		}
		key := chuanTenTienTrinh(name)
		g := gop[key]
		if g == nil {
			g = &procInfo{Name: name}
			gop[key] = g
		}
		g.Count++
		if mem, err := p.MemoryInfo(); err == nil && mem != nil {
			g.RAMMB += int64(mem.RSS) / (1024 * 1024)
		}
	}

	out := make([]procInfo, 0, len(gop))
	for _, g := range gop {
		out = append(out, *g)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].RAMMB > out[j].RAMMB })
	return out
}

// tatTienTrinh tắt mọi tiến trình khớp tên mà tiến trình gọi có quyền tắt, trả số
// tắt được. chiTatNeu (nil = tất cả) lọc thêm theo PID. Bỏ qua danh sách cấm —
// trả -1 để người gọi biết đây là yêu cầu bị từ chối chứ không phải "không tìm
// thấy tiến trình nào".
func tatTienTrinh(name string, chiTatNeu func(pid uint32) bool) int {
	if khongDuocTat(name) {
		return -1
	}
	procs, err := process.Processes()
	if err != nil {
		return 0
	}
	killed := 0
	for _, p := range procs {
		pname, err := p.Name()
		if err != nil {
			continue
		}
		if chuanTenTienTrinh(pname) != chuanTenTienTrinh(name) {
			continue
		}
		if chiTatNeu != nil && !chiTatNeu(uint32(p.Pid)) {
			continue
		}
		if p.Kill() == nil {
			killed++
		}
	}
	return killed
}

// demTienTrinh đếm tiến trình đang chạy cùng tên.
func demTienTrinh(name string) int {
	procs, err := process.Processes()
	if err != nil {
		return 0
	}
	n := 0
	for _, p := range procs {
		if pname, err := p.Name(); err == nil && chuanTenTienTrinh(pname) == chuanTenTienTrinh(name) {
			n++
		}
	}
	return n
}

// tatVaCho là phần lệnh "Tắt" ở giao diện: tắt những gì giao diện tắt được, rồi chờ tới hết `cho` cho tới khi không
// còn tiến trình nào cùng tên. Giao diện chạy với quyền của khách nên không tắt được game chạy quyền quản trị; dịch vụ
// nền (SYSTEM) nhận cùng lệnh và tắt nốt (service.go). Chờ để danh sách gửi về trang quản trị đã vắng ứng dụng vừa tắt.
// Trả số tiến trình đã biến mất, -1 nếu tên bị cấm tắt.
func tatVaCho(name string, cho time.Duration) int {
	if khongDuocTat(name) {
		return -1
	}
	truoc := demTienTrinh(name)
	tatTienTrinh(name, nil)
	con := demTienTrinh(name)
	for han := time.Now().Add(cho); con > 0 && time.Now().Before(han); con = demTienTrinh(name) {
		time.Sleep(250 * time.Millisecond)
	}
	if con >= truoc {
		return 0
	}
	return truoc - con
}

// baoCaoLen POST một payload JSON lên route by-code, xác thực bằng khoá máy —
// cùng đường mà heartbeat đang đi. path ví dụ "screenshot" hoặc "processes".
func baoCaoLen(cfg *Config, path string, body interface{}) error {
	data, err := json.Marshal(body)
	if err != nil {
		return err
	}
	url := fmt.Sprintf("%s/api/machines/by-code/%s/%s", cfg.ServerURL, cfg.MachineCode, path)
	req, err := http.NewRequest(http.MethodPost, url, bytes.NewReader(data))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")
	resp, err := httpClient.Do(req)
	if err != nil {
		return err
	}
	resp.Body.Close()
	if resp.StatusCode >= 400 {
		return fmt.Errorf("máy chủ trả %d", resp.StatusCode)
	}
	return nil
}
