package gameupdate

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// mergeFixture: hai gói Riot ở quán, mỗi gói một bản chụp do master 0.1.35 làm.
func mergeFixture(t *testing.T) (root string, srcs []RiotSnapshot) {
	t.Helper()
	root = t.TempDir()
	pkg := func(name, master string, files map[string]string) RiotSnapshot {
		dir := filepath.Join(root, name, "_vnet", "ProgramData", "Riot Games")
		writeFile(t, filepath.Join(root, name, "_vnet", MasterDirRecord), []byte(master))
		for rel, data := range files {
			writeFile(t, filepath.Join(dir, filepath.FromSlash(rel)), []byte(data))
		}
		return RiotSnapshot{Dir: dir, WorkstationDir: `E:\Games\` + name}
	}
	srcs = []RiotSnapshot{
		pkg("Lien Minh Huyen Thoai", `D:\Lien Minh Huyen Thoai`, map[string]string{
			"RiotClientInstalls.json":                         `{"rc_default": "D:/Lien Minh Huyen Thoai/Riot Client/RiotClientServices.exe"}`,
			"Metadata/Riot Client/Riot Client.ok":             "rc",
			"Metadata/league_of_legends.live/lol.yaml":        "p: \"D:/Lien Minh Huyen Thoai/League of Legends\"\n",
			"Metadata/teamfighttactics.live/tft.yaml":         "p: 'D:\\Lien Minh Huyen Thoai\\Teamfight Tactics\\Live'\n",
			"Metadata/bacon.live/bacon.live.preview.manifest": "lol-preview",
		}),
		pkg("VALORANT", `D:\VALORANT`, map[string]string{
			"RiotClientInstalls.json":                         `{"rc_default": "D:/VALORANT/Riot Client/RiotClientServices.exe"}`,
			"Metadata/Riot Client/Riot Client.ok":             "rc-val",
			"Metadata/valorant.live/valorant.live.ok":         "val",
			"Metadata/bacon.live/bacon.live.preview.manifest": "val-preview",
		}),
	}
	return root, srcs
}

func mergedState(t *testing.T, dst string) map[string]string {
	t.Helper()
	out := map[string]string{}
	require.NoError(t, filepath.WalkDir(dst, func(p string, d os.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		b, err := os.ReadFile(p)
		rel, _ := filepath.Rel(dst, p)
		out[filepath.ToSlash(rel)] = string(b)
		return err
	}))
	return out
}

func TestMergeRiotSnapshots(t *testing.T) {
	root, srcs := mergeFixture(t)
	dst := filepath.Join(root, ".vnet-riot", "_vnet", "ProgramData", "Riot Games")
	n, err := MergeRiotSnapshots(root, dst, srcs)
	require.NoError(t, err)
	assert.Equal(t, 6, n)
	assert.Equal(t, map[string]string{
		"RiotClientInstalls.json":                         `{"rc_default": "E:/Games/Lien Minh Huyen Thoai/Riot Client/RiotClientServices.exe"}`,
		"Metadata/Riot Client/Riot Client.ok":             "rc",
		"Metadata/league_of_legends.live/lol.yaml":        "p: \"E:/Games/Lien Minh Huyen Thoai/League of Legends\"\n",
		"Metadata/teamfighttactics.live/tft.yaml":         "p: 'E:\\Games\\Lien Minh Huyen Thoai\\Teamfight Tactics\\Live'\n",
		"Metadata/bacon.live/bacon.live.preview.manifest": "lol-preview",
		"Metadata/valorant.live/valorant.live.ok":         "val",
	}, mergedState(t, dst), "mỗi mục lấy từ gói đầu tiên có nó")

	fi, err := os.Stat(filepath.Join(dst, "RiotClientInstalls.json"))
	require.NoError(t, err)
	n, err = MergeRiotSnapshots(root, dst, srcs)
	require.NoError(t, err)
	assert.Zero(t, n, "không đổi gì thì không ghi lại (máy trạm so giờ sửa)")
	again, err := os.Stat(filepath.Join(dst, "RiotClientInstalls.json"))
	require.NoError(t, err)
	assert.Equal(t, fi.ModTime(), again.ModTime())

	// Quán bỏ gói VALORANT: sản phẩm của nó rời bản gộp.
	n, err = MergeRiotSnapshots(root, dst, srcs[:1])
	require.NoError(t, err)
	assert.Equal(t, 1, n)
	assert.NotContains(t, mergedState(t, dst), "Metadata/valorant.live/valorant.live.ok")

	// Đảo thứ tự: Riot Client và mục chung lấy từ VALORANT.
	_, err = MergeRiotSnapshots(root, dst, []RiotSnapshot{srcs[1], srcs[0]})
	require.NoError(t, err)
	st := mergedState(t, dst)
	assert.Equal(t, "rc-val", st["Metadata/Riot Client/Riot Client.ok"])
	assert.Equal(t, `{"rc_default": "E:/Games/VALORANT/Riot Client/RiotClientServices.exe"}`, st["RiotClientInstalls.json"])
	assert.Contains(t, st, "Metadata/league_of_legends.live/lol.yaml")
}

func TestMergeRiotSnapshots_Refusals(t *testing.T) {
	t.Run("bản ghi master hỏng", func(t *testing.T) {
		root, srcs := mergeFixture(t)
		writeFile(t, filepath.Join(root, "VALORANT", "_vnet", MasterDirRecord), []byte("D:"))
		_, err := MergeRiotSnapshots(root, filepath.Join(root, ".vnet-riot", "_vnet", "ProgramData", "Riot Games"), srcs)
		require.Error(t, err)
		assert.Contains(t, err.Error(), "không hợp lệ")
	})
	t.Run("không có bản ghi: chép nguyên văn", func(t *testing.T) {
		root, srcs := mergeFixture(t)
		require.NoError(t, os.Remove(filepath.Join(root, "Lien Minh Huyen Thoai", "_vnet", MasterDirRecord)))
		dst := filepath.Join(root, ".vnet-riot", "_vnet", "ProgramData", "Riot Games")
		_, err := MergeRiotSnapshots(root, dst, srcs)
		require.NoError(t, err)
		assert.Contains(t, mergedState(t, dst)["RiotClientInstalls.json"], "D:/Lien Minh Huyen Thoai")
	})
	t.Run("thư mục gộp là liên kết", func(t *testing.T) {
		root, srcs := mergeFixture(t)
		require.NoError(t, os.MkdirAll(filepath.Join(root, ".vnet-riot"), 0o755))
		if err := os.Symlink(t.TempDir(), filepath.Join(root, ".vnet-riot", "_vnet")); err != nil {
			t.Skipf("không tạo được liên kết: %v", err)
		}
		_, err := MergeRiotSnapshots(root, filepath.Join(root, ".vnet-riot", "_vnet", "ProgramData", "Riot Games"), srcs)
		require.Error(t, err)
	})
	t.Run("bản chụp là liên kết", func(t *testing.T) {
		root, srcs := mergeFixture(t)
		link := filepath.Join(root, "link-snap")
		if err := os.Symlink(srcs[1].Dir, link); err != nil {
			t.Skipf("không tạo được liên kết: %v", err)
		}
		srcs[1].Dir = link
		_, err := MergeRiotSnapshots(root, filepath.Join(root, ".vnet-riot", "_vnet", "ProgramData", "Riot Games"), srcs)
		require.Error(t, err)
	})
}
