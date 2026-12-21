package service

import (
	"errors"
	"log"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/vnet/core/internal/gameupdate"
)

// riotMergeDir là thư mục, ngay trong gốc lưu game của gói Riot đầu tiên, nơi quán gộp bản chụp metadata của mọi gói Riot.
// Tên game Hub không bắt đầu bằng dấu chấm (tenGameHopLe) nên không trùng game nào.
const riotMergeDir = ".vnet-riot"

// riotMergeEvery: gộp lại (so tệp) nhiều nhất một lần trong khoảng này; RiotMetadataSource chạy ở mỗi nhịp tim của mỗi máy.
var riotMergeEvery = 30 * time.Second

// riotPkg là một gói Riot quán đã tải, theo thứ tự quán ưu tiên (priority giảm dần, rồi tên).
type riotPkg struct {
	name     string
	dir      string // thư mục game trên máy chủ
	snapshot string // <dir>\_vnet\ProgramData\Riot Games
	wsRoot   string // gốc lưu game mà máy trạm thấy
	ready    bool
}

type riotMergeState struct {
	mu   sync.Mutex
	key  string    // các gói của lần gộp gần nhất
	at   time.Time // lúc đó
	path string    // giá trị đã trả
	err  string    // lỗi gần nhất đã ghi nhật ký (ghi một lần mỗi lỗi)
}

// riotMerged gộp bản chụp của các gói (từ hai gói trở lên) và trả thư mục gộp theo cách máy trạm thấy.
//
//   - Mỗi Metadata\<sản phẩm> và mỗi tệp ngoài Metadata lấy từ gói đầu tiên có nó (gameupdate.MergeRiotSnapshots). Lúc chuyển
//     sang tách gói, gói cũ "Riot Games" còn bật thì nó thắng nếu priority cao hơn; tắt nó là các gói mới thay chỗ.
//   - Có gói đang tải (không "ready") mà thư mục gộp đã có thì giữ nguyên bản gộp: tệp của gói đó đang được ghi dở.
//   - Gộp lỗi thì trả bản chụp của gói đầu (máy trạm có ít nhất các sản phẩm của gói đó) và ghi nhật ký.
func (s *GameService) riotMerged(pkgs []riotPkg) string {
	m := &s.riotMerge
	m.mu.Lock()
	defer m.mu.Unlock()
	var names []string
	for _, p := range pkgs {
		names = append(names, p.name+"="+p.dir+"|"+p.wsRoot)
	}
	key := strings.Join(names, ";")
	if key == m.key && m.path != "" && time.Since(m.at) < riotMergeEvery {
		return m.path
	}

	first := pkgs[0]
	srvRoot := filepath.Dir(first.dir)
	dst := filepath.Join(srvRoot, riotMergeDir, "_vnet", "ProgramData", "Riot Games")
	ws := chuanHoaNguonRiot(first.wsRoot + `\` + riotMergeDir + `\_vnet\ProgramData\Riot Games`)
	fallback := chuanHoaNguonRiot(first.wsRoot + `\` + first.name + `\_vnet\ProgramData\Riot Games`)

	allReady := true
	for _, p := range pkgs {
		allReady = allReady && p.ready
	}
	if fi, err := os.Lstat(dst); !allReady && err == nil && fi.IsDir() && ws != "" {
		m.key, m.at, m.path = key, time.Now(), ws
		return ws
	}
	srcs := make([]gameupdate.RiotSnapshot, 0, len(pkgs))
	for _, p := range pkgs {
		srcs = append(srcs, gameupdate.RiotSnapshot{Dir: p.snapshot, WorkstationDir: p.wsRoot + `\` + p.name})
	}
	n, err := gameupdate.MergeRiotSnapshots(srvRoot, dst, srcs)
	if err == nil && ws == "" {
		err = errBadRiotMergePath
	}
	if err != nil {
		if err.Error() != m.err {
			m.err = err.Error()
			log.Printf("[game] gộp metadata Riot của %d gói lỗi, máy trạm chỉ nhận bản chụp của %s: %v", len(pkgs), first.name, err)
		}
		m.key, m.at, m.path = key, time.Now(), fallback
		return fallback
	}
	if n > 0 || m.path != ws {
		log.Printf("[game] gộp metadata Riot của %d gói vào %s: %d tệp đổi", len(pkgs), dst, n)
	}
	m.err = ""
	m.key, m.at, m.path = key, time.Now(), ws
	return ws
}

var errBadRiotMergePath = errors.New(`đường dẫn thư mục gộp ở máy trạm không hợp lệ (gốc lưu game máy trạm?)`)
