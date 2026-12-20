package service

import (
	"fmt"
	"strconv"
	"strings"
)

// AlertGroup là nhóm cài đặt thông báo nổi và chuông của trang quản trị, dùng chung cho cả quán.
//
// Máy chủ chỉ giữ và kiểm: trang quản trị đọc nhóm này rồi tự áp
// (admin/src/hooks/common/alert-settings.ts), nên mặc định lúc quán chưa lưu lần nào
// (10 lần, cách nhau 5 giây, bật hết) nằm ở đó.
const AlertGroup = "alerts"

const (
	alertKeyRepeatCount   = "repeat_count"
	alertKeyRepeatSeconds = "repeat_seconds"

	minAlertRepeatCount = 1
	maxAlertRepeatCount = 100
	// Tiếng báo dài hơn 2 giây: dày hơn mức này thì lượt sau chồng lên lượt trước.
	minAlertRepeatSeconds = 3
	maxAlertRepeatSeconds = 300
)

// alertToggleKeys: mỗi loại thông báo một công tắc.
var alertToggleKeys = []string{
	"topup_enabled", "order_enabled", "unpaid_left_enabled", "gear_left_enabled",
	"session_ended_enabled", "curfew_enabled", "chat_enabled",
}

// kiemTraCaiDatThongBao kiểm nhóm cài đặt alerts trước khi lưu.
func kiemTraCaiDatThongBao(in map[string]interface{}) error {
	for _, c := range []struct {
		key      string
		min, max int64
		loi      string
	}{
		{alertKeyRepeatCount, minAlertRepeatCount, maxAlertRepeatCount, "số lần báo phải là số nguyên từ %d đến %d"},
		{alertKeyRepeatSeconds, minAlertRepeatSeconds, maxAlertRepeatSeconds, "khoảng cách giữa hai lần báo phải là số nguyên từ %d đến %d giây"},
	} {
		v, ok := in[c.key]
		if !ok {
			continue
		}
		n, err := strconv.ParseInt(strings.TrimSpace(fmt.Sprint(v)), 10, 64)
		if err != nil || n < c.min || n > c.max {
			return fmt.Errorf(c.loi, c.min, c.max)
		}
		in[c.key] = n
	}
	for _, key := range alertToggleKeys {
		v, ok := in[key]
		if !ok {
			continue
		}
		if s := fmt.Sprint(v); s != "true" && s != "false" {
			return fmt.Errorf("%s phải là true hoặc false", key)
		}
	}
	return nil
}
