package gameupdate

import (
	"context"
	"net/http"
	"net/http/httptest"
	"net/url"
	"path/filepath"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// treatLoopbackAsLAN cho máy httptest (127.0.0.1) làm webseed "trong LAN" trong một bài kiểm.
func treatLoopbackAsLAN(t *testing.T) {
	t.Helper()
	old := isPrivateWebseed
	isPrivateWebseed = func(string) bool { return true }
	t.Cleanup(func() { isPrivateWebseed = old })
}

func TestIsPrivateWebseed(t *testing.T) {
	for raw, want := range map[string]bool{
		"http://192.168.1.26:19980/seed/tok/":           true,
		"http://10.0.0.5/seed/tok/":                     true,
		"http://172.16.4.1:8080/seed/tok/":              true,
		"http://[fd00::1]:19980/seed/tok/":              true,
		"http://172.32.0.1/seed/tok/":                   false, // ngoài 172.16/12
		"https://game-master.hl-itsolution.com/seed/x/": false, // tên miền: đường qua Internet
		"http://103.153.221.250:19980/seed/tok/":        false,
		"http://127.0.0.1:19980/seed/tok/":              false,
		"://hỏng":                                       false,
	} {
		assert.Equal(t, want, isPrivateWebseed(raw), raw)
	}
}

func TestProbeWebseed(t *testing.T) {
	masterRoot := t.TempDir()
	src := filepath.Join(masterRoot, "Riot Games")
	writeFile(t, filepath.Join(src, "0 rỗng.txt"), nil) // tệp rỗng bị bỏ qua, thử tệp kế
	writeFile(t, filepath.Join(src, "sub dir", "a b+c#.bin"), randomBytes(t, 64<<10))
	info, err := publish(t, src).MetaInfo.UnmarshalInfo()
	require.NoError(t, err)

	good := httptest.NewServer(&countingSeed{root: masterRoot})
	defer good.Close()
	assert.True(t, probeWebseed(context.Background(), good.URL+"/", &info), "đúng tệp, đúng cỡ, tên có dấu cách, + và #")
	assert.False(t, probeWebseed(context.Background(), good.URL, &info), "URL không kết thúc bằng / thì không phải gốc BEP19")

	// Máy khác cùng địa chỉ: có thư mục cùng tên nhưng tệp khác cỡ, hoặc không có gì.
	otherRoot := t.TempDir()
	writeFile(t, filepath.Join(otherRoot, "Riot Games", "sub dir", "a b+c#.bin"), randomBytes(t, 1000))
	other := httptest.NewServer(&countingSeed{root: otherRoot})
	defer other.Close()
	assert.False(t, probeWebseed(context.Background(), other.URL+"/", &info), "sai cỡ")
	empty := httptest.NewServer(&countingSeed{root: t.TempDir()})
	defer empty.Close()
	assert.False(t, probeWebseed(context.Background(), empty.URL+"/", &info), "404")

	ctx, cancel := context.WithTimeout(context.Background(), 300*time.Millisecond)
	defer cancel()
	start := time.Now()
	assert.False(t, probeWebseed(ctx, hangServer(t).URL+"/", &info), "không trả lời")
	assert.Less(t, time.Since(start), 2*time.Second)
}

// Webseed trong LAN trả lời đúng: gắn ngay, không chờ WebseedDelay dù tracker không giới thiệu ai.
func TestInstall_LANWebseedAttachedFromTheStart(t *testing.T) {
	treatLoopbackAsLAN(t)
	masterRoot := t.TempDir()
	src := filepath.Join(masterRoot, "Game")
	writeFile(t, filepath.Join(src, "a.bin"), randomBytes(t, 3<<20))
	webseed := &countingSeed{root: masterRoot}
	ws := httptest.NewServer(http.StripPrefix("/seed/tok", webseed)) // URL thật của master có /seed/<token>/
	defer ws.Close()
	tr := newTestTracker(t)

	job := publish(t, src)
	job.Dest = filepath.Join(t.TempDir(), "Game")
	job.Trackers = []string{tr.url()}
	job.Webseeds = []string{ws.URL + "/seed/tok/"}
	job.WebseedDelay = time.Hour
	var fallbacks atomic.Int32
	job.OnWebseedFallback = func() { fallbacks.Add(1) }
	var lanHost atomic.Value
	job.OnLANWebseed = func(host string) { lanHost.Store(host) }

	e := newWebRTCEngine(t)
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	require.NoError(t, e.Install(ctx, job))
	assertSameTree(t, src, job.Dest)
	u, _ := url.Parse(ws.URL)
	assert.Equal(t, u.Host, lanHost.Load(), "báo tên máy:cổng, không báo URL có token")
	assert.Zero(t, fallbacks.Load(), "không phải đường dự phòng")
	assert.Greater(t, webseed.served.Load(), int64(0))
}

// Webseed trong LAN không trả lời: vẫn là đường dự phòng, chờ WebseedDelay như cũ.
func TestInstall_LANWebseedThatDoesNotAnswerStillWaits(t *testing.T) {
	treatLoopbackAsLAN(t)
	src := filepath.Join(t.TempDir(), "Game")
	writeFile(t, filepath.Join(src, "a.bin"), randomBytes(t, 1<<20))
	tr := newTestTracker(t)
	job := publish(t, src)
	job.Dest = filepath.Join(t.TempDir(), "Game")
	job.Trackers = []string{tr.url()}
	job.Webseeds = []string{hangServer(t).URL + "/"}
	job.WebseedDelay = time.Hour
	var lan atomic.Bool
	job.OnLANWebseed = func(string) { lan.Store(true) }

	e := newWebRTCEngine(t)
	ctx, cancel := context.WithTimeout(context.Background(), lanProbeTimeout+2*time.Second)
	defer cancel()
	require.ErrorIs(t, e.Install(ctx, job), context.DeadlineExceeded)
	assert.False(t, lan.Load())
}
