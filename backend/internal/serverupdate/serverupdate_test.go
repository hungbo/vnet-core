package serverupdate

import (
	"archive/zip"
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// signer ký bằng ssh-keygen thật: thứ cần kiểm là định dạng mà chủ quán sẽ tạo ra, không phải bản tự viết lại.
type signer struct {
	t   *testing.T
	key string
	pub string
}

func newSigner(t *testing.T) *signer {
	t.Helper()
	if _, err := exec.LookPath("ssh-keygen"); err != nil {
		t.Skip("máy này không có ssh-keygen")
	}
	key := filepath.Join(t.TempDir(), "khoa")
	out, err := exec.Command("ssh-keygen", "-q", "-t", "ed25519", "-N", "", "-C", "khoa thu", "-f", key).CombinedOutput()
	require.NoError(t, err, string(out))
	pub, err := os.ReadFile(key + ".pub")
	require.NoError(t, err)
	return &signer{t: t, key: key, pub: strings.TrimSpace(string(pub))}
}

func (s *signer) signNS(data []byte, ns string) []byte {
	s.t.Helper()
	cmd := exec.Command("ssh-keygen", "-q", "-Y", "sign", "-n", ns, "-f", s.key)
	cmd.Stdin = bytes.NewReader(data)
	out, err := cmd.Output()
	require.NoError(s.t, err)
	return out
}

func (s *signer) sign(data []byte) []byte { return s.signNS(data, SignNamespace) }

func TestVerifySSHSig(t *testing.T) {
	chu, duPhong, la := newSigner(t), newSigner(t), newSigner(t)
	trusted := []string{chu.pub, duPhong.pub}
	data := []byte(`{"v":1,"version":"1.1.36"}`)

	assert.NoError(t, VerifySSHSig(data, chu.sign(data), trusted))
	assert.NoError(t, VerifySSHSig(data, duPhong.sign(data), trusted), "khoá dự phòng")
	crlf := bytes.ReplaceAll(chu.sign(data), []byte("\n"), []byte("\r\n"))
	assert.NoError(t, VerifySSHSig(data, crlf, trusted))

	assert.ErrorContains(t, VerifySSHSig(data, la.sign(data), trusted), "không phải của chủ VNET")
	assert.ErrorContains(t, VerifySSHSig(data, chu.signNS(data, "git"), trusted), "việc khác")
	assert.ErrorIs(t, VerifySSHSig(data, chu.sign(data), nil), ErrNoKey)

	sua := bytes.Replace(data, []byte("1.1.36"), []byte("1.1.37"), 1)
	assert.ErrorContains(t, VerifySSHSig(sua, chu.sign(data), trusted), "không khớp nội dung")

	// Cắt cụt ở mọi vị trí, hay đổi một byte bất kỳ trong phần nhị phân: luôn bị từ chối, không bao giờ panic.
	blob, err := unarmor(chu.sign(data))
	require.NoError(t, err)
	for i := range blob {
		assert.Error(t, VerifySSHSig(data, armor(blob[:i]), trusted), "cắt ở %d", i)
		hong := bytes.Clone(blob)
		hong[i] ^= 1
		assert.Error(t, VerifySSHSig(data, armor(hong), trusted), "đổi byte %d", i)
	}
	for _, rac := range []string{"", "abc", "-----BEGIN SSH SIGNATURE-----\n!!!\n-----END SSH SIGNATURE-----"} {
		assert.Error(t, VerifySSHSig(data, []byte(rac), trusted))
	}
}

func TestCompareVersions(t *testing.T) {
	assert.Equal(t, 1, CompareVersions("1.1.10", "1.1.9"))
	assert.Equal(t, -1, CompareVersions("1.9.0", "1.10.0"))
	assert.Equal(t, 0, CompareVersions("1.1.34", "1.1.34"))
	for _, v := range []string{"dev", "1.1", "1.1.34-thu", "v1.1.34", "1.1.034", "1.1.34 ", ""} {
		assert.False(t, ValidVersion(v), v)
	}
}

// fakeGitHub dựng danh sách Release và các tệp của nó.
type fakeGitHub struct {
	t        *testing.T
	srv      *httptest.Server
	releases []release
	files    map[string][]byte
	status   map[string]int
}

func newFakeGitHub(t *testing.T) *fakeGitHub {
	g := &fakeGitHub{t: t, files: map[string][]byte{}, status: map[string]int{}}
	g.srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if code := g.status[r.URL.Path]; code != 0 {
			w.WriteHeader(code)
			return
		}
		if r.URL.Path == "/releases" {
			_ = json.NewEncoder(w).Encode(g.releases)
			return
		}
		b, ok := g.files[r.URL.Path]
		if !ok {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		_, _ = w.Write(b)
	}))
	t.Cleanup(g.srv.Close)
	return g
}

func (g *fakeGitHub) add(tag string, files map[string][]byte) {
	r := release{TagName: tag, HTMLURL: g.srv.URL + "/" + tag}
	for name, b := range files {
		g.files["/"+tag+"/"+name] = b
		r.Assets = append(r.Assets, asset{Name: name, URL: g.srv.URL + "/" + tag + "/" + name})
	}
	g.releases = append(g.releases, r)
}

func hexSum(b []byte) string {
	s := sha256.Sum256(b)
	return hex.EncodeToString(s[:])
}

func zipWith(t *testing.T, name string, content []byte) []byte {
	t.Helper()
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	w, err := zw.Create(name)
	require.NoError(t, err)
	_, err = w.Write(content)
	require.NoError(t, err)
	require.NoError(t, zw.Close())
	return buf.Bytes()
}

func manifestFor(version, minFrom string, exe, pkg []byte) Manifest {
	return Manifest{V: 1, Version: version, File: PackageName(version), Size: int64(len(pkg)), SHA256: hexSum(pkg),
		ExeSHA256: hexSum(exe), MinFrom: minFrom, Notes: "Có gì mới ở " + version, SignedAt: "2026-12-21T01:00:00Z"}
}

// signed là bộ tệp của một Release đã ký đúng.
func signed(t *testing.T, s *signer, version, minFrom string) map[string][]byte {
	t.Helper()
	exe := []byte("exe " + version)
	pkg := zipWith(t, ExeName, exe)
	data, err := json.Marshal(manifestFor(version, minFrom, exe, pkg))
	require.NoError(t, err)
	return map[string][]byte{PackageName(version): pkg, ManifestName: data, SignatureName: s.sign(data),
		SetupName(version): []byte("setup")}
}

func (g *fakeGitHub) client(s *signer) *Client {
	return &Client{Feed: g.srv.URL + "/releases", Keys: []string{s.pub}, HTTP: g.srv.Client()}
}

func TestLatest_ChonBanMoiNhatDaKy(t *testing.T) {
	chu, la := newSigner(t), newSigner(t)
	g := newFakeGitHub(t)
	g.add("client-9.9.9", signed(t, chu, "9.9.9", "1.0.0"))
	g.add("server-1.1.9", signed(t, chu, "1.1.9", "1.0.0"))
	g.add("server-1.1.36", signed(t, chu, "1.1.36", "1.1.35"))
	g.add("server-1.1.35", signed(t, chu, "1.1.35", "1.1.35"))
	// Ba bản cao hơn nhưng không được tính: chưa ký, người lạ ký, và bản kê của 1.1.9 chép sang.
	chuaKy := signed(t, chu, "1.1.40", "1.1.35")
	delete(chuaKy, SignatureName)
	g.add("server-1.1.40", chuaKy)
	g.add("server-1.1.39", signed(t, la, "1.1.39", "1.1.35"))
	chep := signed(t, chu, "1.1.38", "1.1.35")
	cu := signed(t, chu, "1.1.9", "1.0.0")
	chep[ManifestName], chep[SignatureName] = cu[ManifestName], cu[SignatureName]
	g.add("server-1.1.38", chep)
	g.add("server-ban-thu", signed(t, chu, "1.1.50", "1.1.35"))
	c := g.client(chu)

	a, err := c.Latest(context.Background(), "1.1.35")
	require.NoError(t, err)
	require.NotNil(t, a)
	assert.Equal(t, "1.1.36", a.Version)
	assert.False(t, a.NeedsInstaller)
	assert.Equal(t, "Có gì mới ở 1.1.36", a.Notes)
	assert.True(t, strings.HasSuffix(a.SetupURL, "/vnet-server-setup-1.1.36.exe"), a.SetupURL)

	a, err = c.Latest(context.Background(), "1.1.34")
	require.NoError(t, err)
	assert.Equal(t, "1.1.36", a.Version)
	assert.True(t, a.NeedsInstaller, "1.1.34 thấp hơn min_from 1.1.35")

	a, err = c.Latest(context.Background(), "1.1.36")
	require.NoError(t, err)
	assert.Nil(t, a, "đang ở bản mới nhất")

	_, err = c.Latest(context.Background(), "dev")
	assert.ErrorContains(t, err, "bản dựng riêng")
	c.Keys = nil
	_, err = c.Latest(context.Background(), "1.1.35")
	assert.ErrorIs(t, err, ErrNoKey)
}

// Mất mạng giữa chừng thì phải báo lỗi, không được âm thầm mời bản thấp hơn.
func TestLatest_LoiMangKhongTutXuongBanThapHon(t *testing.T) {
	chu := newSigner(t)
	g := newFakeGitHub(t)
	g.add("server-1.1.36", signed(t, chu, "1.1.36", "1.1.35"))
	g.add("server-1.1.37", signed(t, chu, "1.1.37", "1.1.35"))
	g.status["/server-1.1.37/update.json.sig"] = http.StatusBadGateway
	_, err := g.client(chu).Latest(context.Background(), "1.1.35")
	assert.ErrorContains(t, err, "502")

	g.status["/releases"] = http.StatusForbidden
	_, err = g.client(chu).Latest(context.Background(), "1.1.35")
	assert.ErrorContains(t, err, "giới hạn số lượt")
}

func TestManifestCheck(t *testing.T) {
	ok := manifestFor("1.1.36", "1.1.35", []byte("a"), []byte("b"))
	require.NoError(t, ok.Check())
	for ten, sua := range map[string]func(*Manifest){
		"phiên bản bản kê":     func(m *Manifest) { m.V = 2 },
		"số bản":               func(m *Manifest) { m.Version = "1.1" },
		"min_from rỗng":        func(m *Manifest) { m.MinFrom = "" },
		"min_from cao hơn":     func(m *Manifest) { m.MinFrom = "1.1.37" },
		"tên tệp có đường dẫn": func(m *Manifest) { m.File = "../vnet-server-1.1.36.zip" },
		"dung lượng 0":         func(m *Manifest) { m.Size = 0 },
		"băm ngắn":             func(m *Manifest) { m.SHA256 = "ab" },
		"băm exe thiếu":        func(m *Manifest) { m.ExeSHA256 = "" },
	} {
		m := ok
		sua(&m)
		assert.Error(t, m.Check(), ten)
	}
}

func TestDownload(t *testing.T) {
	chu := newSigner(t)
	g := newFakeGitHub(t)
	g.add("server-1.1.36", signed(t, chu, "1.1.36", "1.1.35"))
	c := g.client(chu)
	a, err := c.Latest(context.Background(), "1.1.35")
	require.NoError(t, err)

	dir := filepath.Join(t.TempDir(), "update")
	var last int64
	exe, err := c.Download(context.Background(), a, dir, func(n int64) { last = n })
	require.NoError(t, err)
	b, err := os.ReadFile(exe)
	require.NoError(t, err)
	assert.Equal(t, "exe 1.1.36", string(b))
	assert.Equal(t, a.Size, last)
	conLai, _ := filepath.Glob(filepath.Join(dir, "*"))
	assert.Equal(t, []string{exe}, conLai, "zip và tệp .part phải được dọn")

	// Zip bị tráo, cụt, dài hơn khai báo, hay đúng băm mà ruột khác: không để lại tệp nào.
	goc := g.files["/server-1.1.36/vnet-server-1.1.36.zip"]
	traoExe := zipWith(t, ExeName, []byte("mã độc"))
	saiTen := zipWith(t, "../"+ExeName, []byte("exe 1.1.36"))
	for ten, tc := range map[string]struct {
		body []byte
		sua  func(*Available)
	}{
		"đổi một byte": {append([]byte{goc[0] ^ 1}, goc[1:]...), nil},
		"cụt":          {goc[:len(goc)-3], nil},
		"dài hơn":      {append(bytes.Clone(goc), 0), nil},
		"exe bị tráo":  {traoExe, func(a *Available) { a.Size, a.SHA256 = int64(len(traoExe)), hexSum(traoExe) }},
		"tên có ../":   {saiTen, func(a *Available) { a.Size, a.SHA256 = int64(len(saiTen)), hexSum(saiTen) }},
	} {
		g.files["/server-1.1.36/vnet-server-1.1.36.zip"] = tc.body
		b := *a
		if tc.sua != nil {
			tc.sua(&b)
		}
		d := filepath.Join(t.TempDir(), "update")
		_, err := c.Download(context.Background(), &b, d, nil)
		assert.Error(t, err, ten)
		conLai, _ := filepath.Glob(filepath.Join(d, "*"))
		assert.Empty(t, conLai, ten)
	}
}

func TestKhongTutXuongHTTP(t *testing.T) {
	tu, _ := http.NewRequest(http.MethodGet, "https://github.com/a", nil)
	sang, _ := http.NewRequest(http.MethodGet, "http://xau.example/a", nil)
	assert.Error(t, onlyHTTPS(sang, []*http.Request{tu}))
	ok, _ := http.NewRequest(http.MethodGet, "https://release-assets.githubusercontent.com/a", nil)
	assert.NoError(t, onlyHTTPS(ok, []*http.Request{tu}))
}

// Khoá công khai chủ quán dán vào keys.go phải đọc được; dán nhầm khoá riêng hay thiếu chữ là hỏng cả chuỗi phát hành.
func TestPublicKeysHopLe(t *testing.T) {
	for _, k := range publicKeys {
		_, err := publicKeyBlob(k)
		assert.NoError(t, err, k)
	}
	assert.Empty(t, testKey)
	assert.Empty(t, testFeed)
}

func armor(blob []byte) []byte {
	return []byte("-----BEGIN SSH SIGNATURE-----\n" + base64.StdEncoding.EncodeToString(blob) + "\n-----END SSH SIGNATURE-----\n")
}
