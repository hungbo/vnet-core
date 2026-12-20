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

// Quá nhiều mục thì bỏ các mục cũ: ai trong mạng quán cũng nối được WebSocket với mã máy bịa.
const maxMachineSignals = 1000

// machineKey có cả IP: đường WebSocket nhận máy trạm chỉ bằng mã máy trong URL, nên phải so với IP
// của máy (cột ip_address, lấy từ nhịp tim đã kiểm) mới biết đúng máy đó trả lời.
type machineKey struct{ code, ip string }

// machineSignals là lần cuối mỗi máy trả lời. Giữ lại sau khi mất kết nối: máy từng trả lời mà nay
// im là dấu hiệu máy đã tắt.
type machineSignals struct {
	mu   sync.Mutex
	last map[machineKey]time.Time
}

func (h *Hub) noteSignal(c *Client) {
	if c.machineCode == "" {
		return
	}
	now := time.Now()
	s := &h.signals
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.last == nil {
		s.last = map[machineKey]time.Time{}
	}
	if len(s.last) >= maxMachineSignals {
		for k, t := range s.last {
			if now.Sub(t) > time.Minute {
				delete(s.last, k)
			}
		}
	}
	s.last[machineKey{c.machineCode, c.remoteIP}] = now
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
