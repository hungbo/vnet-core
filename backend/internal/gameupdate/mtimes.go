package gameupdate

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"time"

	"github.com/anacrolix/torrent/bencode"
	"github.com/anacrolix/torrent/metainfo"
)

// Master (gamemaster, gameupdate.MTimeKey) ghi giờ sửa của từng tệp, nano giây Unix, dưới khoá "vnet_mtime_ns" trong
// từng mục "files" của phần info. Riot ghi cỡ + giờ sửa của từng tệp trong cơ sở dữ liệu vá chụp trên master; tệp ở quán
// mang giờ tải thì Riot coi là đã đổi và đòi Repair LMHT/VALORANT. Torrent cũ (master trước 0.1.13) không có khoá này.
type infoMTimes struct {
	Files []struct {
		MTime int64 `bencode:"vnet_mtime_ns"`
	} `bencode:"files"`
}

// SetFileTimes đặt giờ sửa (và giờ truy cập) của từng tệp trong dest đúng như master ghi trong torrent. Gọi sau khi tải
// xong VÀ đã thả torrent: NTFS có thể ghi giờ đóng tệp lên tệp vừa được ghi khi handle ghi đóng lại, đè giờ vừa đặt.
// Tệp không có giờ (tệp rỗng, torrent cũ) thì để nguyên. Trả số tệp đã đặt; lỗi từng tệp không dừng các tệp còn lại.
func SetFileTimes(mi *metainfo.MetaInfo, dest string) (int, error) {
	info, err := mi.UnmarshalInfo()
	if err != nil {
		return 0, err
	}
	var raw infoMTimes
	if err := bencode.Unmarshal(mi.InfoBytes, &raw); err != nil {
		return 0, err
	}
	files := info.UpvertedFiles()
	if len(raw.Files) != len(files) {
		return 0, fmt.Errorf("torrent có %d tệp nhưng %d mục giờ sửa", len(files), len(raw.Files))
	}
	n := 0
	var errs []error
	for i, f := range files {
		ns := raw.Files[i].MTime
		if ns <= 0 {
			continue
		}
		parts := f.BestPath()
		if err := checkFilePath(parts); err != nil {
			errs = append(errs, err)
			continue
		}
		t := time.Unix(0, ns)
		if err := os.Chtimes(filepath.Join(append([]string{dest}, parts...)...), t, t); err != nil {
			errs = append(errs, err)
			continue
		}
		n++
	}
	return n, errors.Join(errs...)
}
