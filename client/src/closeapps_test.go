package main

import (
	"errors"
	"testing"
	"time"
)

func newTestClose(apps []openApp) (*closeAppsState, *[]uint32) {
	var killed []uint32
	return &closeAppsState{
		selfPID: 100, selfName: "vnet-client.exe",
		list: func() []openApp { return apps },
		terminate: func(a openApp) error {
			if a.Name == "cung-dau" {
				return errors.New("từ chối")
			}
			killed = append(killed, a.PID)
			return nil
		},
	}, &killed
}

func TestClosePress(t *testing.T) {
	apps := []openApp{{1, "explorer"}, {2, "chrome"}, {3, "cung-dau"}, {4, "discord"}, {100, "vnet-client"}, {5, "game"}}
	st, killed := newTestClose(apps)
	now := time.Now()
	on := clientPolicy{CloseHotkey: true, CloseExclude: "discord"}

	if n := st.press(clientPolicy{CloseHotkey: false}, false, now); n != 0 {
		t.Errorf("tắt tính năng mà vẫn đóng %d", n)
	}
	if n := st.press(on, true, now); n != 0 {
		t.Errorf("màn hình khoá mà vẫn đóng %d", n)
	}
	if n := st.press(on, false, now); n != 2 {
		t.Errorf("phải đóng chrome và game (cung-dau từ chối), đóng %d", n)
	}
	if !sameU32(*killed, []uint32{2, 5}) {
		t.Errorf("đã đóng PID %v", *killed)
	}
	// Bấm dồn trong thời gian chờ chỉ tính một lần.
	if n := st.press(on, false, now.Add(time.Second)); n != 0 {
		t.Errorf("bấm dồn mà đóng %d", n)
	}
	if n := st.press(on, false, now.Add(5*time.Second)); n != 2 {
		t.Errorf("hết thời gian chờ phải đóng lại, đóng %d", n)
	}
}

func sameU32(a, b []uint32) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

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
