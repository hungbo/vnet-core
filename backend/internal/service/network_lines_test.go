package service

import (
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestDuongMangHopLe(t *testing.T) {
	ten, gw, err := duongMangHopLe("  VNPT  =  192.168.1.1 ")
	assert.NoError(t, err)
	assert.Equal(t, "VNPT", ten)
	assert.Equal(t, "192.168.1.1", gw)

	for _, ok := range []string{"Viettel=10.0.0.1", "FPT cáp quang = 172.16.5.254"} {
		_, _, err := duongMangHopLe(ok)
		assert.NoError(t, err, ok)
	}
	bad := []string{
		"", "VNPT", "=192.168.1.1", "VNPT=", "VNPT=192.168.1", "VNPT=8.8.8.8", "VNPT=127.0.0.1",
		"VNPT=::1", "VNPT=fd00::1", "VNPT=192.168.1.1/24", "VNPT=máy chủ",
		"Tên rất dài quá bốn mươi ký tự cho một đường mạng=192.168.1.1", "VN\tPT=192.168.1.1",
	}
	for _, in := range bad {
		_, _, err := duongMangHopLe(in)
		assert.Error(t, err, in)
	}
}

func TestChuanHoaDuongMang(t *testing.T) {
	got := chuanHoaDuongMang("VNPT = 192.168.1.1\r\n\nsai\nViettel=192.168.1.3\nTrùng=192.168.1.1\n" +
		"A=10.0.0.1\nB=10.0.0.2\nC=10.0.0.3\nD=10.0.0.4")
	assert.Equal(t, []string{"VNPT=192.168.1.1", "Viettel=192.168.1.3", "A=10.0.0.1", "B=10.0.0.2", "C=10.0.0.3"}, got)
	assert.Empty(t, chuanHoaDuongMang(""))
}

func TestKiemTraDuongMang(t *testing.T) {
	assert.NoError(t, kiemTraCaiDatMayTramThem(map[string]interface{}{NetworkLinesKey: "VNPT=192.168.1.1\n\nViettel=192.168.1.3"}))
	assert.NoError(t, kiemTraCaiDatMayTramThem(map[string]interface{}{NetworkLinesKey: ""}))

	err := kiemTraCaiDatMayTramThem(map[string]interface{}{NetworkLinesKey: "VNPT=192.168.1.1\nViettel=8.8.8.8"})
	assert.ErrorContains(t, err, "dòng 2")
	err = kiemTraCaiDatMayTramThem(map[string]interface{}{NetworkLinesKey: "VNPT=192.168.1.1\nViettel=192.168.1.1"})
	assert.ErrorContains(t, err, "trùng với dòng 1")
	err = kiemTraCaiDatMayTramThem(map[string]interface{}{NetworkLinesKey: "A=10.0.0.1\nB=10.0.0.2\nC=10.0.0.3\nD=10.0.0.4\nE=10.0.0.5\nF=10.0.0.6"})
	assert.ErrorContains(t, err, "tối đa 5")
	assert.Error(t, kiemTraCaiDatMayTramThem(map[string]interface{}{NetworkLinesKey: 5}))
}

func TestClientPolicyFrom_DuongMang(t *testing.T) {
	p := clientPolicyFrom(map[string]string{NetworkLinesKey: "VNPT = 192.168.1.1\nsai\nViettel=192.168.1.3"})
	assert.Equal(t, "VNPT=192.168.1.1\nViettel=192.168.1.3", p.NetworkLines)
	assert.Equal(t, "", clientPolicyFrom(map[string]string{}).NetworkLines)
}
