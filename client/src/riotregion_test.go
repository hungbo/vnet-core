package main

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"gopkg.in/yaml.v3"
)

// Cài đặt Riot Client như Riot tự ghi trên máy trạm sạch lần mở đầu (thử MAY08 18/11/2026): mọi khoá nằm dưới install:,
// vùng NA ở cả globals lẫn localization, chưa có vùng VALORANT.
const riotSettingsNA = `install:
    globals:
        locale: "en_US"
        region: "NA"
    last-session-timestamp: null
    launcher_server.enabled: true
    lifecycle:
        enable_launch_on_computer_start_set_by_player: null
        enable_run_in_background_set_by_player: null
    localization:
        locale: "en_US"
        region: "NA"
    riot-client-app-command:
        upgraded: true
    telemetry:
        heartbeat_interval: 300
        installation_id: "AAAAAA=="
`

// riotMetaFixture dựng C:\ProgramData\Riot Games như bản chụp master sau khi client VNET chép (đường dẫn đã đổi sang ổ
// game máy trạm) và thư mục LMHT có system.yaml.
func riotMetaFixture(t *testing.T, valorantOk string) string {
	t.Helper()
	root := t.TempDir()
	lol := filepath.Join(root, "Games", "Riot Games", "League of Legends")
	meta := filepath.Join(root, "ProgramData", "Riot Games")
	write(t, filepath.Join(lol, "system.yaml"), "default_region: VN2\nregion_data:\n    VN2:\n        web_region: vn\n", time.Now())
	write(t, filepath.Join(meta, "Metadata", "league_of_legends.live", "league_of_legends.live.product_settings.yaml"),
		"product_dependency: \"teamfighttactics.live\"\nproduct_install_full_path: \""+filepath.ToSlash(lol)+"\"\n"+
			"settings:\n    locale: \"vi_VN\"\n", time.Now())
	write(t, filepath.Join(meta, "Metadata", "league_of_legends.live", "league_of_legends.live.ok"),
		"https://lol.secure.dyn.riotcdn.net/channels/public/releases/983C9681B4BF1079.manifest\nvi_VN\n", time.Now())
	write(t, filepath.Join(meta, "Metadata", "teamfighttactics.live", "teamfighttactics.live.ok"),
		"https://teamfighttactics.secure.dyn.riotcdn.net/channels/public/releases/BC4502343CEE3215.manifest\nen_US\nvideos_pc\n", time.Now())
	if valorantOk != "" {
		write(t, filepath.Join(meta, "Metadata", "valorant.live", "valorant.live.ok"), valorantOk, time.Now())
	}
	return meta
}

func TestReadRiotRegions(t *testing.T) {
	meta := riotMetaFixture(t, "https://valorant.secure.dyn.riotcdn.net/channels/public/releases/C63CEA38FDBDC2A5.manifest\r\nvi_VN\r\nap\r\n")
	if got := readRiotRegions(meta); got != (riotRegions{League: "VN2", Valorant: "ap"}) {
		t.Fatalf("readRiotRegions = %+v, muốn LMHT VN2, VALORANT ap", got)
	}
}

func TestReadRiotRegions_MissingOrBad(t *testing.T) {
	if got := readRiotRegions(t.TempDir()); got != (riotRegions{}) {
		t.Fatalf("không có metadata: %+v", got)
	}
	// Dòng 3 không phải mã vùng (như "videos_pc" của TFT) thì bỏ.
	meta := riotMetaFixture(t, "https://x/C63CEA38FDBDC2A5.manifest\nvi_VN\nvideos_pc\n")
	if got := readRiotRegions(meta); got != (riotRegions{League: "VN2"}) {
		t.Fatalf("VALORANT vùng hỏng: %+v", got)
	}
	// system.yaml mất: không đoán vùng LMHT.
	meta = riotMetaFixture(t, "")
	var ps struct {
		Path string `yaml:"product_install_full_path"`
	}
	if err := readYAML(filepath.Join(meta, "Metadata", "league_of_legends.live", "league_of_legends.live.product_settings.yaml"), &ps); err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(filepath.Join(filepath.FromSlash(ps.Path), "system.yaml")); err != nil {
		t.Fatal(err)
	}
	if got := readRiotRegions(meta); got != (riotRegions{}) {
		t.Fatalf("không có system.yaml: %+v", got)
	}
}

func readSettings(t *testing.T, p string) map[string]any {
	t.Helper()
	data, err := os.ReadFile(p)
	if err != nil {
		t.Fatal(err)
	}
	var m map[string]any
	if err := yaml.Unmarshal(data, &m); err != nil {
		t.Fatalf("Riot không đọc lại được tệp: %v\n%s", err, data)
	}
	return m
}

func dig(m map[string]any, path ...string) any {
	var v any = m
	for _, k := range path {
		mm, ok := v.(map[string]any)
		if !ok {
			return nil
		}
		v = mm[k]
	}
	return v
}

// Image máy trạm ghi vùng NA: đổi sang vùng của gói, giữ mọi khoá khác Riot đã ghi; chạy lại không ghi nữa.
func TestSetRiotClientRegions_FixesRegionKeepsTheRest(t *testing.T) {
	p := filepath.Join(t.TempDir(), "Config", "RiotClientSettings.yaml")
	write(t, p, riotSettingsNA, time.Now())

	changed, err := setRiotClientRegions(p, riotRegions{League: "VN2", Valorant: "ap"})
	if err != nil || !changed {
		t.Fatalf("lần đầu: changed=%v err=%v", changed, err)
	}
	m := readSettings(t, p)
	for _, c := range []struct {
		path []string
		want any
	}{
		{[]string{"install", "globals", "region"}, "VN2"},
		{[]string{"install", "localization", "region"}, "VN2"},
		{[]string{"install", "globals", "locale"}, "en_US"},
		{[]string{"install", "localization", "locale"}, "en_US"},
		{[]string{"install", "player-affinity", "product", "valorant", "live"}, "ap"},
		{[]string{"install", "launcher_server.enabled"}, true},
		{[]string{"install", "lifecycle", "enable_run_in_background_set_by_player"}, nil},
		{[]string{"install", "riot-client-app-command", "upgraded"}, true},
		{[]string{"install", "telemetry", "installation_id"}, "AAAAAA=="},
		{[]string{"install", "telemetry", "heartbeat_interval"}, 300},
	} {
		if got := dig(m, c.path...); got != c.want {
			t.Errorf("%v = %#v, muốn %#v", c.path, got, c.want)
		}
	}
	if _, ok := dig(m, "install").(map[string]any)["last-session-timestamp"]; !ok {
		t.Error("mất khoá install.last-session-timestamp")
	}
	if len(m) != 1 {
		t.Errorf("có khoá ngoài install: (Riot bỏ qua): %v", m)
	}

	before, _ := os.ReadFile(p)
	changed, err = setRiotClientRegions(p, riotRegions{League: "VN2", Valorant: "ap"})
	if err != nil || changed {
		t.Fatalf("lần hai: changed=%v err=%v", changed, err)
	}
	after, _ := os.ReadFile(p)
	if string(before) != string(after) {
		t.Fatal("đã đúng vùng mà vẫn ghi lại tệp")
	}
	if _, err := os.Stat(p + ".vnet-tmp"); !os.IsNotExist(err) {
		t.Fatal("còn sót tệp tạm")
	}
}

// Tài khoản Windows chưa từng mở Riot Client (image máy trạm): tạo tệp chỉ có vùng, dưới install:.
func TestSetRiotClientRegions_CreatesFile(t *testing.T) {
	p := filepath.Join(t.TempDir(), "Riot Games", "Riot Client", "Config", "RiotClientSettings.yaml")
	if changed, err := setRiotClientRegions(p, riotRegions{League: "VN2"}); err != nil || !changed {
		t.Fatalf("changed=%v err=%v", changed, err)
	}
	m := readSettings(t, p)
	if dig(m, "install", "globals", "region") != "VN2" || dig(m, "install", "localization", "region") != "VN2" ||
		dig(m, "install", "player-affinity") != nil || len(m) != 1 {
		t.Fatalf("tệp mới: %#v", m)
	}
}

// Không biết vùng nào (gói không có LMHT/VALORANT): không tạo, không đụng tệp.
func TestSetRiotClientRegions_NothingKnownNoWrite(t *testing.T) {
	p := filepath.Join(t.TempDir(), "RiotClientSettings.yaml")
	if changed, err := setRiotClientRegions(p, riotRegions{}); err != nil || changed {
		t.Fatalf("changed=%v err=%v", changed, err)
	}
	if _, err := os.Stat(p); !os.IsNotExist(err) {
		t.Fatal("đã tạo tệp khi không biết vùng")
	}
}

// Khoá cha rỗng (null) thì dựng bảng; khoá cha là chuỗi thì báo lỗi, không đè dữ liệu lạ.
func TestSetRiotClientRegions_NullAndOddParents(t *testing.T) {
	p := filepath.Join(t.TempDir(), "RiotClientSettings.yaml")
	write(t, p, "install:\n    localization:\n    player-affinity: null\n", time.Now())
	if changed, err := setRiotClientRegions(p, riotRegions{League: "VN2", Valorant: "ap"}); err != nil || !changed {
		t.Fatalf("changed=%v err=%v", changed, err)
	}
	m := readSettings(t, p)
	if dig(m, "install", "localization", "region") != "VN2" || dig(m, "install", "globals", "region") != "VN2" ||
		dig(m, "install", "player-affinity", "product", "valorant", "live") != "ap" {
		t.Fatalf("khoá null: %#v", m)
	}

	write(t, p, "install:\n    localization: \"en_US\"\n", time.Now())
	if _, err := setRiotClientRegions(p, riotRegions{League: "VN2"}); err == nil {
		t.Fatal("khoá cha là chuỗi mà không báo lỗi")
	}
	if data, _ := os.ReadFile(p); string(data) != "install:\n    localization: \"en_US\"\n" {
		t.Fatalf("đã đè tệp lạ: %q", data)
	}
}

func TestIsRiotClientLauncher(t *testing.T) {
	for exe, want := range map[string]bool{
		`E:\Games\Riot Games\Riot Client\RiotClientServices.exe`: true,
		`E:\Games\Riot Games\Riot Client\riotclientservices.EXE`: true,
		`E:/Games/Riot Games/Riot Client/RiotClientServices.exe`: true,
		`RiotClientServices.exe`:                                 true,
		`E:\Online Games\LMHT\KZ_LMHT.exe`:                       false,
		`E:\Games\x\RiotClientServices.exe.bak`:                  false,
		`E:\Games\Riot Games\Riot Client\Riot Client.exe`:        false,
	} {
		if got := isRiotClientLauncher(exe); got != want {
			t.Errorf("isRiotClientLauncher(%q) = %v, muốn %v", exe, got, want)
		}
	}
}
