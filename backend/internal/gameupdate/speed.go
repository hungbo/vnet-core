package gameupdate

import (
	"sync"
	"time"
)

// Via nói game đang ở bước nào của lượt tải, hoặc dữ liệu đang về bằng đường nào.
type Via string

const (
	ViaChecking   Via = "checking"   // đang băm lại tệp có sẵn trên ổ, chưa tải
	ViaConnecting Via = "connecting" // đã bắt đầu tải nhưng chưa có byte nào về
	ViaP2P        Via = "p2p"        // nối thẳng WebRTC với master hay quán khác
	ViaWebseed    Via = "webseed"    // HTTP thẳng từ master
	ViaRelay      Via = "relay"      // HTTP vòng qua Hub
)

// speedMeter đo tốc độ tải từ bộ đếm byte, một nhịp mỗi progressEvery. Engine tự đo chứ không đo theo lúc trang quản
// trị hỏi: đo theo lúc hỏi thì lần hỏi đầu luôn ra 0.
type speedMeter struct {
	mu   sync.Mutex
	at   time.Time
	last Transfer
	bps  int64
	via  Via
}

// sample nhận tổng byte đã về của lượt tải đang chạy, trả tốc độ (byte/giây, đã làm mượt) và đường đang đưa dữ liệu.
func (m *speedMeter) sample(now time.Time, got Transfer) (int64, Via) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.at.IsZero() || got.Total() < m.last.Total() { // lượt tải mới: bộ đếm về 0
		m.at, m.last, m.bps, m.via = now, Transfer{}, 0, ViaConnecting
		if got.Total() == 0 {
			return 0, m.via
		}
	}
	dt := now.Sub(m.at)
	if dt < progressEvery/2 {
		return m.bps, m.via
	}
	p2p, ws, rl := got.P2P-m.last.P2P, got.Webseed-m.last.Webseed, got.Relay-m.last.Relay
	if n := p2p + ws + rl; n > 0 { // đứng thì giữ đường cũ, tốc độ tụt về 0
		switch n = max(p2p, ws, rl); n {
		case rl:
			m.via = ViaRelay
		case ws:
			m.via = ViaWebseed
		default:
			m.via = ViaP2P
		}
	}
	inst := int64(float64(p2p+ws+rl) / dt.Seconds())
	if m.bps == 0 {
		m.bps = inst
	} else {
		m.bps = (2*m.bps + inst) / 3
	}
	m.at, m.last = now, got
	return m.bps, m.via
}
