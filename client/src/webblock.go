package main

import (
	"context"
	"crypto/tls"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

// Chặn website ở máy trạm.
//
// Cách chặn: đưa tên miền về 127.0.0.1, rồi tự dựng một máy chủ HTTP nhỏ ngay tại
// 127.0.0.1:80. Đưa về bằng hai lớp:
//
//   - Tệp hosts: tên gốc và www. Trình duyệt nhân Chromium luôn tra tệp này trước,
//     kể cả khi khách bật DNS an toàn. Nhưng hosts không có ký tự đại diện, nên
//     m.facebook.com lọt qua luật facebook.com.
//   - NRPT (bảng chính sách phân giải tên của Windows): mọi tên con của tên bị chặn
//     hỏi bộ trả lời DNS nhỏ của chính máy trạm (webdns.go) thay vì DNS của quán.
//
// Dựng máy chủ đó không phải để cho vui: chỉ ghi hosts thì trình duyệt báo "không
// kết nối được" — khách không hiểu vì sao, và quầy KHÔNG BIẾT đã có ai thử vào.
// Có máy chủ nội bộ thì khách thấy trang giải thích, còn quầy nhận được báo cáo
// vi phạm kèm tên miền.
//
// Trang HTTPS: cổng 443 cũng có người nghe, đọc tên miền trong lời chào TLS để báo về
// quầy rồi đóng kết nối. Khách thấy lỗi kết nối của trình duyệt chứ không thấy trang
// giải thích: muốn hiện trang thì phải cài chứng chỉ giả, và việc đó cố ý không làm.
//
// Vẫn lọt: VPN, proxy và gõ thẳng địa chỉ IP. Chặn những thứ đó là việc của router.

const (
	hostsMarkerBegin = "# === VNET BLOCK BEGIN — do not edit inside this block ==="
	hostsMarkerEnd   = "# === VNET BLOCK END ==="
)

// baoLaiSau: một tên miền bị chặn chỉ báo về quầy một lần trong chừng này. Một trang có nút
// chia sẻ của trang bị chặn là trình duyệt gọi nó vài chục lần mỗi phút.
const baoLaiSau = 5 * time.Minute

type blocklistPayload struct {
	Domains []string `json:"domains"`
	// Tên miền có luật Cho phép: mở lại một tên con của tên bị chặn.
	Allowed []string `json:"allowed"`
}

type webBlocker struct {
	cfg *Config

	mu      sync.RWMutex
	blocked map[string]bool
	allowed map[string]bool
	daBao   map[string]time.Time // lần báo về quầy gần nhất của từng tên miền

	// daAp là danh sách đã áp trọn vẹn; nil khi chưa áp lần nào, hoặc lần gần nhất hỏng.
	daAp   *blocklistPayload
	moCong sync.Once   // mở cổng 443 và 53 khi lần đầu có tên miền bị chặn
	dnsOK  atomic.Bool // bộ trả lời DNS đang chạy
}

func newWebBlocker(cfg *Config) *webBlocker {
	return &webBlocker{cfg: cfg, blocked: map[string]bool{}, allowed: map[string]bool{}, daBao: map[string]time.Time{}}
}

// biChan: host là tên bị chặn hoặc tên con của nó. Luật cụ thể hơn thắng, bằng nhau thì Cho
// phép thắng (cùng cách trang quản trị hiện, tinhTrangThaiChan ở máy chủ).
func (w *webBlocker) biChan(host string) bool {
	w.mu.RLock()
	defer w.mu.RUnlock()
	name := strings.TrimSuffix(strings.ToLower(host), ".")
	for name != "" {
		if w.allowed[name] {
			return false
		}
		if w.blocked[name] {
			return true
		}
		_, name, _ = strings.Cut(name, ".")
	}
	return false
}

// run kéo danh sách chặn theo chu kỳ và áp vào tệp hosts.
func (w *webBlocker) run(ctx context.Context) {
	go w.serveBlockPage(ctx)

	ticker := time.NewTicker(w.cfg.BlocklistInterval)
	defer ticker.Stop()

	w.sync(ctx)
	for {
		select {
		case <-ctx.Done():
			// Gỡ danh sách khi thoát: để lại hosts đã sửa nghĩa là máy vẫn bị
			// chặn sau khi phần mềm đã tắt.
			if err := writeHostsBlock(nil); err != nil {
				log.Printf("[chặn web] không dọn được tệp hosts: %v", err)
			}
			if err := osChanTenCon(nil, nil); err != nil {
				log.Printf("[chặn web] không dọn được luật NRPT: %v", err)
			}
			osTatDNSAnToan(false)
			return
		case <-ticker.C:
			w.sync(ctx)
		}
	}
}

func (w *webBlocker) sync(ctx context.Context) {
	url := fmt.Sprintf("%s/api/machines/by-code/%s/blocklist",
		w.cfg.ServerURL, w.cfg.MachineCode)
	req, err := http.NewRequest(http.MethodGet, url, nil)
	if err != nil {
		return
	}

	resp, err := httpClient.Do(req)
	if err != nil {
		log.Printf("[chặn web] không lấy được danh sách: %v", err)
		return
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		io.Copy(io.Discard, resp.Body)
		log.Printf("[chặn web] máy chủ trả %d", resp.StatusCode)
		return
	}

	var envelope struct {
		Data blocklistPayload `json:"data"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&envelope); err != nil {
		log.Printf("[chặn web] danh sách không đọc được: %v", err)
		return
	}

	w.apply(ctx, envelope.Data)
}

// apply đưa danh sách mới vào dùng. Chỉ ghi lại hosts và registry khi danh sách đổi: ghi mỗi
// chu kỳ là ghi đĩa vô ích và dễ đụng độ với phần mềm khác cũng sửa hai chỗ này. Ghi hỏng (tệp
// đang bị phần mềm diệt virus giữ) thì chu kỳ sau làm lại.
func (w *webBlocker) apply(ctx context.Context, ds blocklistPayload) {
	if w.daAp != nil && slices.Equal(w.daAp.Domains, ds.Domains) && slices.Equal(w.daAp.Allowed, ds.Allowed) {
		return
	}
	blocked, allowed := map[string]bool{}, map[string]bool{}
	for _, d := range ds.Domains {
		blocked[d] = true
	}
	for _, d := range ds.Allowed {
		allowed[d] = true
	}
	w.mu.Lock()
	w.blocked, w.allowed = blocked, allowed
	w.mu.Unlock()

	w.daAp = nil
	if len(ds.Domains) > 0 {
		w.moCong.Do(func() {
			w.dnsOK.Store(w.serveDNS(ctx, "127.0.0.1:53"))
			w.serveTLS(ctx, "127.0.0.1:443")
		})
	}
	if err := writeHostsBlock(ds.Domains); err != nil {
		log.Printf("[chặn web] không ghi được tệp hosts: %v", err)
		return
	}
	// Không có ai trả lời ở cổng 53 thì thôi phần tên con, đừng trỏ Windows vào chỗ trống.
	var tenCon, mo []string
	if w.dnsOK.Load() {
		tenCon = ds.Domains
		for _, d := range ds.Allowed {
			// Chỉ tên nằm dưới một tên bị chặn mới cần luật riêng để thoát ra.
			if _, cha, ok := strings.Cut(d, "."); ok && w.biChan(cha) {
				mo = append(mo, d)
			}
		}
	}
	if err := osChanTenCon(tenCon, mo); err != nil {
		log.Printf("[chặn web] không đặt được luật NRPT, tên con sẽ không bị chặn: %v", err)
		return
	}
	osTatDNSAnToan(len(ds.Domains) > 0)
	w.daAp = &ds
	log.Printf("[chặn web] đã áp %d tên miền, cho phép %d", len(ds.Domains), len(ds.Allowed))
}

// serveTLS nghe cổng HTTPS để biết khách vừa mở trang bị chặn nào. Cổng bận thì chặn vẫn có
// tác dụng, chỉ mất phần báo về quầy.
func (w *webBlocker) serveTLS(ctx context.Context, addr string) net.Listener {
	ln, err := net.Listen("tcp4", addr)
	if err != nil {
		log.Printf("[chặn web] không mở được cổng HTTPS %s: %v", addr, err)
		return nil
	}
	go func() {
		<-ctx.Done()
		ln.Close()
	}()
	go func() {
		defer ghiPanic("chặn web")
		for {
			c, err := ln.Accept()
			if errors.Is(err, net.ErrClosed) {
				return
			}
			if err != nil {
				time.Sleep(100 * time.Millisecond)
				continue
			}
			go w.docTenTLS(c)
		}
	}()
	return ln
}

var errTrangBiChan = errors.New("trang bị chặn")

// docTenTLS đọc tên miền (SNI) trong lời chào TLS, vốn gửi không mã hoá, rồi từ chối bắt tay.
func (w *webBlocker) docTenTLS(c net.Conn) {
	defer c.Close()
	_ = c.SetDeadline(time.Now().Add(5 * time.Second))
	_ = tls.Server(c, &tls.Config{
		GetConfigForClient: func(h *tls.ClientHelloInfo) (*tls.Config, error) {
			w.baoNeuChan(h.ServerName)
			return nil, errTrangBiChan
		},
	}).Handshake()
}

// serveBlockPage phục vụ trang giải thích tại 127.0.0.1:80 và báo vi phạm về
// quầy.
func (w *webBlocker) serveBlockPage(ctx context.Context) {
	mux := http.NewServeMux()
	mux.HandleFunc("/", func(rw http.ResponseWriter, r *http.Request) {
		host := strings.ToLower(r.Host)
		if i := strings.Index(host, ":"); i >= 0 {
			host = host[:i]
		}

		w.baoNeuChan(host)

		rw.Header().Set("Content-Type", "text/html; charset=utf-8")
		rw.WriteHeader(http.StatusForbidden)
		fmt.Fprintf(rw, blockPageHTML, host)
	})

	srv := &http.Server{
		Addr:              "127.0.0.1:80",
		Handler:           mux,
		ReadHeaderTimeout: 5 * time.Second,
	}
	go func() {
		<-ctx.Done()
		shutdownCtx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		defer cancel()
		srv.Shutdown(shutdownCtx)
	}()

	if err := srv.ListenAndServe(); err != nil && err != http.ErrServerClosed {
		// Cổng 80 bận là chuyện có thể xảy ra; chặn vẫn hoạt động, chỉ mất
		// trang giải thích và báo cáo vi phạm.
		log.Printf("[chặn web] không mở được trang thông báo tại :80: %v", err)
	}
}

// baoNeuChan báo về quầy nếu host đang bị chặn và chưa báo trong baoLaiSau.
func (w *webBlocker) baoNeuChan(host string) {
	host = strings.TrimPrefix(strings.TrimSuffix(strings.ToLower(host), "."), "www.")
	if !w.biChan(host) {
		return
	}
	now := time.Now()
	w.mu.Lock()
	if now.Sub(w.daBao[host]) < baoLaiSau {
		w.mu.Unlock()
		return
	}
	for d, t := range w.daBao { // tên con có thể là chuỗi bất kỳ: bỏ mục cũ để bảng không lớn mãi
		if now.Sub(t) >= baoLaiSau {
			delete(w.daBao, d)
		}
	}
	w.daBao[host] = now
	w.mu.Unlock()
	go w.reportViolation(host)
}

// reportViolation chỉ gửi tên miền, không gửi địa chỉ đầy đủ: đường dẫn và từ khoá tìm kiếm là
// chuyện riêng của khách.
func (w *webBlocker) reportViolation(domain string) {
	body, _ := json.Marshal(map[string]string{"domain": domain})
	endpoint := fmt.Sprintf("%s/api/machines/by-code/%s/blocklist/violations",
		w.cfg.ServerURL, w.cfg.MachineCode)
	req, err := http.NewRequest(http.MethodPost, endpoint, strings.NewReader(string(body)))
	if err != nil {
		return
	}
	req.Header.Set("Content-Type", "application/json")
	resp, err := httpClient.Do(req)
	if err != nil {
		return
	}
	io.Copy(io.Discard, resp.Body)
	resp.Body.Close()
}

// writeHostsBlock thay phần của VNET trong tệp hosts, giữ nguyên phần còn lại.
//
// Ghi qua tệp tạm rồi đổi tên: mất điện giữa chừng khi ghi đè trực tiếp sẽ để
// lại tệp hosts cụt, và máy mất luôn khả năng phân giải tên miền.
func writeHostsBlock(domains []string) error {
	path := hostsPath()
	raw, err := os.ReadFile(path)
	if err != nil {
		return err
	}

	kept := stripHostsBlock(string(raw))

	var b strings.Builder
	b.WriteString(kept)
	if !strings.HasSuffix(kept, "\n") && kept != "" {
		b.WriteString("\n")
	}
	if len(domains) > 0 {
		sorted := append([]string(nil), domains...)
		sort.Strings(sorted)
		b.WriteString(hostsMarkerBegin)
		b.WriteString("\n")
		for _, d := range sorted {
			fmt.Fprintf(&b, "127.0.0.1\t%s\n127.0.0.1\twww.%s\n", d, d)
		}
		b.WriteString(hostsMarkerEnd)
		b.WriteString("\n")
	}

	if b.String() == string(raw) {
		return nil
	}
	tmp := filepath.Join(filepath.Dir(path), ".vnet-hosts.tmp")
	if err := os.WriteFile(tmp, []byte(b.String()), 0o644); err != nil {
		return err
	}
	return os.Rename(tmp, path)
}

// stripHostsBlock gỡ đúng phần giữa hai mốc, giữ nguyên mọi dòng khác. Người
// dùng hoặc phần mềm khác có thể có mục riêng trong tệp này.
func stripHostsBlock(content string) string {
	begin := strings.Index(content, hostsMarkerBegin)
	if begin < 0 {
		return content
	}
	end := strings.Index(content[begin:], hostsMarkerEnd)
	if end < 0 {
		// Mốc mở mà không có mốc đóng: cắt từ mốc mở tới hết, còn hơn để lại
		// một khối dở dang rồi nối thêm khối mới vào sau.
		return strings.TrimRight(content[:begin], "\n")
	}
	after := begin + end + len(hostsMarkerEnd)
	rest := strings.TrimPrefix(content[after:], "\n")
	return strings.TrimRight(content[:begin], "\n") + "\n" + rest
}

func hostsPath() string {
	if p := os.Getenv("VNET_HOSTS_FILE"); p != "" {
		return p
	}
	if isWindows() {
		root := os.Getenv("SystemRoot")
		if root == "" {
			root = `C:\Windows`
		}
		return filepath.Join(root, "System32", "drivers", "etc", "hosts")
	}
	return "/etc/hosts"
}

var blockPageHTML = `<!doctype html>
<html lang="vi"><head><meta charset="utf-8">
<title>Trang bị chặn</title>
<style>
body{margin:0;height:100vh;display:flex;align-items:center;justify-content:center;
font-family:system-ui,-apple-system,"Segoe UI",sans-serif;background:#0f1021;color:#e8e9f3}
.box{text-align:center;padding:48px;max-width:520px}
h1{font-size:28px;margin:0 0 12px}
p{color:#a5a8c4;line-height:1.6;margin:0}
code{background:#1c1e3a;padding:2px 8px;border-radius:4px;color:#e8e9f3}
</style></head>
<body><div class="box">
<div style="font-size:64px;line-height:1;margin-bottom:20px">🚫</div>
<h1>Trang này bị chặn</h1>
<p><code>%s</code> nằm trong danh sách chặn của quán.<br>Liên hệ quầy nếu bạn cần truy cập.</p>
</div></body></html>`

// isWindows tách riêng để phần còn lại của tệp kiểm được trên máy phát triển.
func isWindows() bool { return osIsWindows }
