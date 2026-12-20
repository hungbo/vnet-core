//go:build windows

package main

import (
	"errors"
	"fmt"
	"log"
	"net"
	"strings"
	"unsafe"

	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/registry"
)

const osIsWindows = true

// NRPT: bảng của Windows nói "tên nằm dưới miền này thì hỏi máy chủ DNS kia". Mỗi luật là một khoá con mang tên GUID.
// Cùng cách Tailscale làm DNS riêng cho một miền trên Windows (net/dns/nrpt_windows.go của họ), kể cả trần 50 miền mỗi
// luật. Nằm trong registry của máy đang chạy: máy không ổ cứng khởi động lại là sạch.
const (
	nrptKey = `SYSTEM\CurrentControlSet\Services\Dnscache\Parameters\DnsPolicyConfig`
	// Mọi luật của VNET mang tên bắt đầu như sau; hai số cuối là thứ tự. Nhờ vậy lần chạy sau nhận ra luật lần trước bỏ
	// lại (dịch vụ bị tắt ngang) mà không đụng luật của phần mềm khác.
	nrptTenLuat   = `{76e7a3b2-5c1d-4e0f-9a41-0000000000%02x}`
	nrptTienTo    = `{76e7a3b2-5c1d-4e0f-9a41-`
	nrptMaxMien   = 50
	nrptMaxLuat   = 256
	nrptDungMayDN = 0x8 // ConfigOptions: dùng máy chủ DNS ghi trong luật
)

var procDnsFlushResolverCache = windows.NewLazySystemDLL("dnsapi.dll").NewProc("DnsFlushResolverCache")

// osChanTenCon thay toàn bộ luật NRPT của VNET: tên dưới biChan hỏi bộ trả lời ở 127.0.0.1, tên dưới mo (luật Cho phép
// nằm trong một miền bị chặn) hỏi DNS thật của máy. Luật cụ thể hơn thắng là cách Windows chọn. Cả hai rỗng là gỡ hết.
func osChanTenCon(biChan, mo []string) error {
	// CreateKey chứ không OpenKey: máy chưa có luật NRPT nào thì khoá cha chưa tồn tại.
	if len(biChan) == 0 {
		k, err := registry.OpenKey(registry.LOCAL_MACHINE, nrptKey, registry.READ)
		if errors.Is(err, registry.ErrNotExist) {
			return nil
		}
		if err != nil {
			return err
		}
		k.Close()
	}
	k, _, err := registry.CreateKey(registry.LOCAL_MACHINE, nrptKey, registry.READ|registry.WRITE)
	if err != nil {
		return err
	}
	defer k.Close()
	cu, err := k.ReadSubKeyNames(-1)
	if err != nil {
		return err
	}
	doi := false
	for _, ten := range cu {
		if strings.HasPrefix(strings.ToLower(ten), nrptTienTo) {
			if err := registry.DeleteKey(k, ten); err != nil {
				return err
			}
			doi = true
		}
	}

	so := 0
	ghi := func(mien []string, dns string) error {
		for len(mien) > 0 && so < nrptMaxLuat {
			n := min(len(mien), nrptMaxMien)
			ten := make([]string, n)
			for i, m := range mien[:n] {
				ten[i] = "." + m // dấu chấm đầu: miền này và mọi tên con
			}
			if err := ghiLuatNRPT(k, fmt.Sprintf(nrptTenLuat, so), ten, dns); err != nil {
				return err
			}
			mien = mien[n:]
			so++
			doi = true
		}
		return nil
	}
	if err := ghi(biChan, "127.0.0.1"); err != nil {
		return err
	}
	if len(mo) > 0 {
		if dns := dnsCuaMay(); len(dns) > 0 {
			if err := ghi(mo, strings.Join(dns, ";")); err != nil {
				return err
			}
		} else {
			log.Printf("[chặn web] không đọc được DNS của máy: %d tên được phép vẫn bị chặn theo tên cha", len(mo))
		}
	}
	if doi {
		// Windows còn nhớ địa chỉ thật của trang vừa bị chặn (hoặc 127.0.0.1 của trang vừa gỡ): quên đi.
		if procDnsFlushResolverCache.Find() == nil { // Call tự panic khi không có hàm
			_, _, _ = procDnsFlushResolverCache.Call()
		}
	}
	return nil
}

func ghiLuatNRPT(cha registry.Key, ten string, mien []string, dns string) error {
	k, _, err := registry.CreateKey(cha, ten, registry.SET_VALUE)
	if err != nil {
		return err
	}
	defer k.Close()
	return errors.Join(
		k.SetDWordValue("Version", 1),
		k.SetStringsValue("Name", mien),
		k.SetStringValue("GenericDNSServers", dns),
		k.SetDWordValue("ConfigOptions", nrptDungMayDN),
	)
}

// dnsCuaMay: các máy chủ DNS IPv4 của card mạng đang bật.
func dnsCuaMay() []string {
	size := uint32(16 << 10)
	for range 3 {
		buf := make([]byte, size)
		first := (*windows.IpAdapterAddresses)(unsafe.Pointer(&buf[0]))
		err := windows.GetAdaptersAddresses(windows.AF_INET, windows.GAA_FLAG_SKIP_ANYCAST|windows.GAA_FLAG_SKIP_MULTICAST, 0, first, &size)
		if errors.Is(err, windows.ERROR_BUFFER_OVERFLOW) {
			continue
		}
		if err != nil {
			return nil
		}
		var out []string
		seen := map[string]bool{}
		for a := first; a != nil; a = a.Next {
			if a.OperStatus != windows.IfOperStatusUp {
				continue
			}
			for d := a.FirstDnsServerAddress; d != nil; d = d.Next {
				ip := d.Address.IP()
				if v4 := ip.To4(); v4 != nil && !net.IP(v4).IsLoopback() && !seen[v4.String()] {
					seen[v4.String()] = true
					out = append(out, v4.String())
				}
			}
		}
		return out
	}
	return nil
}

// Chính sách của Chrome và Edge (tài liệu của hai hãng). Không có Cốc Cốc: chưa tìm được tài liệu đường dẫn chính sách của nó.
var khoaChinhSachTrinhDuyet = []string{`SOFTWARE\Policies\Google\Chrome`, `SOFTWARE\Policies\Microsoft\Edge`}

const tenChinhSachDoH = "DnsOverHttpsMode"

// daTatDoH: những khoá chính sách mà tiến trình này đã ghi, để chỉ gỡ đúng thứ mình đặt.
var daTatDoH = map[string]bool{}

// osTatDNSAnToan tắt "DNS an toàn" của Chrome và Edge khi quán có luật chặn. Khách tự chọn nhà cung cấp DNS trong trình
// duyệt thì tên con của trang bị chặn không đi qua DNS của Windows nữa. Quán đã đặt sẵn chính sách này thì giữ nguyên.
func osTatDNSAnToan(tat bool) {
	for _, path := range khoaChinhSachTrinhDuyet {
		if !tat {
			if daTatDoH[path] {
				if k, err := registry.OpenKey(registry.LOCAL_MACHINE, path, registry.SET_VALUE); err == nil {
					_ = k.DeleteValue(tenChinhSachDoH)
					k.Close()
				}
				delete(daTatDoH, path)
			}
			continue
		}
		k, _, err := registry.CreateKey(registry.LOCAL_MACHINE, path, registry.QUERY_VALUE|registry.SET_VALUE)
		if err != nil {
			log.Printf("[chặn web] không đặt được chính sách trình duyệt %s: %v", path, err)
			continue
		}
		if _, _, err := k.GetStringValue(tenChinhSachDoH); errors.Is(err, registry.ErrNotExist) {
			if err := k.SetStringValue(tenChinhSachDoH, "off"); err != nil {
				log.Printf("[chặn web] không đặt được chính sách trình duyệt %s: %v", path, err)
			} else {
				daTatDoH[path] = true
			}
		}
		k.Close()
	}
}
