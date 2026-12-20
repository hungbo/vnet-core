package main

import (
	"archive/zip"
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestCheckBuild(t *testing.T) {
	path := "github.com/vnet/core/cmd/server"
	ok := func() map[string]string {
		return map[string]string{"GOOS": "windows", "GOARCH": "amd64", "-tags": "timetzdata", "-ldflags": "-s -w -X main.version=1.1.36"}
	}
	assert.NoError(t, checkBuild(path, ok(), "1.1.36"))
	assert.ErrorContains(t, checkBuild(path, ok(), "1.1.3"), "không mang số bản")
	assert.ErrorContains(t, checkBuild("github.com/vnet/core/cmd/migrate", ok(), "1.1.36"), "không phải máy chủ")

	for key, val := range map[string]string{
		"GOOS":     "linux",
		"-tags":    "",
		"-ldflags": "-X main.version=1.1.36 -X github.com/vnet/core/internal/serverupdate.testKey=ssh-ed25519_AAAA",
	} {
		set := ok()
		set[key] = val
		assert.Error(t, checkBuild(path, set, "1.1.36"), key)
	}
}

func TestTagNotes(t *testing.T) {
	assert.Equal(t, "", tagNotes("server 1.1.36"))
	assert.Equal(t, "- Tự cập nhật máy chủ\n- Sửa lỗi QR",
		tagNotes("server 1.1.36\r\n\r\n- Tự cập nhật máy chủ  \r\n- Sửa lỗi QR\r\n\r\nCo-Authored-By: ai đó <a@b>\r\n"))
}

func TestCheckSums(t *testing.T) {
	p := filepath.Join(t.TempDir(), "vnet-server-1.1.36.zip")
	require.NoError(t, os.WriteFile(p, []byte("abc"), 0o600))
	const abc = "ba7816bf8f01cfea414140de5dae2223b00361a396177a9cb410ff61f20015ad"
	assert.NoError(t, checkSums(p, "00  khac.exe\n"+abc+"  vnet-server-1.1.36.zip\n"))
	assert.ErrorContains(t, checkSums(p, "00  vnet-server-1.1.36.zip\n"), "SHA256SUMS.txt ghi 00")
	assert.ErrorContains(t, checkSums(p, abc+"  khac.zip\n"), "không có dòng nào")
}

func TestInspectPackage_TuChoiZipLa(t *testing.T) {
	p := filepath.Join(t.TempDir(), "a.zip")
	f, err := os.Create(p)
	require.NoError(t, err)
	zw := zip.NewWriter(f)
	for _, n := range []string{"vnet-server.exe", "la.dll"} {
		_, err := zw.Create(n)
		require.NoError(t, err)
	}
	require.NoError(t, zw.Close())
	require.NoError(t, f.Close())
	_, err = inspectPackage(p, "1.1.36")
	assert.ErrorContains(t, err, "đúng một tệp")
}
