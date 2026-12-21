package service

import (
	"errors"
	"fmt"
	"sort"
	"strings"
	"unicode"
	"unicode/utf8"

	"golang.org/x/text/unicode/norm"
)

// BlockedAppsKey là danh sách ứng dụng bị chặn trong nhóm cài đặt máy trạm,
// mỗi dòng (hoặc mỗi dấu phẩy) một tên.
const BlockedAppsKey = "blocked_apps"

// maxTenUngDung: tên dài hơn chắc là dán nhầm. Cùng mức với máy trạm.
const maxTenUngDung = 100

// khongChanDuoc: tắt những tiến trình này là treo Windows hoặc tắt chính máy trạm, nên máy
// trạm không bao giờ chặn (khongDuocChan, client/src/appblock.go — sửa một bên thì sửa cả
// hai). Từ chối ngay lúc lưu để quản trị viên không tưởng là đã chặn.
var khongChanDuoc = map[string]bool{
	"vnet-client": true, "explorer": true, "csrss": true, "winlogon": true,
	"wininit": true, "lsass": true, "services": true, "smss": true,
	"svchost": true, "dwm": true, "system": true, "registry": true,
	"fontdrvhost": true, "logonui": true, "sihost": true, "ctfmon": true,
	"msedgewebview2": true, "memory compression": true, "system idle process": true,
	"secure system": true,
}

// tachUngDungChan tách MỘT dòng thành các tên; dấu phẩy và chấm phẩy cũng ngăn cách.
func tachUngDungChan(line string) []string {
	return strings.FieldsFunc(line, func(r rune) bool { return r == ',' || r == ';' })
}

// chuanHoaTenUngDung: " Riot Client.EXE " → "riot client". Nhận mọi tên tệp Windows (dấu
// cách, dấu cộng, chữ có dấu); lỗi là thứ không thể là tên tệp: đường dẫn, ký tự Windows
// cấm, ký tự ẩn. Cùng luật với safeProcessName ở máy trạm (client/src/machine_actions.go).
func chuanHoaTenUngDung(raw string) (string, error) {
	// Dấu cách lạ (dán từ trang web) trông y như dấu cách thường nhưng không khớp tên nào.
	s := strings.Map(func(r rune) rune {
		if unicode.IsSpace(r) {
			return ' '
		}
		return r
	}, norm.NFC.String(raw))
	name := strings.ToLower(strings.TrimSpace(s))
	name = strings.TrimSpace(strings.TrimSuffix(name, ".exe"))
	if strings.Trim(name, ". ") == "" {
		return "", errors.New("thiếu tên ứng dụng")
	}
	if utf8.RuneCountInString(name) > maxTenUngDung {
		return "", fmt.Errorf("tên dài quá %d ký tự", maxTenUngDung)
	}
	for _, r := range name {
		if strings.ContainsRune(`\/:*?"<>|`, r) {
			return "", fmt.Errorf("có ký tự %q — chỉ ghi tên ứng dụng, không ghi đường dẫn", string(r))
		}
		if unicode.IsControl(r) || unicode.Is(unicode.Cf, r) {
			return "", errors.New("có ký tự ẩn, hãy gõ lại bằng tay")
		}
	}
	return name, nil
}

// chuanHoaUngDungChan: "Chrome.EXE\n riot client, ,chrome" → "chrome,riot client". Tên sai
// bị bỏ ở đây (máy trạm cũng kiểm lại); kiemTraUngDungChan từ chối chúng ngay lúc lưu.
//
// Máy trạm cũ (tới 1.0.35) chỉ biết tên gồm chữ không dấu, số và ._-; nó bỏ qua từng tên
// lạ và vẫn chặn những tên còn lại.
func chuanHoaUngDungChan(raw string) string {
	seen := map[string]bool{}
	out := []string{}
	for _, line := range strings.Split(strings.ReplaceAll(raw, "\r", "\n"), "\n") {
		for _, part := range tachUngDungChan(line) {
			name, err := chuanHoaTenUngDung(part)
			if err != nil || khongChanDuoc[name] || seen[name] {
				continue
			}
			seen[name] = true
			out = append(out, name)
		}
	}
	sort.Strings(out)
	return strings.Join(out, ",")
}

// kiemTraUngDungChan từ chối tên sai của BlockedAppsKey lúc lưu, kèm số dòng.
func kiemTraUngDungChan(in map[string]interface{}) error {
	v, ok := in[BlockedAppsKey]
	if !ok || v == nil {
		return nil
	}
	raw, isStr := v.(string)
	if !isStr {
		return fmt.Errorf("%s phải là chuỗi", BlockedAppsKey)
	}
	for i, line := range strings.Split(strings.ReplaceAll(raw, "\r\n", "\n"), "\n") {
		for _, part := range tachUngDungChan(line) {
			if strings.TrimSpace(part) == "" {
				continue
			}
			name, err := chuanHoaTenUngDung(part)
			if err != nil {
				return fmt.Errorf("ứng dụng bị chặn, dòng %d (%s): %w", i+1, strings.TrimSpace(part), err)
			}
			if khongChanDuoc[name] {
				return fmt.Errorf("ứng dụng bị chặn, dòng %d: không chặn được %s, đó là tiến trình của Windows hoặc của chính VNET", i+1, name)
			}
		}
	}
	return nil
}
