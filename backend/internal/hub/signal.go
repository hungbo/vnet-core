package hub

import (
	"sync"
	"time"
)

const pingEvery = 30 * time.Second

// machinePingEvery: máy chủ hỏi từng máy trạm "còn đó không" qua WebSocket mà dịch vụ nền giữ suốt
// ngày đêm. Thư viện WebSocket tự trả lời, nên máy trạm bản cũ cũng trả lời được, không phải lưu lại
// image; và không tốn một lượt ghi database hay một dòng log nào.
const machinePingEvery = 3 * time.Second

// Ai trong mạng quán cũng nối được WebSocket với mã máy bịa, nên số mục và độ dài mã đều có trần cứng.
// Đầy thì không nhận mã mới: máy nào không được ghi chỉ là theo mốc chậm của nhịp tim HTTP.
const (
	maxMachineSignals = 1000
	maxMachineCodeLen = 256 // bề rộng cột machine_code
	signalSweepEvery  = 10 * time.Second
)

// machineKey có cả IP: đường WebSocket nhận máy trạm chỉ bằng mã máy trong URL, nên phải so với IP
// của máy (cột ip_address, lấy từ nhịp tim đã kiểm) mới biết đúng máy đó trả lời.
type machineKey struct{ code, ip string }

// machineSignals là lần cuối mỗi máy trả lời. Giữ lại sau khi mất kết nối: máy từng trả lời mà nay
// im là dấu hiệu máy đã tắt.
type machineSignals struct {
	mu    sync.Mutex
	last  map[machineKey]time.Time
	swept time.Time // lần dọn gần nhất
}

func (h *Hub) noteSignal(c *Client) {
	if c.machineCode == "" || len(c.machineCode) > maxMachineCodeLen {
		return
	}
	key, now := machineKey{c.machineCode, c.remoteIP}, time.Now()
	s := &h.signals
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.last == nil {
		s.last = map[machineKey]time.Time{}
	}
	if _, known := s.last[key]; !known && len(s.last) >= maxMachineSignals {
		// Dọn thưa: đang bị dội mã bịa thì không quét cả bảng ở mỗi lượt trả lời.
		if now.Sub(s.swept) < signalSweepEvery {
			return
		}
		s.swept = now
		for k, t := range s.last {
			if now.Sub(t) > time.Minute {
				delete(s.last, k)
			}
		}
		if len(s.last) >= maxMachineSignals {
			return
		}
	}
	s.last[key] = now
}

// LastSignal trả lần cuối máy này trả lời từ địa chỉ ip; false là chưa từng, tính từ lúc máy chủ
// khởi động hoặc từ lần ForgetSignal gần nhất.
func (h *Hub) LastSignal(machineCode, ip string) (time.Time, bool) {
	if h == nil {
		return time.Time{}, false
	}
	h.signals.mu.Lock()
	defer h.signals.mu.Unlock()
	t, ok := h.signals.last[machineKey{machineCode, ip}]
	return t, ok
}

// ForgetSignal dùng sau khi đã báo máy ngoại tuyến. Máy nối lại được WebSocket thì lại có tín hiệu;
// máy chỉ còn nhịp tim HTTP thì theo mốc chậm, không bị báo tắt bật liên tục.
func (h *Hub) ForgetSignal(machineCode, ip string) {
	if h == nil {
		return
	}
	h.signals.mu.Lock()
	defer h.signals.mu.Unlock()
	delete(h.signals.last, machineKey{machineCode, ip})
}
