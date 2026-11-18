package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"os"
	"path"
	"strings"
	"time"
	"unicode/utf8"
)

// Menu game trong phòng máy: khách đăng nhập, mở "Game", thấy các game quán đã
// phát hành và bấm Chơi — game nằm sẵn trên Game Disk của máy trạm.

// gameStatusReady khớp model.GameStatusReady phía máy chủ. Máy trạm chỉ cần
// phân biệt một trạng thái: sẵn sàng thì chạy được, còn lại thì chờ.
const gameStatusReady = "ready"

// gameMenuItem là một mục trong phản hồi của GET /api/game-menu. Name là thư mục
// game; một thư mục có thể ra nhiều mục (LibreOffice → Word, Excel), phân biệt
// bằng Key.
type gameMenuItem struct {
	Key         string `json:"key"`
	Name        string `json:"name"`
	DisplayName string `json:"display_name"`
	Category    string `json:"category"`
	Launcher    string `json:"launcher"`
	LaunchArgs  string `json:"launch_args"`
	// Icon: tệp lấy icon, tương đối trong thư mục game; rỗng là lấy từ Launcher.
	Icon     string `json:"icon"`
	Status   string `json:"status"`
	Progress int    `json:"progress"`
	Version  int    `json:"version"`
	// Root: gốc game riêng của game này khi quán đặt khác ổ chung; rỗng là dùng gameMenu.Root.
	Root string `json:"root"`
	// Folder: tên thư mục game dưới gốc khi khác Name (game cục bộ quán đặt tên riêng); rỗng là thư mục trùng Name.
	// Máy chủ chỉ gửi mục có folder khi máy trạm hỏi kèm v=2 (fetchGameMenu); máy chủ cũ không gửi.
	Folder string `json:"folder"`
	// RunFirst: các bước chạy lần lượt (và chờ) trước khi mở game. Máy chủ cũ không gửi.
	RunFirst []gameRunStep `json:"run_first"`
	// Label: nhãn trên thẻ game, "hot" hoặc "new"; máy chủ cũ không gửi.
	Label string `json:"label"`
	// Problem do CHÍNH máy trạm đặt (không đến từ máy chủ): "missing_launcher" hay "bad_config" khi tệp chạy của mục
	// sẵn sàng không dùng được. Giao diện hiện lý do và không cho bấm.
	Problem string `json:"problem,omitempty"`
}

// gameMenu: Root là đường dẫn GAME_ROOT NHƯ MÁY TRẠM THẤY (ổ Game Disk),
// không phải đường dẫn trên máy chủ quán.
type gameMenu struct {
	Root  string         `json:"root"`
	Items []gameMenuItem `json:"items"`
	// Tên quán và đường dẫn logo (/uploads/...) hiện ở đầu menu; xem menubranding.go.
	CafeName string `json:"cafe_name,omitempty"`
	LogoURL  string `json:"logo_url,omitempty"`
}

// rootOf là gốc game dùng cho mục này: gốc riêng của game nếu quán đặt, không thì gốc chung của menu.
func (g *gameMenuItem) rootOf(menuRoot string) string {
	if r := strings.TrimSpace(g.Root); r != "" {
		return r
	}
	return menuRoot
}

// dirName là thư mục của mục này dưới gốc game: Folder nếu máy chủ gửi, không thì tên game. Không cắt khoảng trắng:
// đó là tên thư mục thật, resolveGameLaunch kiểm nó như mọi thành phần đường dẫn khác.
func (g *gameMenuItem) dirName() string {
	if g.Folder != "" {
		return g.Folder
	}
	return g.Name
}

// menuKey là khoá giao diện dùng để chạy mục và lấy icon. Máy chủ trước 1.1.15
// không gửi key: khi đó mỗi thư mục là một mục, khoá là tên game.
func (g *gameMenuItem) menuKey() string {
	if g.Key != "" {
		return g.Key
	}
	return g.Name
}

// findMenuItem tra mục theo khoá; nil nếu không có.
func (m *gameMenu) findMenuItem(key string) *gameMenuItem {
	for i := range m.Items {
		if m.Items[i].menuKey() == key {
			return &m.Items[i]
		}
	}
	return nil
}

func (a *App) fetchGameMenu() (*gameMenu, error) {
	// v=2: máy trạm này biết trường folder. Thiếu cờ này, máy chủ bỏ các mục có folder vì máy trạm cũ sẽ ghép sai đường dẫn.
	data, err := a.doRequest("GET", "/api/game-menu?v=2", nil)
	if err != nil {
		return nil, err
	}
	var m gameMenu
	if err := json.Unmarshal(data, &m); err != nil {
		return nil, fmt.Errorf("danh sách game không đọc được: %w", err)
	}
	// Giao diện lặp qua items: null thì v-for không hỏng nhưng "length" thì có.
	if m.Items == nil {
		m.Items = []gameMenuItem{}
	}
	rememberGameMenu(&m)
	return &m, nil
}

// ListGames trả JSON {root, items} các game quán đã phát hành cho phòng máy. Dùng lại danh sách đã kéo khi version của
// máy chủ không đổi (gamemenucache.go), và ghi thêm vấn đề tệp chạy của máy trạm vào từng mục (gamelaunchcheck.go).
func (a *App) ListGames() (string, error) {
	m, err := gameMenuCache.get(a.menuSource())
	if err != nil {
		return "", err
	}
	out, _ := json.Marshal(annotateLaunchers(m, time.Now()))
	return string(out), nil
}

// RefreshGames là ListGames bỏ qua bộ nhớ đệm: nút "Làm mới" của khách luôn hỏi lại máy chủ.
func (a *App) RefreshGames() (string, error) {
	gameMenuCache.reset()
	return a.ListGames()
}

// LaunchGame chạy một mục của menu game từ Game Disk.
//
// Giao diện CHỈ gửi khoá của mục (menuKey), không gửi đường dẫn: khoá được tra
// lại trong danh sách máy chủ vừa trả, và đường dẫn dựng từ chính danh sách đó.
// Nếu tin đường dẫn từ giao diện thì ai mở được DevTools cũng chạy được tệp bất
// kỳ trên máy.
func (a *App) LaunchGame(key string) error {
	if !a.loggedIn() {
		return errors.New("chưa đăng nhập")
	}

	m, err := a.fetchGameMenu()
	if err != nil {
		return err
	}
	g := m.findMenuItem(key)
	if g == nil {
		return errors.New("game này không còn trong danh sách của quán")
	}
	// Máy chủ đánh dấu ready khi bản trên Game Disk đã đủ. Đang tải dở mà chạy
	// thì game báo thiếu tệp, hoặc tệ hơn là chạy bản hỏng.
	if g.Status != gameStatusReady {
		return fmt.Errorf("%s chưa sẵn sàng, vui lòng chờ cập nhật xong", gameLabel(g))
	}

	root := g.rootOf(m.Root)
	exe, dir, err := resolveGameLaunch(root, g.dirName(), g.Launcher)
	if err != nil {
		log.Printf("[game] từ chối %q: %v", g.Name, err)
		reportError("error", "game", fmt.Sprintf("cấu hình chạy game %s không hợp lệ", g.Name), err.Error())
		return errors.New("cấu hình chạy game không hợp lệ, vui lòng báo nhân viên")
	}
	if st, err := os.Stat(exe); err != nil || !st.Mode().IsRegular() {
		log.Printf("[game] không thấy tệp chạy %q (%s): %v", g.Name, exe, err)
		reportError("error", "game", fmt.Sprintf("không thấy tệp chạy game %s", g.Name), fmt.Sprintf("%s: %v", exe, err))
		return fmt.Errorf("không tìm thấy tệp chạy %s trên ổ game, vui lòng báo nhân viên", gameLabel(g))
	}

	// Các bước chuẩn bị chạy xong (hoặc quá hạn) rồi mới mở game; một bước lỗi không chặn game.
	a.runFirstBeforeGame(root, g)
	// Riot Client: vùng của gói (VN2…) phải nằm trong cài đặt Riot Client của người dùng, không thì màn đăng nhập đòi
	// tải bản vùng khác (riotregion.go).
	prepareRiotRegion(exe)

	if err := startGame(exe, dir, g.LaunchArgs); err != nil {
		log.Printf("[game] không mở được %q (%s): %v", g.Name, exe, err)
		reportError("error", "game", fmt.Sprintf("không mở được game %s", g.Name), fmt.Sprintf("%s: %v", exe, err))
		return fmt.Errorf("không mở được %s: %v", gameLabel(g), err)
	}
	log.Printf("[game] %s mở %q (%s)", a.username, g.menuKey(), exe)
	go a.reportLaunch(g.menuKey())
	return nil
}

// reportLaunch báo máy chủ một lượt bấm "Chơi" để trang Game đếm lượt chơi.
// Chạy nền và chỉ ghi log khi lỗi: game đã mở rồi, không để khách chờ mạng.
func (a *App) reportLaunch(key string) {
	if _, err := a.doRequest("POST", "/api/game-menu/launch", map[string]string{
		"key":          key,
		"machine_code": a.machineCode,
	}); err != nil {
		log.Printf("[game] không báo được lượt chơi %q: %v", key, err)
	}
}

// resolveGameLaunch dựng đường dẫn tệp chạy game: root\name\launcher, name là thư mục game (gameMenuItem.dirName).
//
// Hàm thuần, và cố ý tự xử lý dấu `\` thay vì dùng path/filepath: đường dẫn
// ở đây luôn là của Windows, mà bài kiểm chạy được cả trên Mac/Linux.
//
// launcher là chuỗi do quản trị viên nhập ở trang quản trị, và nó đi thẳng vào
// lệnh chạy tệp nên phải coi là không tin cậy: chỉ nhận đường dẫn TƯƠNG ĐỐI,
// gồm các thành phần bình thường, không "..", không ổ đĩa, không UNC.
func resolveGameLaunch(root, name, launcher string) (exe, dir string, err error) {
	base, err := gameRootBase(root)
	if err != nil {
		return "", "", err
	}
	if err := checkGameComponent(name); err != nil {
		return "", "", fmt.Errorf("tên game %q: %w", name, err)
	}

	launcher = strings.TrimSpace(launcher)
	if launcher == "" {
		return "", "", errors.New("game chưa khai báo tệp chạy")
	}
	rel := strings.ReplaceAll(launcher, "/", `\`)
	// Đường dẫn tuyệt đối và UNC (\\máy\thư mục, \\?\...) đều mở đầu bằng dấu
	// gạch; kiểu ổ đĩa ("C:\...", "C:tệp") bị bắt ở dấu ":" trong từng thành phần.
	if rel[0] == '\\' {
		return "", "", fmt.Errorf("tệp chạy %q là đường dẫn tuyệt đối hoặc UNC", launcher)
	}
	parts := strings.Split(rel, `\`)
	for _, p := range parts {
		if err := checkGameComponent(p); err != nil {
			return "", "", fmt.Errorf("tệp chạy %q: %w", launcher, err)
		}
	}

	// path.Clean chạy trên dạng dấu "/": cùng một nguyên tắc với filepath.Clean
	// của Windows, nhưng không phụ thuộc hệ điều hành đang chạy bài kiểm.
	gameDir := path.Clean(strings.ReplaceAll(base, `\`, "/") + "/" + name)
	cleaned := path.Clean(gameDir + "/" + strings.Join(parts, "/"))
	// Kiểm lần nữa sau khi làm sạch, độc lập với luật từng thành phần ở trên:
	// luật đó mà sau này nới ra thì đây vẫn chặn được việc thoát khỏi root\name.
	if !insideDir(gameDir, cleaned) {
		return "", "", fmt.Errorf("tệp chạy %q nằm ngoài thư mục game", launcher)
	}

	exe = strings.ReplaceAll(cleaned, "/", `\`)
	return exe, exe[:strings.LastIndex(exe, `\`)], nil
}

// gameRootBase kiểm tra gốc game có dạng "X:\..." rồi trả về nó không còn dấu
// gạch ở cuối (ổ gốc "D:\" thành "D:", để ghép "\tên" vào vẫn đúng).
//
// Máy chủ đã chuẩn hoá cài đặt này và trả ổ gốc là "D:" (không có gạch), nên "D:"
// trơn cũng phải nhận; "D:Games" thì không (đường dẫn tương đối theo ổ).
// Đây là điểm cuối trước khi chạy tệp nên không tin lại: gốc mà có ".." thì mọi
// game đều trượt ra ngoài ổ game.
func gameRootBase(root string) (string, error) {
	r := strings.ReplaceAll(strings.TrimSpace(root), "/", `\`)
	if len(r) < 2 || !isASCIILetter(r[0]) || r[1] != ':' || len(r) > 2 && r[2] != '\\' {
		return "", fmt.Errorf("thư mục gốc game %q không phải đường dẫn dạng X:\\...", root)
	}
	if len(r) == 2 {
		return r, nil
	}
	rest := strings.TrimRight(r[3:], `\`)
	if rest == "" {
		return r[:2], nil
	}
	for _, p := range strings.Split(rest, `\`) {
		if err := checkGameComponent(p); err != nil {
			return "", fmt.Errorf("thư mục gốc game %q: %w", root, err)
		}
	}
	return r[:3] + rest, nil
}

func isASCIILetter(c byte) bool {
	return c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z'
}

// checkGameComponent nhận một thành phần đường dẫn đơn: tên thư mục hoặc tên tệp.
func checkGameComponent(c string) error {
	if c == "" {
		return errors.New("có thành phần rỗng")
	}
	for _, r := range c {
		// ":" chặn cả ổ đĩa lẫn luồng dữ liệu phụ NTFS ("Game.exe:luồng").
		if r < 0x20 || strings.ContainsRune(`<>:"|?*\/`, r) {
			return fmt.Errorf("ký tự %q không hợp lệ", r)
		}
	}
	// Windows bỏ dấu chấm và khoảng trắng ở cuối thành phần, nên ".. ", "..." hay
	// "Bin " mơ hồ không kém gì "..": không cần đoán xem hệ điều hành hiểu ra sao.
	if strings.Trim(c, ". ") == "" {
		return fmt.Errorf("thành phần %q không hợp lệ", c)
	}
	if strings.HasSuffix(c, " ") || strings.HasSuffix(c, ".") {
		return fmt.Errorf("thành phần %q kết thúc bằng dấu chấm hoặc khoảng trắng", c)
	}
	return nil
}

// insideDir: p nằm BÊN TRONG dir (không tính chính dir). Cả hai là dạng dấu "/"
// đã làm sạch. So không phân biệt hoa thường như Windows, và phải so cả dấu "/"
// ở cuối tên thư mục — nếu không "D:/Games/lol2/x" bị tính là nằm trong "D:/Games/lol".
func insideDir(dir, p string) bool {
	prefix := dir + "/"
	return len(p) > len(prefix) && strings.EqualFold(p[:len(prefix)], prefix)
}

// gameLabel là tên game hiện cho khách trong thông báo lỗi. Tên hiển thị hỏng
// bảng mã (có U+FFFD, dữ liệu cũ mất dấu tiếng Việt lúc tạo game) thì dùng slug,
// cho khớp với menu và lối tắt.
func gameLabel(g *gameMenuItem) string {
	if g.DisplayName == "" || strings.ContainsRune(g.DisplayName, utf8.RuneError) {
		return g.Name
	}
	return g.DisplayName
}
