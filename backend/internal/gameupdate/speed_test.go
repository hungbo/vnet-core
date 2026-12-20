package gameupdate

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
)

func TestSpeedMeter(t *testing.T) {
	var m speedMeter
	t0 := time.Unix(1000, 0)
	at := func(s float64) time.Time { return t0.Add(time.Duration(s * float64(time.Second))) }

	bps, via := m.sample(at(0), Transfer{})
	assert.Zero(t, bps)
	assert.Equal(t, ViaConnecting, via, "chưa có byte nào")
	bps, via = m.sample(at(1), Transfer{})
	assert.Zero(t, bps)
	assert.Equal(t, ViaConnecting, via)

	bps, via = m.sample(at(3), Transfer{Relay: 20_000_000})
	assert.Equal(t, int64(10_000_000), bps, "20 MB trong 2 giây là 10 MB/s")
	assert.Equal(t, ViaRelay, via)

	// Chưa tới một nhịp: giữ số cũ, không chia cho khoảng thời gian quá nhỏ.
	bps, _ = m.sample(at(3.1), Transfer{Relay: 90_000_000})
	assert.Equal(t, int64(10_000_000), bps)

	bps, via = m.sample(at(4), Transfer{Relay: 20_000_000, Webseed: 1_000_000, P2P: 9_000_000})
	assert.Equal(t, int64(10_000_000), bps)
	assert.Equal(t, ViaP2P, via, "đường đưa nhiều byte nhất trong nhịp vừa rồi")

	// Đứng lại: tốc độ tụt dần về 0, đường giữ nguyên.
	stuck := Transfer{Relay: 20_000_000, Webseed: 1_000_000, P2P: 9_000_000}
	for s := 5.0; s < 60; s++ {
		bps, via = m.sample(at(s), stuck)
	}
	assert.Zero(t, bps)
	assert.Equal(t, ViaP2P, via)

	// Bộ đếm về 0 (lượt tải mới): đo lại từ đầu, không ra số âm.
	bps, via = m.sample(at(61), Transfer{})
	assert.Zero(t, bps)
	assert.Equal(t, ViaConnecting, via)
}
