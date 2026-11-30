package service

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/vnet/core/internal/model"
)

func TestUpcomingWindow(t *testing.T) {
	svc := &CurfewService{}
	// Thứ 6 (5) 22:00–06:00, và Thứ 7 (6) cũng 22:00–06:00: rạng sáng Thứ 7 thuộc dòng Thứ 7.
	policies := []model.CurfewPolicy{
		{ID: "fri", DayOfWeek: 5, CurfewStart: "22:00:00", CurfewEnd: "06:00:00", IsActive: true},
		{ID: "sat", DayOfWeek: 6, CurfewStart: "22:00:00", CurfewEnd: "06:00:00", IsActive: true},
	}
	fri := func(h, m, s int) time.Time { return time.Date(2026, 8, 21, h, m, s, 0, time.UTC) } // Thứ 6

	p, min := svc.upcomingWindow(policies, fri(21, 50, 30))
	require.NotNil(t, p)
	assert.Equal(t, "fri", p.ID)
	assert.Equal(t, 10, min, "21:50:30 tới 22:00 là 9,5 phút, làm tròn lên 10")

	p, min = svc.upcomingWindow(policies, fri(21, 57, 0))
	require.NotNil(t, p)
	assert.Equal(t, 3, min)

	p, min = svc.upcomingWindow(policies, fri(21, 45, 0))
	require.NotNil(t, p)
	assert.Equal(t, 15, min)

	p, _ = svc.upcomingWindow(policies, fri(21, 29, 0))
	assert.Nil(t, p, "còn 31 phút: chưa báo")

	p, _ = svc.upcomingWindow(policies, fri(22, 5, 0))
	assert.Nil(t, p, "đã trong khung: EnforceNow trả máy, không báo nữa")

	// Qua nửa đêm sang Thứ 7: dòng Thứ 7 phủ 00:00–06:00 nên 23:55 Thứ 6 vẫn còn trong khung của Thứ 6,
	// không báo. Bỏ dòng Thứ 6 thì 23:55 phải báo khung của Thứ 7 bắt đầu sau 5 phút.
	p, _ = svc.upcomingWindow(policies, fri(23, 55, 0))
	assert.Nil(t, p)
	p, min = svc.upcomingWindow(policies[1:], fri(23, 55, 0))
	require.NotNil(t, p)
	assert.Equal(t, "sat", p.ID)
	assert.Equal(t, 5, min)

	// Dòng tắt hoặc đã được miễn trừ hôm nay thì không báo.
	off := []model.CurfewPolicy{{DayOfWeek: 5, CurfewStart: "22:00:00", CurfewEnd: "06:00:00", IsActive: false}}
	p, _ = svc.upcomingWindow(off, fri(21, 55, 0))
	assert.Nil(t, p)
	admin, hom := "u1", fri(8, 0, 0)
	mien := []model.CurfewPolicy{{DayOfWeek: 5, CurfewStart: "22:00:00", CurfewEnd: "06:00:00", IsActive: true,
		OverrideByAdmin: &admin, OverrideAt: &hom}}
	p, _ = svc.upcomingWindow(mien, fri(21, 55, 0))
	assert.Nil(t, p)
}

func TestCurfewWarningFor(t *testing.T) {
	window := &model.CurfewPolicy{CurfewStart: "22:00:00", CurfewEnd: "06:00:00"}
	day := &model.CurfewPolicy{MaxMinorHours: 2}

	w := curfewWarningFor(window, 7, nil, 0)
	require.NotNil(t, w)
	assert.Equal(t, "curfew_window", w.reason)
	assert.Contains(t, w.message, "(22:00 đến 06:00), máy sẽ tự động thoát")
	assert.Contains(t, w.message, "Còn khoảng 7 phút")
	assert.NotContains(t, w.message, ":00:00", "không hiện phần giây")

	w = curfewWarningFor(nil, 0, day, 112)
	require.NotNil(t, w)
	assert.Equal(t, "max_minor_hours", w.reason)
	assert.Contains(t, w.message, "2 giờ mỗi ngày")
	assert.Contains(t, w.message, "khoảng 8 phút")

	assert.Nil(t, curfewWarningFor(nil, 0, day, 85), "còn 35 phút: chưa báo")
	w = curfewWarningFor(nil, 0, day, 100)
	require.NotNil(t, w, "còn 20 phút: báo ở mốc 30")
	assert.Equal(t, 20, w.left)
	assert.Nil(t, curfewWarningFor(nil, 0, day, 120), "đã hết giờ: EnforceNow trả máy")
	assert.Nil(t, curfewWarningFor(nil, 0, nil, 0))

	// Cả hai cùng sắp tới: báo cái tới trước.
	w = curfewWarningFor(window, 9, day, 116) // trần còn 4 phút
	require.NotNil(t, w)
	assert.Equal(t, "max_minor_hours", w.reason)
	w = curfewWarningFor(window, 3, day, 116)
	require.NotNil(t, w)
	assert.Equal(t, "curfew_window", w.reason)
	w = curfewWarningFor(window, 5, day, 30) // trần còn 90 phút
	require.NotNil(t, w)
	assert.Equal(t, "curfew_window", w.reason)
}

func TestCurfewWarnMark(t *testing.T) {
	for left, want := range map[int]int{30: 30, 29: 30, 16: 30, 15: 15, 11: 15, 10: 10, 6: 10, 5: 5, 1: 5} {
		assert.Equal(t, want, curfewWarnMark(left), "còn %d phút", left)
	}
}

func TestCurfewNoticeForAll(t *testing.T) {
	assert.Nil(t, curfewNoticeForAll(nil, 0))
	w := curfewNoticeForAll(&model.CurfewPolicy{CurfewStart: "22:00:00", CurfewEnd: "06:00:00"}, 15)
	require.NotNil(t, w)
	assert.Equal(t, 15, w.left)
	assert.Contains(t, w.message, "15 phút")
	assert.Contains(t, w.message, "22:00 đến 06:00")
}
