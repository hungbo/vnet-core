package service

import (
	"context"
	"errors"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/vnet/core/internal/serverupdate"
)

type nguonGia struct {
	ban  *serverupdate.Available
	loi  error
	hoi  int
	cho  chan struct{} // khác nil: đợi trước khi trả lời
	nhan chan struct{}
}

func (n *nguonGia) Latest(context.Context, string) (*serverupdate.Available, error) {
	n.hoi++
	if n.cho != nil {
		n.nhan <- struct{}{}
		<-n.cho
	}
	return n.ban, n.loi
}

func banMoi(v string) *serverupdate.Available {
	return &serverupdate.Available{Manifest: serverupdate.Manifest{Version: v, Size: 20 << 20, Notes: "Sửa lỗi"}}
}

func datPhienBan(t *testing.T, v string) {
	t.Helper()
	cu := CoreVersion
	CoreVersion = v
	t.Cleanup(func() { CoreVersion = cu })
}

func TestServerUpdate_MatMangVanGiuBanDaBiet(t *testing.T) {
	datPhienBan(t, "1.1.35")
	n := &nguonGia{ban: banMoi("1.1.36")}
	svc := NewServerUpdateService(n, nil)

	st := svc.Status()
	assert.Nil(t, st.CheckedAt, "chưa kiểm lần nào")
	require.NoError(t, svc.Check(context.Background()))
	st = svc.Status()
	require.NotNil(t, st.Available)
	assert.Equal(t, "1.1.36", st.Available.Version)
	assert.NotNil(t, st.CheckedAt)

	n.ban, n.loi = nil, errors.New("không nối được GitHub")
	assert.Error(t, svc.Check(context.Background()))
	st = svc.Status()
	assert.Equal(t, "không nối được GitHub", st.CheckErr)
	require.NotNil(t, st.Available, "mất mạng không được làm thông báo biến mất")

	n.loi = nil
	require.NoError(t, svc.Check(context.Background()))
	st = svc.Status()
	assert.Nil(t, st.Available, "bản bị rút lại thì thôi mời")
	assert.Empty(t, st.CheckErr)
}

func TestServerUpdate_MotLuotHoiMotLuc(t *testing.T) {
	datPhienBan(t, "1.1.35")
	n := &nguonGia{cho: make(chan struct{}), nhan: make(chan struct{})}
	svc := NewServerUpdateService(n, nil)
	xong := make(chan error)
	go func() { xong <- svc.Check(context.Background()) }()
	<-n.nhan
	assert.ErrorIs(t, svc.Check(context.Background()), errDangKiemBanMoi)
	_ = svc.Status() // không bị lượt đang hỏi chặn
	close(n.cho)
	assert.NoError(t, <-xong)
}

func TestServerUpdate_BanDungRiengKhongHoiGitHub(t *testing.T) {
	datPhienBan(t, "dev")
	n := &nguonGia{}
	svc := NewServerUpdateService(n, nil)
	assert.Equal(t, "custom_build", svc.Status().Blocked)
	require.NoError(t, svc.RunCheck(context.Background()))
	assert.Zero(t, n.hoi)
}
