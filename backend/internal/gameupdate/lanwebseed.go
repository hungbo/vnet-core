package gameupdate

import (
	"context"
	"net"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/anacrolix/torrent/metainfo"
)

// Webseed nằm trong LAN của quán (master cùng mạng, ví dụ http://192.168.1.26:19980/seed/<token>/) được gắn ngay từ
// đầu, không chờ WebseedDelay. WebRTC từ master chỉ chạy 4–6 MB/s còn webseed trong LAN khoảng 50 MB/s, mà P2P chậm
// nhưng chưa đứng thì luật "WebseedDelay không có piece mới" không bao giờ gắn webseed: Riot Games v11 ở quán Mia
// Gaming ngày 18/11/2026 mất 2 giờ 18 phút. Webseed LAN không tốn băng thông Internet của master, nên không có lý do
// để P2P đi trước. Giới hạn tốc độ tải của quán vẫn áp lên webseed (thư viện dùng chung DownloadRateLimiter).
//
// Chỉ địa chỉ IP nội bộ (RFC 1918, IPv6 ULA) mới là LAN; webseed theo tên miền hay IP công khai vẫn là đường dự phòng
// như cũ. Webseed còn phải trả đúng cỡ một tệp của chính bản này trong lanProbeTimeout: quán khác cũng dùng dải
// 192.168.1.x thì máy .26 của họ không phải master.

const lanProbeTimeout = 3 * time.Second

// isPrivateWebseed là biến để bài kiểm coi máy httptest (127.0.0.1) như máy trong LAN.
var isPrivateWebseed = func(raw string) bool {
	u, err := url.Parse(raw)
	if err != nil {
		return false
	}
	ip := net.ParseIP(u.Hostname())
	return ip != nil && ip.IsPrivate()
}

// lanWebseedHost trả tên máy:cổng của webseed LAN đầu tiên phục vụ được bản này, "" nếu không có. Không trả cả URL:
// đường dẫn webseed mang token.
func lanWebseedHost(ctx context.Context, webseeds []string, info *metainfo.Info) string {
	for _, w := range webseeds {
		if !isPrivateWebseed(w) || !probeWebseed(ctx, w, info) {
			continue
		}
		if u, err := url.Parse(w); err == nil {
			return u.Host
		}
	}
	return ""
}

// probeWebseed xin byte đầu của tệp khác rỗng đầu tiên, theo đúng URL thư viện sẽ gọi (BEP19: base + tên + "/" +
// đường dẫn tệp, từng phần qua PathEscape), và chỉ nhận khi máy kia báo đúng cỡ tệp.
func probeWebseed(ctx context.Context, base string, info *metainfo.Info) bool {
	if !strings.HasSuffix(base, "/") {
		return false
	}
	var file *metainfo.FileInfo
	files := info.UpvertedFiles()
	for i := range files {
		if files[i].Length > 0 {
			file = &files[i]
			break
		}
	}
	if file == nil {
		return false
	}
	comps := append([]string{info.BestName()}, file.BestPath()...)
	for i, c := range comps {
		comps[i] = strings.ReplaceAll(url.PathEscape(c), "+", "%2B") // như defaultPathEscaper của thư viện
	}
	ctx, cancel := context.WithTimeout(ctx, lanProbeTimeout)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, base+strings.Join(comps, "/"), nil)
	if err != nil {
		return false
	}
	req.Header.Set("Range", "bytes=0-0")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return false
	}
	defer resp.Body.Close()
	switch resp.StatusCode {
	case http.StatusPartialContent:
		_, total, ok := strings.Cut(resp.Header.Get("Content-Range"), "/")
		return ok && total == strconv.FormatInt(file.Length, 10)
	case http.StatusOK: // máy không hỗ trợ Range: đóng thân, không đọc
		return resp.ContentLength == file.Length
	}
	return false
}
