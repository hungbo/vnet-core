package gameupdate

import (
	"context"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/anacrolix/torrent/bencode"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// withMTimes ghi giờ sửa của từng tệp nguồn vào phần info như master (gamemaster encodeInfo): khoá "vnet_mtime_ns",
// nano giây Unix, bỏ tệp rỗng.
func withMTimes(t *testing.T, job Job, src string) Job {
	t.Helper()
	var d map[string]interface{}
	require.NoError(t, bencode.Unmarshal(job.MetaInfo.InfoBytes, &d))
	for _, f := range d["files"].([]interface{}) {
		m := f.(map[string]interface{})
		var parts []string
		for _, p := range m["path"].([]interface{}) {
			parts = append(parts, p.(string))
		}
		fi, err := os.Stat(filepath.Join(append([]string{src}, parts...)...))
		require.NoError(t, err)
		if fi.Size() > 0 {
			m["vnet_mtime_ns"] = fi.ModTime().UnixNano()
		}
	}
	b, err := bencode.Marshal(d)
	require.NoError(t, err)
	mi := *job.MetaInfo
	mi.InfoBytes = b
	job.MetaInfo = &mi
	return job
}

// Riot ghi giờ sửa của từng tệp (tới 100 ns) trong cơ sở dữ liệu vá chụp trên master. Tệp ở quán mang giờ tải nên LMHT
// đòi Repair trên mọi máy trạm. Tải xong, quán phải có đúng giờ sửa như master.
func TestSetFileTimes_MatchesMasterAfterInstall(t *testing.T) {
	masterRoot := t.TempDir()
	src := filepath.Join(masterRoot, "Riot Games")
	client := filepath.Join(src, "League of Legends", "LeagueClient.exe")
	data := filepath.Join(src, "League of Legends", "Game", "DATA", "Ahri.vi_VN.wad.client")
	writeFile(t, client, randomBytes(t, 300<<10))
	writeFile(t, data, randomBytes(t, 700<<10))
	writeFile(t, filepath.Join(src, "empty.txt"), nil)
	tClient := time.Date(2026, 11, 7, 5, 19, 16, 267086900, time.UTC)
	tData := time.Date(2026, 10, 22, 7, 33, 19, 227802800, time.UTC)
	require.NoError(t, os.Chtimes(client, tClient, tClient))
	require.NoError(t, os.Chtimes(data, tData, tData))

	srv := httptest.NewServer(&countingSeed{root: masterRoot})
	defer srv.Close()
	job := withMTimes(t, publish(t, src), src)
	job.Dest, job.Webseeds = filepath.Join(t.TempDir(), "Games", "Riot Games"), []string{srv.URL + "/"}

	e := newTestEngine(t)
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	require.NoError(t, e.Install(ctx, job))
	e.Remove(job.Name)

	mtime := func(p string) time.Time {
		fi, err := os.Stat(p)
		require.NoError(t, err)
		return fi.ModTime()
	}
	rel := func(p string) string { return filepath.Join(job.Dest, strings.TrimPrefix(p, src)) }
	assert.False(t, mtime(rel(client)).Equal(tClient), "chưa đặt thì là giờ tải")

	n, err := SetFileTimes(job.MetaInfo, job.Dest)
	require.NoError(t, err)
	assert.Equal(t, 2, n, "tệp rỗng không có giờ sửa")
	assert.Equal(t, tClient.UnixNano(), mtime(rel(client)).UnixNano())
	assert.Equal(t, tData.UnixNano(), mtime(rel(data)).UnixNano())
	assertSameTree(t, src, job.Dest)
}

// Torrent của master cũ không có giờ sửa: không đụng tệp nào, không lỗi.
func TestSetFileTimes_OldTorrentLeavesFilesAlone(t *testing.T) {
	src := filepath.Join(t.TempDir(), "Game")
	writeFile(t, filepath.Join(src, "a.bin"), []byte("abc"))
	job := publish(t, src)
	before, err := os.Stat(filepath.Join(src, "a.bin"))
	require.NoError(t, err)
	n, err := SetFileTimes(job.MetaInfo, src)
	require.NoError(t, err)
	assert.Equal(t, 0, n)
	after, err := os.Stat(filepath.Join(src, "a.bin"))
	require.NoError(t, err)
	assert.Equal(t, before.ModTime(), after.ModTime())
}
