package handler

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"

	"github.com/vnet/core/internal/service"
)

// Máy trạm gửi lỗi theo lô: một loại máy chủ không nhận làm hỏng cả lô, và những lỗi
// thật đi cùng nó cũng mất. Ứng dụng tự chạy gửi "warn" (client/src/startupapps.go).
func TestReportFromMachine_NhanMoiLoaiMayTramGui(t *testing.T) {
	gin.SetMode(gin.TestMode)
	for kind, ok := range map[string]bool{"": true, "error": true, "warn": true, "panic": true, "crash": true, "info": false} {
		body := `{"events":[{"kind":"error","message":"lỗi thật"},{"kind":"` + kind + `","message":"b"}]}`
		c, _ := gin.CreateTestContext(httptest.NewRecorder())
		c.Request = httptest.NewRequest(http.MethodPost, "/api/machines/by-code/MAY01/errors", strings.NewReader(body))
		c.Request.Header.Set("Content-Type", "application/json")
		var req service.MachineErrorReportRequest
		if err := c.ShouldBindJSON(&req); (err == nil) != ok {
			t.Errorf("loại %q: lỗi = %v, mong nhận = %v", kind, err, ok)
		}
	}
}
