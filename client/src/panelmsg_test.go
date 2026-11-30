package main

import "testing"

func TestLenhChoThanh(t *testing.T) {
	cases := []struct {
		args []string
		want string
	}{
		{[]string{`C:\VNET\vnet-client.exe`, "--dock", "line:192.168.1.3"}, "line:192.168.1.3"},
		{[]string{"vnet-client.exe", "--dock=redock"}, "redock"},
		{[]string{"vnet-client.exe", "--open", "games"}, ""},
		{[]string{"vnet-client.exe", "--dock"}, ""},
	}
	for _, c := range cases {
		if got := lenhChoThanh(c.args); got != c.want {
			t.Errorf("lenhChoThanh(%q) = %q, mong %q", c.args, got, c.want)
		}
	}
}

// Ô Màn hình & chuột chạy ở cửa sổ phụ (tiến trình khác, bị giết lúc hết phiên): thanh
// chính nhớ mốc lúc mở ô, và lần khoá máy/đăng xuất sau trả màn hình về mốc đó.
func TestDisplayTheoDoi_TraVeMocKhiCuaSoPhuDoi(t *testing.T) {
	r := newDisplayRig()
	r.ctl.theoDoi()
	r.screen.cur.DisplayMode = modeA // cửa sổ phụ đổi độ phân giải
	r.screen.speed = 3               // và tốc độ chuột
	if changed, err := r.ctl.resetIfTouched(nil); err != nil || !changed {
		t.Fatalf("reset = %v, %v; mong trả về mốc", changed, err)
	}
	if r.screen.cur.DisplayMode != modeGoc || r.screen.speed != 10 {
		t.Errorf("sau reset: %v chuột %d, mong %v chuột 10", r.screen.cur.DisplayMode, r.screen.speed, modeGoc)
	}

	// Mở ô mà không đổi gì: khoá máy không ghi gì.
	r = newDisplayRig()
	r.ctl.theoDoi()
	if changed, err := r.ctl.resetIfTouched(nil); err != nil || changed || r.screen.writes() != 0 {
		t.Errorf("chỉ mở ô: reset = %v, %v, ghi %d", changed, err, r.screen.writes())
	}
}
