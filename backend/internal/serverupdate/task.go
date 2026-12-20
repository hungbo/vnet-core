package serverupdate

import (
	"encoding/binary"
	"html"
	"unicode/utf16"
)

const (
	// ServiceName là tên dịch vụ mà bộ cài đăng ký (installer/vnet-server-install.ps1).
	ServiceName = "VNETServer"
	taskName    = "VNET Server Update"
)

// taskXML là tác vụ chạy exe bằng SYSTEM. Khai bằng XML vì tham số dòng lệnh của schtasks không tắt được hai mặc định
// có hại ở đây: không chạy (và tự dừng) khi Windows tưởng máy dùng pin, mà máy chủ cắm bộ lưu điện qua USB bị hiểu
// như vậy.
//
// BootTrigger: mất điện giữa chừng thì lần bật máy sau làm tiếp. ExecutionTimeLimit phải dài hơn trường hợp xấu nhất
// lúc bật máy (hai lần bootHealthTimeout).
func taskXML(exe string) string {
	return `<?xml version="1.0" encoding="UTF-16"?>
<Task version="1.3" xmlns="http://schemas.microsoft.com/windows/2004/02/mit/task">
  <RegistrationInfo>
    <Description>Thay vnet-server.exe bằng bản mới. Tự xoá khi xong.</Description>
  </RegistrationInfo>
  <Triggers>
    <BootTrigger>
      <Enabled>true</Enabled>
    </BootTrigger>
  </Triggers>
  <Principals>
    <Principal id="Author">
      <UserId>S-1-5-18</UserId>
      <RunLevel>HighestAvailable</RunLevel>
    </Principal>
  </Principals>
  <Settings>
    <MultipleInstancesPolicy>IgnoreNew</MultipleInstancesPolicy>
    <DisallowStartIfOnBatteries>false</DisallowStartIfOnBatteries>
    <StopIfGoingOnBatteries>false</StopIfGoingOnBatteries>
    <AllowHardTerminate>false</AllowHardTerminate>
    <StartWhenAvailable>true</StartWhenAvailable>
    <RunOnlyIfNetworkAvailable>false</RunOnlyIfNetworkAvailable>
    <AllowStartOnDemand>true</AllowStartOnDemand>
    <Enabled>true</Enabled>
    <Hidden>false</Hidden>
    <RunOnlyIfIdle>false</RunOnlyIfIdle>
    <WakeToRun>false</WakeToRun>
    <ExecutionTimeLimit>PT30M</ExecutionTimeLimit>
    <Priority>5</Priority>
  </Settings>
  <Actions Context="Author">
    <Exec>
      <Command>` + html.EscapeString(exe) + `</Command>
      <Arguments>` + UpdaterFlag + `</Arguments>
    </Exec>
  </Actions>
</Task>`
}

// utf16BOM: schtasks /Create /XML từ chối tệp UTF-8 trên nhiều bản Windows.
func utf16BOM(s string) []byte {
	out := []byte{0xFF, 0xFE}
	for _, u := range utf16.Encode([]rune(s)) {
		out = binary.LittleEndian.AppendUint16(out, u)
	}
	return out
}
