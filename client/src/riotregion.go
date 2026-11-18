package main

import (
	"bufio"
	"bytes"
	"errors"
	"fmt"
	"io/fs"
	"log"
	"os"
	"path/filepath"
	"regexp"
	"strings"

	"gopkg.in/yaml.v3"
)

// Riot Client chọn vùng lúc CHƯA đăng nhập theo cài đặt riêng của tài khoản Windows, không theo gói game:
// %LOCALAPPDATA%\Riot Games\Riot Client\Config\RiotClientSettings.yaml. Mọi khoá nằm dưới install: — vùng LMHT là
// install.globals.region và install.localization.region (Riot tự giữ hai khoá bằng nhau), vùng VALORANT là
// install.player-affinity.product.valorant.live. Mỗi vùng Riot phát một bản LMHT riêng (VN2, NA, SG2…). Image máy trạm
// không có tệp này, Riot rơi về vùng mặc định (NA) và so gói VN2 trên Game Disk với bản NA, nên màn đăng nhập hiện
// "Update 4 GB" dù gói đã đúng; khách đăng nhập tài khoản VN thì mới về VN2. Bấm Update trước khi đăng nhập là tải bản
// vùng khác vào write-back rồi lại tải ngược. Đã thử trên máy trạm sạch (18/11/2026): không có tệp → NA, LMHT/TFT/
// VALORANT OutOfDate; có một trong hai khoá vùng LMHT = VN2 (kèm VALORANT ap) → cả ba UpToDate. Khoá ngoài install: thì
// Riot bỏ qua (bản 1.0.28 ghi nhầm chỗ đó).
//
// Trước khi mở RiotClientServices.exe, ghi vùng theo đúng gói mà Riot sẽ thấy (metadata trong C:\ProgramData\Riot Games,
// do riotmeta.go chép từ bản chụp của master): LMHT theo default_region trong system.yaml của thư mục cài LMHT, VALORANT
// theo dòng 3 tệp .ok. Chỉ đổi các khoá vùng đó, giữ nguyên mọi khoá khác Riot đã ghi.

const (
	riotClientExe = "RiotClientServices.exe"
	// Tệp metadata/cấu hình Riot chỉ vài KB; system.yaml của LMHT vài chục KB.
	maxRiotYAMLBytes = 4 << 20
)

// riotRegionRe khớp mã vùng Riot (VN2, NA, EUW, ap, na…), giống gamemaster recipe/riot.go. Dòng 3 tệp .ok của TFT là
// "videos_pc" (gói tuỳ chọn), không phải vùng.
var riotRegionRe = regexp.MustCompile(`^[A-Za-z]{2,5}[0-9]?$`)

// isRiotClientLauncher: tệp chạy là Riot Client (ô Riot Games của Hub). Launcher của Kzone (KZ_LMHT.exe…) tự lo vùng.
func isRiotClientLauncher(exe string) bool {
	i := strings.LastIndexAny(exe, `\/`)
	return strings.EqualFold(exe[i+1:], riotClientExe)
}

// riotRegions là vùng của từng sản phẩm Riot đã cài, đọc từ metadata (metaDir = C:\ProgramData\Riot Games).
type riotRegions struct {
	League   string // install.globals.region + install.localization.region
	Valorant string // install.player-affinity.product.valorant.live
}

func readRiotRegions(metaDir string) riotRegions {
	var r riotRegions
	if lol := filepath.Join(metaDir, "Metadata", "league_of_legends.live"); dirExists(lol) {
		var ps struct {
			Path string `yaml:"product_install_full_path"`
		}
		var sys struct {
			Region string `yaml:"default_region"`
		}
		if readYAML(filepath.Join(lol, "league_of_legends.live.product_settings.yaml"), &ps) == nil && ps.Path != "" &&
			readYAML(filepath.Join(filepath.FromSlash(ps.Path), "system.yaml"), &sys) == nil &&
			riotRegionRe.MatchString(sys.Region) {
			r.League = sys.Region
		}
	}
	if v := okLine(filepath.Join(metaDir, "Metadata", "valorant.live", "valorant.live.ok"), 3); riotRegionRe.MatchString(v) {
		r.Valorant = v
	}
	return r
}

// setRiotClientRegions ghi vùng vào RiotClientSettings.yaml (tạo tệp nếu chưa có). Trả true khi có đổi. Vùng rỗng thì bỏ
// qua khoá đó.
func setRiotClientRegions(settingsPath string, r riotRegions) (bool, error) {
	if r.League == "" && r.Valorant == "" {
		return false, nil
	}
	var doc yaml.Node
	data, err := readLimited(settingsPath, maxRiotYAMLBytes)
	switch {
	case errors.Is(err, fs.ErrNotExist):
	case err != nil:
		return false, err
	case len(bytes.TrimSpace(data)) > 0:
		if err := yaml.Unmarshal(data, &doc); err != nil {
			return false, fmt.Errorf("%s: %w", settingsPath, err)
		}
	}
	if doc.Kind == 0 {
		doc = yaml.Node{Kind: yaml.DocumentNode, Content: []*yaml.Node{{Kind: yaml.MappingNode, Tag: "!!map"}}}
	}
	if doc.Kind != yaml.DocumentNode || len(doc.Content) != 1 || doc.Content[0].Kind != yaml.MappingNode {
		return false, fmt.Errorf("%s: không phải bảng khoá YAML", settingsPath)
	}
	root := doc.Content[0]
	changed := false
	for _, kv := range []struct {
		path  []string
		value string
	}{
		// Ghi cả hai khoá vùng LMHT: lần mở thứ hai trong phiên, tệp Riot đã ghi có cả hai (NA), đổi một khoá thì
		// khoá kia còn NA.
		{[]string{"install", "globals", "region"}, r.League},
		{[]string{"install", "localization", "region"}, r.League},
		{[]string{"install", "player-affinity", "product", "valorant", "live"}, r.Valorant},
	} {
		if kv.value == "" {
			continue
		}
		c, err := setYAMLString(root, kv.path, kv.value)
		if err != nil {
			return false, fmt.Errorf("%s: %w", settingsPath, err)
		}
		changed = changed || c
	}
	if !changed {
		return false, nil
	}
	var buf bytes.Buffer
	enc := yaml.NewEncoder(&buf)
	enc.SetIndent(4) // như Riot ghi
	if err := enc.Encode(&doc); err != nil {
		return false, err
	}
	if err := enc.Close(); err != nil {
		return false, err
	}
	if err := os.MkdirAll(filepath.Dir(settingsPath), 0o755); err != nil {
		return false, err
	}
	tmp := settingsPath + ".vnet-tmp"
	if err := os.WriteFile(tmp, buf.Bytes(), 0o644); err != nil {
		return false, err
	}
	if err := os.Rename(tmp, settingsPath); err != nil {
		os.Remove(tmp)
		return false, err
	}
	return true, nil
}

// setYAMLString đặt m[path...] = value (chuỗi trong ngoặc kép như Riot ghi), tạo các bảng con còn thiếu. Khoá có sẵn mà
// không phải bảng thì báo lỗi, không đè.
func setYAMLString(m *yaml.Node, path []string, value string) (bool, error) {
	for i, key := range path {
		var child *yaml.Node
		for j := 0; j+1 < len(m.Content); j += 2 {
			if m.Content[j].Value == key {
				child = m.Content[j+1]
				break
			}
		}
		last := i == len(path)-1
		if child == nil {
			child = &yaml.Node{Kind: yaml.MappingNode, Tag: "!!map"}
			if last {
				child = &yaml.Node{Kind: yaml.ScalarNode}
			}
			m.Content = append(m.Content, &yaml.Node{Kind: yaml.ScalarNode, Value: key}, child)
		}
		if last {
			if child.Kind == yaml.ScalarNode && child.Value == value && child.Tag != "!!null" {
				return false, nil
			}
			*child = yaml.Node{Kind: yaml.ScalarNode, Tag: "!!str", Value: value, Style: yaml.DoubleQuotedStyle}
			return true, nil
		}
		if child.Kind == yaml.ScalarNode && child.Tag == "!!null" {
			*child = yaml.Node{Kind: yaml.MappingNode, Tag: "!!map"}
		}
		if child.Kind != yaml.MappingNode {
			return false, fmt.Errorf("khoá %s không phải bảng", strings.Join(path[:i+1], "."))
		}
		m = child
	}
	return false, nil
}

// prepareRiotRegion chạy ngay trước khi mở Riot Client: ghi vùng của gói vào cài đặt Riot Client của người dùng đang
// đăng nhập Windows (giao diện VNET chạy dưới tài khoản đó). Lỗi chỉ ghi log, không chặn game.
func prepareRiotRegion(exe string) {
	if !isRiotClientLauncher(exe) {
		return
	}
	meta, local := riotMetaDest(), localAppData()
	if meta == "" || local == "" {
		return
	}
	r := readRiotRegions(meta)
	settings := filepath.Join(local, "Riot Games", "Riot Client", "Config", "RiotClientSettings.yaml")
	changed, err := setRiotClientRegions(settings, r)
	switch {
	case err != nil:
		log.Printf("[riot] không ghi được vùng vào %s: %v", settings, err)
	case changed:
		log.Printf("[riot] đã đặt vùng Riot Client: LMHT %q, VALORANT %q", r.League, r.Valorant)
	}
}

func localAppData() string {
	if v := os.Getenv("LOCALAPPDATA"); v != "" {
		return v
	}
	dir, _ := os.UserCacheDir()
	return dir
}

func dirExists(p string) bool {
	st, err := os.Stat(p)
	return err == nil && st.IsDir()
}

func readLimited(name string, max int64) ([]byte, error) {
	st, err := os.Stat(name)
	if err != nil {
		return nil, err
	}
	if !st.Mode().IsRegular() || st.Size() > max {
		return nil, fmt.Errorf("%s: không phải tệp thường hoặc quá lớn", name)
	}
	return readBounded(name, st.Size())
}

func readYAML(name string, v any) error {
	data, err := readLimited(name, maxRiotYAMLBytes)
	if err != nil {
		return err
	}
	return yaml.Unmarshal(data, v)
}

// okLine trả dòng thứ n (từ 1) của tệp .ok, đã bỏ khoảng trắng; không có thì "".
func okLine(name string, n int) string {
	data, err := readLimited(name, maxRiotYAMLBytes)
	if err != nil {
		return ""
	}
	sc := bufio.NewScanner(bytes.NewReader(data))
	for i := 1; sc.Scan(); i++ {
		if i == n {
			return strings.TrimSpace(sc.Text())
		}
	}
	return ""
}
