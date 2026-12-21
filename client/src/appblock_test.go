package main

import (
	"reflect"
	"testing"

	"golang.org/x/text/unicode/norm"
)

// Danh sách chặn là cài đặt chung, đến nguyên khối trong chính sách: mỗi lần
// nhận là THAY toàn bộ, nên bỏ một tên khỏi cài đặt là máy trạm thôi chặn nó.
func TestAppBlocker_SetAllThayToanBo(t *testing.T) {
	b := newAppBlocker()

	b.setAll("Chrome.EXE,steam")
	if got := b.list(); len(got) != 2 || got[0] != "chrome" || got[1] != "steam" {
		t.Fatalf("danh sách = %v, mong [chrome steam]", got)
	}

	b.setAll("steam")
	if got := b.list(); len(got) != 1 || got[0] != "steam" {
		t.Fatalf("sau khi bỏ chrome = %v, mong [steam]", got)
	}

	b.setAll("")
	if got := b.list(); len(got) != 0 {
		t.Fatalf("chính sách rỗng mà còn chặn %v", got)
	}
}

// Chặn nhầm tiến trình hệ thống là treo máy của khách; chặn chính máy trạm là
// tự tắt mình. Máy chủ đã lọc, nhưng máy trạm vẫn phải tự bỏ qua chúng.
func TestAppBlocker_BoQuaTienTrinhHeThong(t *testing.T) {
	b := newAppBlocker()
	b.setAll(`explorer.exe,vnet-client,csrss,svchost.exe,winlogon,..\evil,zalo`)
	if got := b.list(); len(got) != 1 || got[0] != "zalo" {
		t.Errorf("danh sách = %v, mong chỉ [zalo]", got)
	}
}

// Tên có dấu cách, dấu cộng, chữ có dấu phải chặn được như mọi tên khác.
func TestAppBlocker_TenCoDauCach(t *testing.T) {
	b := newAppBlocker()
	b.setAll("league of legends,notepad++,riot client,trò chơi,memory compression")
	if got, want := b.list(), []string{"league of legends", "notepad++", "riot client", "trò chơi"}; !reflect.DeepEqual(got, want) {
		t.Fatalf("danh sách = %v, mong %v", got, want)
	}
	// So với tên tiến trình Windows báo về, kể cả chữ có dấu tổ hợp.
	for _, pname := range []string{"League of Legends.exe", "notepad++.exe", "Riot Client.EXE", "Trò Chơi.exe", norm.NFD.String("Trò Chơi.exe")} {
		if !b.names[chuanHoaTenApp(pname)] {
			t.Errorf("không khớp tiến trình %q", pname)
		}
	}
	for _, pname := range []string{"LeagueClient.exe", "notepad.exe", "Riot Client Services.exe"} {
		if b.names[chuanHoaTenApp(pname)] {
			t.Errorf("khớp nhầm %q", pname)
		}
	}
}

func TestSafeProcessName(t *testing.T) {
	for _, bad := range []string{"", ".exe", "..", `C:\\a.exe`, "a/b", "a*", "a?b", "x|y", "a\x00b", "a\u200bb", string(make([]rune, 101))} {
		if n, err := safeProcessName(bad); err == nil {
			t.Errorf("%q phải bị từ chối, ra %q", bad, n)
		}
	}
}
