package main

import (
	"errors"
	"reflect"
	"testing"
	"time"
)

func TestDanhSachDuongMang(t *testing.T) {
	got := danhSachDuongMang(" VNPT = 192.168.1.1 \r\nsai\nNgoài=8.8.8.8\nViettel=192.168.1.3\nTrùng=192.168.1.1\n" +
		"A=10.0.0.1\nB=10.0.0.2\nC=10.0.0.3\nD=10.0.0.4")
	want := []duongMang{
		{"VNPT", "192.168.1.1"}, {"Viettel", "192.168.1.3"}, {"A", "10.0.0.1"}, {"B", "10.0.0.2"}, {"C", "10.0.0.3"},
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("được %v", got)
	}
	if s := chuoiDuongMang(got[:2]); s != "VNPT=192.168.1.1\nViettel=192.168.1.3" {
		t.Errorf("chuỗi %q", s)
	}
	if p := normalizePolicy(clientPolicy{NetworkLines: "x\nVNPT = 192.168.1.1"}); p.NetworkLines != "VNPT=192.168.1.1" {
		t.Errorf("normalizePolicy giữ %q", p.NetworkLines)
	}
}

type gateGia struct {
	goi  []string
	hong map[string]bool
}

func (g *gateGia) apply(gw string) error {
	g.goi = append(g.goi, gw)
	if g.hong[gw] {
		return errors.New("route hỏng")
	}
	return nil
}

func TestDoiDuongMang_DongBo(t *testing.T) {
	g := &gateGia{hong: map[string]bool{}}
	now := time.Date(2026, 11, 28, 9, 0, 0, 0, time.UTC)
	d := &doiDuongMang{apply: g.apply, now: func() time.Time { return now }}
	pol := clientPolicy{NetworkLines: "VNPT=192.168.1.1\nViettel=192.168.1.3"}
	khach := func(line string) uiStatus { return uiStatus{Member: true, Line: line} }

	// Chưa ai chọn: không đụng tới mạng.
	d.dongBo(khach(""), pol)
	d.dongBo(uiStatus{Locked: true}, pol)
	if len(g.goi) != 0 {
		t.Fatalf("chưa chọn mà đã đổi: %v", g.goi)
	}
	// Chọn đường 2: đổi một lần, các nhịp sau không gọi lại.
	d.dongBo(khach("192.168.1.3"), pol)
	d.dongBo(khach("192.168.1.3"), pol)
	if !reflect.DeepEqual(g.goi, []string{"192.168.1.3"}) {
		t.Fatalf("đổi sang đường 2: %v", g.goi)
	}
	// Gateway ngoài danh sách bị bỏ qua: coi như muốn đường mặc định.
	d.dongBo(khach("192.168.1.99"), pol)
	if !reflect.DeepEqual(g.goi, []string{"192.168.1.3", "192.168.1.1"}) {
		t.Fatalf("gateway lạ phải về mặc định: %v", g.goi)
	}
	d.dongBo(khach("192.168.1.3"), pol)
	// Đăng xuất (màn hình khoá): về đường đầu tiên.
	d.dongBo(uiStatus{Locked: true, Line: "192.168.1.3"}, pol)
	d.dongBo(uiStatus{Locked: true}, pol)
	if !reflect.DeepEqual(g.goi, []string{"192.168.1.3", "192.168.1.1", "192.168.1.3", "192.168.1.1"}) {
		t.Fatalf("đăng xuất phải về mặc định đúng một lần: %v", g.goi)
	}
	// Chỉ một đường thì tính năng tắt.
	g.goi = nil
	d.dongBo(khach("192.168.1.3"), clientPolicy{NetworkLines: "VNPT=192.168.1.1"})
	if len(g.goi) != 0 {
		t.Fatalf("một đường mà vẫn đổi: %v", g.goi)
	}
}

func TestDoiDuongMang_LoiChoThuLai(t *testing.T) {
	g := &gateGia{hong: map[string]bool{"192.168.1.3": true}}
	now := time.Date(2026, 11, 28, 9, 0, 0, 0, time.UTC)
	d := &doiDuongMang{apply: g.apply, now: func() time.Time { return now }}
	pol := clientPolicy{NetworkLines: "VNPT=192.168.1.1\nViettel=192.168.1.3"}
	st := uiStatus{Member: true, Line: "192.168.1.3"}

	if loi := d.dongBo(st, pol); loi == "" {
		t.Fatal("đổi hỏng phải báo lỗi")
	}
	now = now.Add(10 * time.Second)
	if loi := d.dongBo(st, pol); loi == "" || len(g.goi) != 1 {
		t.Fatalf("trong 30 giây không thử lại nhưng vẫn giữ lỗi: %v", g.goi)
	}
	now = now.Add(25 * time.Second)
	d.dongBo(st, pol)
	if len(g.goi) != 2 {
		t.Fatalf("quá 30 giây phải thử lại: %v", g.goi)
	}
	// Khách chọn lại đường mặc định (máy vẫn đang ở đó): hết lỗi, không đổi gì.
	if loi := d.dongBo(uiStatus{Member: true, Line: ""}, pol); loi != "" || len(g.goi) != 2 {
		t.Fatalf("về mặc định khi chưa đổi gì: lỗi %q, gọi %v", loi, g.goi)
	}
}
