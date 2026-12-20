package main

import "testing"

// Bảng "Xem ứng dụng" chỉ giữ tên có cửa sổ; Số và RAM vẫn là của mọi tiến trình cùng tên, và giữ thứ tự RAM giảm dần.
func TestLocUngDung(t *testing.T) {
	all := []procInfo{
		{Name: "chrome.exe", Count: 12, RAMMB: 900},
		{Name: "svchost.exe", Count: 80, RAMMB: 700},
		{Name: "LeagueClient.exe", Count: 3, RAMMB: 500},
		{Name: "Zalo.exe", Count: 4, RAMMB: 300},
		{Name: "RtkAudUService64.exe", Count: 1, RAMMB: 10},
	}
	apps := []openApp{{1, "chrome.exe"}, {2, "Zalo.exe"}, {3, "leagueclient.exe"}, {4, "game-vua-tat.exe"}}
	got := locUngDung(apps, all)
	want := []string{"chrome.exe", "LeagueClient.exe", "Zalo.exe"}
	if len(got) != len(want) {
		t.Fatalf("được %v, muốn %v", got, want)
	}
	for i, w := range want {
		if got[i].Name != w {
			t.Errorf("dòng %d = %s, muốn %s", i, got[i].Name, w)
		}
	}
	if got[0].Count != 12 || got[0].RAMMB != 900 {
		t.Errorf("chrome phải giữ số/RAM của mọi tiến trình cùng tên: %+v", got[0])
	}
}

func TestKhongDuocTat(t *testing.T) {
	for _, n := range []string{"", "explorer.exe", "svchost", "vnet-client.exe", "dwm"} {
		if !khongDuocTat(n) {
			t.Errorf("%q phải bị cấm tắt", n)
		}
	}
	for _, n := range []string{"chrome.exe", "Zalo.exe", "LeagueClient.exe"} {
		if khongDuocTat(n) {
			t.Errorf("%q phải tắt được", n)
		}
	}
	if tatVaCho("explorer.exe", 0) != -1 {
		t.Error("tatVaCho phải từ chối tên bị cấm")
	}
}
