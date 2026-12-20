package main

import (
	"context"
	"crypto/tls"
	"encoding/json"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"golang.org/x/net/dns/dnsmessage"
)

// Tệp hosts là tệp hệ thống dùng chung. Ghi đè cả tệp sẽ xoá mục của người dùng
// và của phần mềm khác — máy có thể mất luôn khả năng phân giải tên miền nội bộ.
func TestWriteHostsBlockKeepsOtherEntries(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "hosts")
	original := "127.0.0.1\tlocalhost\n192.168.1.10\tmay-chu-noi-bo\n"
	if err := os.WriteFile(path, []byte(original), 0o644); err != nil {
		t.Fatal(err)
	}
	t.Setenv("VNET_HOSTS_FILE", path)

	if err := writeHostsBlock([]string{"facebook.com", "tiktok.com"}); err != nil {
		t.Fatalf("ghi hosts lỗi: %v", err)
	}
	got := readFile(t, path)

	for _, keep := range []string{"localhost", "192.168.1.10\tmay-chu-noi-bo"} {
		if !strings.Contains(got, keep) {
			t.Errorf("mục có sẵn %q bị xoá mất:\n%s", keep, got)
		}
	}
	for _, want := range []string{"127.0.0.1\tfacebook.com", "127.0.0.1\twww.facebook.com",
		"127.0.0.1\ttiktok.com", hostsMarkerBegin, hostsMarkerEnd} {
		if !strings.Contains(got, want) {
			t.Errorf("thiếu %q trong:\n%s", want, got)
		}
	}
}

// Áp danh sách nhiều lần không được nhân bản khối lên.
func TestWriteHostsBlockIsIdempotent(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "hosts")
	os.WriteFile(path, []byte("127.0.0.1\tlocalhost\n"), 0o644)
	t.Setenv("VNET_HOSTS_FILE", path)

	for i := 0; i < 3; i++ {
		if err := writeHostsBlock([]string{"facebook.com"}); err != nil {
			t.Fatal(err)
		}
	}
	got := readFile(t, path)
	if n := strings.Count(got, hostsMarkerBegin); n != 1 {
		t.Errorf("có %d khối VNET, mong 1:\n%s", n, got)
	}
	if n := strings.Count(got, "127.0.0.1\tfacebook.com\n"); n != 1 {
		t.Errorf("facebook.com xuất hiện %d lần:\n%s", n, got)
	}
}

// Danh sách rỗng phải gỡ sạch khối, trả tệp về nguyên trạng.
func TestWriteHostsBlockEmptyRemovesBlock(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "hosts")
	original := "127.0.0.1\tlocalhost\n"
	os.WriteFile(path, []byte(original), 0o644)
	t.Setenv("VNET_HOSTS_FILE", path)

	writeHostsBlock([]string{"facebook.com"})
	if err := writeHostsBlock(nil); err != nil {
		t.Fatal(err)
	}
	got := readFile(t, path)
	if strings.Contains(got, hostsMarkerBegin) || strings.Contains(got, "facebook.com") {
		t.Errorf("khối chặn chưa được gỡ:\n%s", got)
	}
	if !strings.Contains(got, "localhost") {
		t.Errorf("mục có sẵn bị mất:\n%s", got)
	}
}

// Khối dở dang (có mốc mở, mất mốc đóng) không được làm tệp phình mãi.
func TestStripHostsBlockHandlesUnclosedBlock(t *testing.T) {
	content := "127.0.0.1\tlocalhost\n" + hostsMarkerBegin + "\n127.0.0.1\tfacebook.com\n"
	got := stripHostsBlock(content)
	if strings.Contains(got, "facebook.com") || strings.Contains(got, hostsMarkerBegin) {
		t.Errorf("khối dở dang chưa bị cắt: %q", got)
	}
	if !strings.Contains(got, "localhost") {
		t.Errorf("mục có sẵn bị mất: %q", got)
	}
}

func readFile(t *testing.T, p string) string {
	t.Helper()
	b, err := os.ReadFile(p)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func boChanThu(chan1, cho []string) *webBlocker {
	w := newWebBlocker(&Config{})
	for _, d := range chan1 {
		w.blocked[d] = true
	}
	for _, d := range cho {
		w.allowed[d] = true
	}
	return w
}

func TestBiChan_TenCon(t *testing.T) {
	w := boChanThu([]string{"facebook.com", "bao.vn"}, []string{"work.facebook.com"})
	for host, want := range map[string]bool{
		"facebook.com":          true,
		"www.facebook.com":      true,
		"M.Facebook.com.":       true,
		"a.b.facebook.com":      true,
		"notfacebook.com":       false, // trùng đuôi chữ không phải tên con
		"facebook.com.evil.net": false,
		"work.facebook.com":     false, // luật Cho phép cụ thể hơn
		"x.work.facebook.com":   false,
		"vn":                    false,
		"":                      false,
	} {
		if got := w.biChan(host); got != want {
			t.Errorf("%s: %v, mong %v", host, got, want)
		}
	}
}

// hoiDNS gửi một câu hỏi thật qua UDP tới bộ trả lời.
func hoiDNS(t *testing.T, addr, ten string, loai dnsmessage.Type) dnsmessage.Message {
	t.Helper()
	q := dnsmessage.Message{Header: dnsmessage.Header{ID: 42, RecursionDesired: true},
		Questions: []dnsmessage.Question{{Name: dnsmessage.MustNewName(ten), Type: loai, Class: dnsmessage.ClassINET}}}
	b, _ := q.Pack()
	c, err := net.Dial("udp4", addr)
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	c.SetDeadline(time.Now().Add(3 * time.Second))
	c.Write(b)
	buf := make([]byte, 1500)
	n, err := c.Read(buf)
	if err != nil {
		t.Fatal(err)
	}
	var m dnsmessage.Message
	if err := m.Unpack(buf[:n]); err != nil {
		t.Fatal(err)
	}
	return m
}

func TestServeDNS(t *testing.T) {
	w := boChanThu([]string{"facebook.com"}, nil)
	pc, err := net.ListenPacket("udp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer pc.Close()
	go w.traLoiDNS(pc)
	addr := pc.LocalAddr().String()

	m := hoiDNS(t, addr, "m.facebook.com.", dnsmessage.TypeA)
	if m.ID != 42 || !m.Response || m.RCode != dnsmessage.RCodeSuccess || len(m.Answers) != 1 ||
		m.Answers[0].Body.(*dnsmessage.AResource).A != [4]byte{127, 0, 0, 1} {
		t.Errorf("tên con bị chặn phải về 127.0.0.1: %+v", m)
	}
	// Có tên nhưng không có IPv6: trả lỗi "không có tên" thì Windows đi hỏi chỗ khác, trả địa chỉ thật thì lọt.
	if m := hoiDNS(t, addr, "m.facebook.com.", dnsmessage.TypeAAAA); m.RCode != dnsmessage.RCodeSuccess || len(m.Answers) != 0 {
		t.Errorf("AAAA: %+v", m)
	}
	if m := hoiDNS(t, addr, "bao.vn.", dnsmessage.TypeA); m.RCode != dnsmessage.RCodeRefused {
		t.Errorf("tên không bị chặn: %+v", m)
	}
	if w.dnsReply([]byte("rác")) != nil {
		t.Error("gói hỏng phải bỏ qua")
	}
}

// Trang HTTPS bị chặn: không có chứng chỉ nên khách thấy lỗi, nhưng quầy phải biết tên miền, một lần cho nhiều lượt gọi.
func TestServeTLS_BaoVeQuay(t *testing.T) {
	bao := make(chan map[string]string, 10)
	srv := httptest.NewServer(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
		var b map[string]string
		json.NewDecoder(r.Body).Decode(&b)
		bao <- b
	}))
	defer srv.Close()
	w := boChanThu([]string{"facebook.com"}, nil)
	w.cfg = &Config{ServerURL: srv.URL, MachineCode: "MAY01"}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	ln := w.serveTLS(ctx, "127.0.0.1:0")

	goi := func(ten string) {
		c, err := tls.DialWithDialer(&net.Dialer{Timeout: 3 * time.Second}, "tcp", ln.Addr().String(), &tls.Config{ServerName: ten})
		if err == nil {
			c.Close()
			t.Error("bắt tay TLS không được thành công: máy trạm không có chứng chỉ của ai cả")
		}
	}
	goi("m.facebook.com")
	goi("m.facebook.com")
	goi("khong-chan.vn")
	goi("www.facebook.com")

	nhan := map[string]int{}
	for range 2 {
		select {
		case b := <-bao:
			if len(b) != 1 {
				t.Errorf("chỉ được gửi tên miền: %v", b)
			}
			nhan[b["domain"]]++
		case <-time.After(3 * time.Second):
			t.Fatal("quầy không nhận được báo")
		}
	}
	if nhan["m.facebook.com"] != 1 || nhan["facebook.com"] != 1 || len(bao) != 0 {
		t.Errorf("báo %v, còn %d", nhan, len(bao))
	}
}

// Ghi hosts hỏng (tệp đang bị giữ) thì lần sau phải làm lại, dù danh sách không đổi. Danh sách rỗng ngay lần đầu cũng phải
// dọn khối cũ mà lần chạy trước để lại.
func TestApply_LamLaiKhiHongVaDonKhoiCu(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "hosts")
	t.Setenv("VNET_HOSTS_FILE", path)
	w := newWebBlocker(&Config{})
	w.moCong.Do(func() {}) // không mở cổng thật trong test
	ds := blocklistPayload{Domains: []string{"facebook.com"}}

	w.apply(context.Background(), ds) // chưa có tệp hosts: hỏng
	if w.daAp != nil {
		t.Fatal("ghi hỏng mà coi như đã áp")
	}
	os.WriteFile(path, []byte("127.0.0.1\tlocalhost\n"), 0o644)
	w.apply(context.Background(), ds)
	if got := readFile(t, path); !strings.Contains(got, "facebook.com") {
		t.Errorf("lần sau không làm lại:\n%s", got)
	}

	w2 := newWebBlocker(&Config{}) // dịch vụ bị tắt ngang rồi bật lại, quầy đã gỡ hết luật
	w2.apply(context.Background(), blocklistPayload{})
	if got := readFile(t, path); strings.Contains(got, "facebook.com") || !strings.Contains(got, "localhost") {
		t.Errorf("khối cũ còn lại:\n%s", got)
	}
}
