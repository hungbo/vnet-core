package hub

import (
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/gorilla/websocket"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func connectMachine(t *testing.T, h *Hub, code string) *websocket.Conn {
	t.Helper()
	gin.SetMode(gin.TestMode)
	r := gin.New()
	r.GET("/ws", h.HandleWS)
	srv := httptest.NewServer(r)
	t.Cleanup(srv.Close)
	conn, _, err := websocket.DefaultDialer.Dial("ws"+strings.TrimPrefix(srv.URL, "http")+"/ws?machine_code="+code, nil)
	require.NoError(t, err)
	t.Cleanup(func() { _ = conn.Close() })
	return conn
}

// Máy trạm chỉ đọc tin, không biết gì về ping: thư viện tự trả lời. Đó là lý do client đang nằm trong
// image dùng được ngay.
func TestLastSignal_MayTuTraLoiPing(t *testing.T) {
	h := New(nil)
	h.machinePing = 10 * time.Millisecond
	conn := connectMachine(t, h, "MAY01")
	go func() {
		for {
			if _, _, err := conn.ReadMessage(); err != nil {
				return
			}
		}
	}()
	require.Eventually(t, func() bool { _, ok := h.LastSignal("MAY01", "127.0.0.1"); return ok }, time.Second, time.Millisecond)
	first, _ := h.LastSignal("MAY01", "127.0.0.1")
	require.Eventually(t, func() bool { last, _ := h.LastSignal("MAY01", "127.0.0.1"); return last.After(first) },
		2*time.Second, 5*time.Millisecond, "máy trả lời ping mà hub không ghi nhận")

	// Mất kết nối thì vẫn nhớ lần cuối: đó là căn cứ để biết máy đã tắt.
	_ = conn.Close()
	require.Eventually(t, func() bool { return !h.IsMachineOnline("MAY01") }, 2*time.Second, 5*time.Millisecond)
	_, ok := h.LastSignal("MAY01", "127.0.0.1")
	assert.True(t, ok)

	// Thiết bị khác khai mã MAY01 không làm máy thật thành "còn sống".
	_, ok = h.LastSignal("MAY01", "192.168.1.201")
	assert.False(t, ok)

	h.ForgetSignal("MAY01", "127.0.0.1")
	_, ok = h.LastSignal("MAY01", "127.0.0.1")
	assert.False(t, ok)
}

// Máy treo: kết nối còn mở nhưng không đọc nữa nên không trả lời.
func TestLastSignal_MayTreoThiImLang(t *testing.T) {
	h := New(nil)
	h.machinePing = 10 * time.Millisecond
	connectMachine(t, h, "MAY02")
	require.Eventually(t, func() bool { _, ok := h.LastSignal("MAY02", "127.0.0.1"); return ok }, time.Second, time.Millisecond)
	first, _ := h.LastSignal("MAY02", "127.0.0.1")
	time.Sleep(150 * time.Millisecond) // 15 lượt ping
	last, _ := h.LastSignal("MAY02", "127.0.0.1")
	assert.Equal(t, first, last)
}

func TestNoteSignal_KhongPhinhVoTan(t *testing.T) {
	h := New(nil)
	real := &Client{machineCode: "MAY01", remoteIP: "10.0.0.1"}
	h.noteSignal(real)
	before, _ := h.LastSignal("MAY01", "10.0.0.1")

	// Mã bịa liên tục, mục nào cũng còn mới: không vượt trần, và máy đã biết vẫn được cập nhật.
	for i := range 3 * maxMachineSignals {
		h.noteSignal(&Client{machineCode: "BIA" + strconv.Itoa(i), remoteIP: "10.0.0.9"})
	}
	assert.Len(t, h.signals.last, maxMachineSignals)
	h.noteSignal(real)
	after, _ := h.LastSignal("MAY01", "10.0.0.1")
	assert.True(t, after.After(before))

	// Mã bịa thôi trả lời thì lượt dọn sau trả chỗ cho máy mới.
	for k := range h.signals.last {
		h.signals.last[k] = time.Now().Add(-2 * time.Minute)
	}
	h.signals.swept = time.Time{}
	h.noteSignal(&Client{machineCode: "MAY02", remoteIP: "10.0.0.2"})
	assert.Len(t, h.signals.last, 1)

	h.noteSignal(&Client{}) // trang quản trị không có mã máy
	h.noteSignal(&Client{machineCode: strings.Repeat("x", maxMachineCodeLen+1), remoteIP: "10.0.0.9"})
	assert.Len(t, h.signals.last, 1)
}

func TestLastSignal_HubNil(t *testing.T) {
	var h *Hub
	_, ok := h.LastSignal("MAY01", "127.0.0.1")
	assert.False(t, ok)
	h.ForgetSignal("MAY01", "127.0.0.1")
}
