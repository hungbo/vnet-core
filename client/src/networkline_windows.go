//go:build windows

package main

import (
	"fmt"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"unsafe"

	"golang.org/x/sys/windows"
)

func osCoDoiGateway() bool { return true }

// osDoiGateway đổi default gateway của card mạng cùng mạng với gw. Chỉ dịch vụ nền (SYSTEM) gọi: sửa bảng định tuyến
// cần quyền quản trị.
//
// Dùng route.exe: chỉ đổi bảng định tuyến đang chạy, không ghi vào cấu hình card mạng, nên khởi động lại máy là về
// gateway của image. Kết quả không tin theo mã thoát của route.exe mà đọc lại bảng định tuyến.
func osDoiGateway(gw string) error {
	ip := net.ParseIP(gw).To4()
	if ip == nil {
		return fmt.Errorf("%q không phải địa chỉ IPv4", gw)
	}
	idx, err := cardCungMang(ip)
	if err != nil {
		return err
	}
	hienTai, coRoute := gatewayCuaCard(idx)
	if coRoute && hienTai == gw {
		return nil
	}
	lenh := "change"
	if !coRoute {
		lenh = "add"
	}
	route := filepath.Join(os.Getenv("SystemRoot"), "System32", "route.exe")
	cmd := exec.Command(route, lenh, "0.0.0.0", "mask", "0.0.0.0", gw, "if", strconv.Itoa(idx))
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true}
	out, runErr := cmd.CombinedOutput()
	if sau, _ := gatewayCuaCard(idx); sau != gw {
		return fmt.Errorf("route %s không đổi được gateway sang %s (đang là %q): %v %s",
			lenh, gw, sau, runErr, strings.TrimSpace(string(out)))
	}
	return nil
}

// cardCungMang: chỉ số (IfIndex) của card mạng đang bật có địa chỉ IPv4 cùng mạng với gw.
func cardCungMang(gw net.IP) (int, error) {
	ifs, err := net.Interfaces()
	if err != nil {
		return 0, err
	}
	for _, it := range ifs {
		if it.Flags&net.FlagUp == 0 || it.Flags&net.FlagLoopback != 0 {
			continue
		}
		addrs, err := it.Addrs()
		if err != nil {
			continue
		}
		for _, a := range addrs {
			n, ok := a.(*net.IPNet)
			if ok && n.IP.To4() != nil && n.Contains(gw) && !n.IP.Equal(gw) {
				return it.Index, nil
			}
		}
	}
	return 0, fmt.Errorf("gateway %s không cùng mạng với card mạng nào của máy", gw)
}

// defaultRoutes: các default route IPv4 (0.0.0.0/0) đang có, kèm card và metric.
func defaultRoutes() []windows.MibIpForwardRow2 {
	var table *windows.MibIpForwardTable2
	if err := windows.GetIpForwardTable2(windows.AF_INET, &table); err != nil || table == nil {
		return nil
	}
	defer windows.FreeMibTable(unsafe.Pointer(table))
	var out []windows.MibIpForwardRow2
	for _, r := range table.Rows() {
		dst := (*windows.RawSockaddrInet4)(unsafe.Pointer(&r.DestinationPrefix.Prefix))
		if r.DestinationPrefix.PrefixLength == 0 && dst.Family == windows.AF_INET && dst.Addr == [4]byte{} {
			out = append(out, r)
		}
	}
	return out
}

func nextHop(r *windows.MibIpForwardRow2) string {
	a := (*windows.RawSockaddrInet4)(unsafe.Pointer(&r.NextHop)).Addr
	return net.IP(a[:]).String()
}

// gatewayCuaCard: gateway của default route trên card idx, và card đó có default route không.
func gatewayCuaCard(idx int) (string, bool) {
	for _, r := range defaultRoutes() {
		if int(r.InterfaceIndex) == idx {
			return nextHop(&r), true
		}
	}
	return "", false
}

// osGatewayHienTai: gateway của default route có metric thấp nhất, tức đường máy đang ra Internet. Đọc được với quyền
// của khách, nên giao diện tự đọc chứ không hỏi dịch vụ nền.
func osGatewayHienTai() string {
	routes := defaultRoutes()
	best := -1
	for i := range routes {
		if best < 0 || routes[i].Metric < routes[best].Metric {
			best = i
		}
	}
	if best < 0 {
		return ""
	}
	return nextHop(&routes[best])
}
