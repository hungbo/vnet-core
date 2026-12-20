package serverupdate

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"sort"
	"strings"
	"time"
)

// Release là phần dùng tới của một mục trong danh sách Release của GitHub.
type release struct {
	TagName     string    `json:"tag_name"`
	Draft       bool      `json:"draft"`
	HTMLURL     string    `json:"html_url"`
	PublishedAt time.Time `json:"published_at"`
	Assets      []asset   `json:"assets"`
}

type asset struct {
	Name string `json:"name"`
	URL  string `json:"browser_download_url"`
}

func (r *release) asset(name string) string {
	for _, a := range r.Assets {
		if a.Name == name {
			return a.URL
		}
	}
	return ""
}

// Available là bản mới mà quán cài được.
type Available struct {
	Manifest
	PageURL     string    `json:"page_url"`
	PackageURL  string    `json:"package_url"`
	SetupURL    string    `json:"setup_url"`
	PublishedAt time.Time `json:"published_at"`
	// NeedsInstaller: bản đang chạy thấp hơn min_from, phải chạy bộ cài đầy đủ.
	NeedsInstaller bool `json:"needs_installer"`
}

// Client đọc danh sách Release và tải tệp.
type Client struct {
	Feed string
	Keys []string
	HTTP *http.Client
}

// NewClient dùng nguồn và khoá nhúng trong bản dựng.
func NewClient() *Client {
	return &Client{
		Feed: FeedURL(),
		Keys: TrustedKeys(),
		// Không đặt Timeout chung: tải 20 MB trên đường chậm lâu hơn mọi con số hợp lý cho một lời gọi API.
		// Mỗi lời gọi có context riêng.
		HTTP: &http.Client{CheckRedirect: onlyHTTPS},
	}
}

// onlyHTTPS: GitHub chuyển hướng sang máy chủ tệp của họ. Đi theo được, miễn là không tụt xuống http.
func onlyHTTPS(req *http.Request, via []*http.Request) error {
	if len(via) >= 5 {
		return errors.New("chuyển hướng quá nhiều lần")
	}
	if via[0].URL.Scheme == "https" && req.URL.Scheme != "https" {
		return errors.New("bị chuyển hướng sang địa chỉ không mã hoá")
	}
	return nil
}

const (
	apiTimeout  = 30 * time.Second
	maxFeedSize = 8 << 20
	maxMetaSize = 256 << 10
)

// Latest trả bản mới nhất đã ký cao hơn current; nil là đang ở bản mới nhất.
//
// Bản chưa ký, ký sai hay thiếu tệp thì bỏ qua và xét bản thấp hơn kế tiếp. Lỗi MẠNG thì trả lỗi: bỏ qua là mời
// quán cài một bản cũ hơn bản thật sự mới nhất.
func (c *Client) Latest(ctx context.Context, current string) (*Available, error) {
	if len(c.Keys) == 0 {
		return nil, ErrNoKey
	}
	if !ValidVersion(current) {
		return nil, fmt.Errorf("bản đang chạy (%s) là bản dựng riêng", current)
	}
	ctx, cancel := context.WithTimeout(ctx, apiTimeout)
	defer cancel()

	raw, err := c.get(ctx, c.Feed, maxFeedSize)
	if err != nil {
		return nil, err
	}
	var all []release
	if err := json.Unmarshal(raw, &all); err != nil {
		return nil, fmt.Errorf("danh sách bản phát hành hỏng: %w", err)
	}

	var newer []release
	for _, r := range all {
		v, ok := strings.CutPrefix(r.TagName, TagPrefix)
		if !ok || r.Draft || !ValidVersion(v) || CompareVersions(v, current) <= 0 {
			continue
		}
		newer = append(newer, r)
	}
	sort.Slice(newer, func(i, j int) bool {
		return CompareVersions(newer[i].TagName[len(TagPrefix):], newer[j].TagName[len(TagPrefix):]) > 0
	})

	for i := range newer {
		r := &newer[i]
		version := r.TagName[len(TagPrefix):]
		manifestURL, sigURL, pkgURL := r.asset(ManifestName), r.asset(SignatureName), r.asset(PackageName(version))
		if manifestURL == "" || sigURL == "" || pkgURL == "" {
			continue // chưa ký
		}
		data, err := c.get(ctx, manifestURL, maxMetaSize)
		if err != nil {
			return nil, err
		}
		sig, err := c.get(ctx, sigURL, maxMetaSize)
		if err != nil {
			return nil, err
		}
		m, err := ParseManifest(data, sig, c.Keys)
		if err == nil && m.Version != version {
			// Chép bản kê đã ký của bản cũ sang Release khác: chữ ký vẫn đúng, nhưng là của bản cũ.
			err = fmt.Errorf("bản kê của %s nằm trong Release %s", m.Version, r.TagName)
		}
		if err != nil {
			log.Printf("[cập nhật] bỏ qua %s: %v", r.TagName, err)
			continue
		}
		return &Available{
			Manifest: *m, PageURL: r.HTMLURL, PackageURL: pkgURL, SetupURL: r.asset(SetupName(version)),
			PublishedAt: r.PublishedAt, NeedsInstaller: CompareVersions(current, m.MinFrom) < 0,
		}, nil
	}
	return nil, nil
}

func (c *Client) open(ctx context.Context, url string) (*http.Response, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return nil, err
	}
	// GitHub từ chối lời gọi không có User-Agent.
	req.Header.Set("User-Agent", "vnet-server")
	resp, err := c.HTTP.Do(req)
	if err != nil {
		return nil, fmt.Errorf("không nối được GitHub: %w", err)
	}
	if resp.StatusCode != http.StatusOK {
		_ = resp.Body.Close()
		if resp.StatusCode == http.StatusForbidden || resp.StatusCode == http.StatusTooManyRequests {
			return nil, errors.New("GitHub đang giới hạn số lượt hỏi từ mạng này, thử lại sau một giờ")
		}
		return nil, fmt.Errorf("GitHub trả mã %d", resp.StatusCode)
	}
	return resp, nil
}

func (c *Client) get(ctx context.Context, url string, limit int64) ([]byte, error) {
	resp, err := c.open(ctx, url)
	if err != nil {
		return nil, err
	}
	defer func() { _ = resp.Body.Close() }()
	b, err := io.ReadAll(io.LimitReader(resp.Body, limit+1))
	if err != nil {
		return nil, fmt.Errorf("đọc từ GitHub dở dang: %w", err)
	}
	if int64(len(b)) > limit {
		return nil, fmt.Errorf("GitHub trả nội dung dài bất thường")
	}
	return b, nil
}
