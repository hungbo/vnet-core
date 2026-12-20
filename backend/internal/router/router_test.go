package router

import (
	"database/sql/driver"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"testing/fstest"
	"time"

	"github.com/DATA-DOG/go-sqlmock"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/vnet/core/internal/config"
	"github.com/vnet/core/internal/hub"
	"github.com/vnet/core/internal/middleware"
	"github.com/vnet/core/internal/service"
	"github.com/vnet/core/pkg/jwt"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
)

// newTestRouter builds the real route table over a mock database. Authorization
// runs before any handler touches the database, so the middleware decision is
// observable without a live PostgreSQL. Staff permissions are the one exception:
// they are read from the database on every request (see expectStaffPerms).
func newTestRouter(t *testing.T) (*gin.Engine, *jwt.Manager) {
	t.Helper()
	r, jwtManager, _ := newTestRouterWithMock(t)
	return r, jwtManager
}

func newTestRouterWithMock(t *testing.T) (*gin.Engine, *jwt.Manager, sqlmock.Sqlmock) {
	t.Helper()
	gin.SetMode(gin.TestMode)

	mockDB, mock, err := sqlmock.New()
	require.NoError(t, err)
	t.Cleanup(func() { mockDB.Close() })

	db, err := gorm.Open(postgres.New(postgres.Config{Conn: mockDB}), &gorm.Config{})
	require.NoError(t, err)

	jwtManager := jwt.New("test-secret", time.Hour, 7*24*time.Hour, "test")

	cfg := &config.Config{}
	cfg.Server.Mode = "test"
	cfg.Server.UploadDir = t.TempDir()

	r := gin.New()
	Register(r, db, jwtManager, hub.New(nil), cfg)

	return r, jwtManager, mock
}

// expectStaffPerms queues the answer to one staff request's permission lookup
// (middleware.LivePermissions): what the database says, not what the token says.
func expectStaffPerms(mock sqlmock.Sqlmock, userID string, perms ...string) {
	rows := sqlmock.NewRows([]string{"code"})
	for _, p := range perms {
		rows.AddRow(p)
	}
	mock.ExpectQuery(`SELECT DISTINCT "permissions"."code" FROM "permissions"`).WithArgs(userID).WillReturnRows(rows)
}

func memberToken(t *testing.T, m *jwt.Manager, memberID string) string {
	t.Helper()
	token, err := m.GenerateAccessToken(memberID, "player", "member", "", jwt.KindMember, []string{"member.access"})
	require.NoError(t, err)
	return token
}

func do(r *gin.Engine, method, path, token string) *httptest.ResponseRecorder {
	req := httptest.NewRequest(method, path, nil)
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)
	return w
}

// The headline regression: a member account used to reach every admin endpoint.
func TestMemberTokenIsRejectedByAdminRoutes(t *testing.T) {
	r, jwtManager := newTestRouter(t)
	token := memberToken(t, jwtManager, "member-1")

	adminRoutes := []struct{ method, path string }{
		{"GET", "/api/systemManage/getUserList"},
		{"POST", "/api/systemManage/addUser"},
		{"DELETE", "/api/systemManage/deleteUser"},
		{"GET", "/api/members"},
		{"POST", "/api/members"},
		{"DELETE", "/api/members/member-2"},
		{"POST", "/api/members/member-1/topup"},
		{"GET", "/api/backups"},
		{"POST", "/api/backups"},
		{"GET", "/api/audit-logs"},
		{"GET", "/api/reports/daily-revenue"},
		{"GET", "/api/reports"},
		{"GET", "/api/orders"},
		{"DELETE", "/api/orders/order-1"},
		{"GET", "/api/machines"},
		{"POST", "/api/machines/machine-1/remote/shutdown"},
		{"GET", "/api/sessions/active"},
		{"POST", "/api/sessions/start"},
		{"GET", "/api/shifts"},
		{"GET", "/api/admin/notifications"},
		{"GET", "/api/transactions"},
		{"POST", "/api/products"},
		{"DELETE", "/api/categories/cat-1"},
		{"PUT", "/api/settings/general"},
		{"GET", "/api/settings"},
		{"POST", "/api/upload"},
		{"GET", "/api/route/getUserRoutes"},
		{"GET", "/api/auth/permissions"},
		{"DELETE", "/api/chat/rooms"},
		{"GET", "/api/suppliers"},
		{"GET", "/api/promotions"},
		{"GET", "/api/bookings"},
		{"GET", "/api/combos"},
		{"GET", "/api/curfew"},
		{"GET", "/api/printers"},
		{"GET", "/api/units"},
		{"GET", "/api/stock-transactions"},
		{"GET", "/api/member-groups"},
		{"GET", "/api/machine-groups"},
		{"GET", "/api/machine-assets"},
		{"GET", "/api/lucky-spin/rewards"},
	}

	for _, tc := range adminRoutes {
		t.Run(tc.method+" "+tc.path, func(t *testing.T) {
			w := do(r, tc.method, tc.path, token)
			assert.Equal(t, http.StatusForbidden, w.Code)
		})
	}
}

// The desktop client authenticates with a member token, so these must stay
// reachable. They fail later on the mock database; what matters is that
// authorization does not reject them.
func TestMemberTokenReachesClientRoutes(t *testing.T) {
	r, jwtManager := newTestRouter(t)
	token := memberToken(t, jwtManager, "member-1")

	clientRoutes := []struct{ method, path string }{
		{"GET", "/api/auth/me"},
		{"GET", "/api/categories"},
		{"GET", "/api/products"},
		{"GET", "/api/game-menu"},
		{"GET", "/api/notifications"},
		{"GET", "/api/notifications/unread-count"},
		{"PUT", "/api/notifications/read-all"},
		{"GET", "/api/sessions/me"},
		{"GET", "/api/settings/general"},
		{"GET", "/api/machines/by-code/PC-01"},
		{"GET", "/api/chat/rooms"},
		{"GET", "/api/members/member-1"},
		{"GET", "/api/members/member-1/transactions"},
		{"GET", "/api/members/member-1/sessions"},
		{"GET", "/api/members/member-1/combos"},
	}

	for _, tc := range clientRoutes {
		t.Run(tc.method+" "+tc.path, func(t *testing.T) {
			require.True(t, routeExists(r, tc.method, tc.path), "route is not registered")

			w := do(r, tc.method, tc.path, token)
			// The handler runs and then fails on the mock database; the only
			// thing asserted here is that authorization let it through.
			assert.NotEqual(t, http.StatusForbidden, w.Code)

			if tc.path == "/api/auth/me" {
				// Ngoại lệ: /auth/me tra hồ sơ trong database, mà database ở đây
				// là giả nên tra hỏng và handler trả 401 mã 8888 (buộc đăng nhập
				// lại). Đó là 401 của HANDLER, không phải của middleware — phân
				// biệt bằng mã 8888 để phép kiểm vẫn bắt được lỗi phân quyền.
				if w.Code == http.StatusUnauthorized {
					assert.Contains(t, w.Body.String(), "8888",
						"401 ở đây phải là 8888 từ handler, không phải middleware chặn")
				}
				return
			}
			assert.NotEqual(t, http.StatusUnauthorized, w.Code)
		})
	}
}

// routeExists reports whether the engine has a handler registered for the given
// method and concrete path, so a handler-produced 404 is never mistaken for a
// missing route.
func routeExists(r *gin.Engine, method, path string) bool {
	for _, ri := range r.Routes() {
		if ri.Method != method {
			continue
		}
		if matchRoutePattern(ri.Path, path) {
			return true
		}
	}
	return false
}

func matchRoutePattern(pattern, path string) bool {
	pp := strings.Split(strings.Trim(pattern, "/"), "/")
	cp := strings.Split(strings.Trim(path, "/"), "/")
	if len(pp) != len(cp) {
		return false
	}
	for i := range pp {
		if strings.HasPrefix(pp[i], ":") || strings.HasPrefix(pp[i], "*") {
			continue
		}
		if pp[i] != cp[i] {
			return false
		}
	}
	return true
}

// A member may read its own record but not another member's.
func TestMemberCannotReadAnotherMemberRecord(t *testing.T) {
	r, jwtManager := newTestRouter(t)
	token := memberToken(t, jwtManager, "member-1")

	for _, path := range []string{
		"/api/members/member-2",
		"/api/members/member-2/transactions",
		"/api/members/member-2/sessions",
		"/api/members/member-2/combos",
	} {
		t.Run(path, func(t *testing.T) {
			assert.Equal(t, http.StatusForbidden, do(r, "GET", path, token).Code)
		})
	}
}

// A refresh token is signed with the same key as an access token.
func TestRefreshTokenIsNotAccepted(t *testing.T) {
	r, jwtManager := newTestRouter(t)

	refresh, err := jwtManager.GenerateRefreshToken("u1", jwt.KindStaff)
	require.NoError(t, err)

	w := do(r, "GET", "/api/members", refresh)

	assert.Equal(t, http.StatusUnauthorized, w.Code)
}

// Vé giữa hai bước đăng nhập (mật khẩu đúng, chưa nhập mã 2 bước) không phải
// token truy cập: không được gọi API nào.
func TestTwoFactorChallengeIsNotAccepted(t *testing.T) {
	r, jwtManager := newTestRouter(t)

	challenge, err := jwtManager.GenerateTwoFactorToken("u1", time.Minute)
	require.NoError(t, err)

	for _, path := range []string{"/api/members", "/api/auth/me", "/api/route/getUserRoutes"} {
		assert.Equal(t, http.StatusUnauthorized, do(r, "GET", path, challenge).Code, path)
	}
}

func TestStaffWithoutClientAdminIsRejectedByAdminOnlyRoutes(t *testing.T) {
	r, jwtManager, mock := newTestRouterWithMock(t)

	// A staff account that has no client.admin permission.
	token, err := jwtManager.GenerateAccessToken("u1", "cashier", "staff", "r1", jwt.KindStaff,
		[]string{"members.view", "orders.view"})
	require.NoError(t, err)

	for _, path := range []string{"/api/backups", "/api/audit-logs", "/api/admin/notifications", "/api/systemManage/getUserList"} {
		t.Run(path, func(t *testing.T) {
			expectStaffPerms(mock, "u1", "members.view", "orders.view")
			assert.Equal(t, http.StatusForbidden, do(r, "GET", path, token).Code)
		})
	}
}

// Bốn nhóm back-office đòi client.admin CỘNG mã riêng: mã riêng một mình là
// chưa đủ. Menu (service.RouteService) đòi y như vậy; hai bên lệch thì vai trò
// chỉ có backups.view thấy mục Sao lưu rồi mở ra bị 403.
func TestBackOfficeNeedsClientAdminAsWellAsOwnCode(t *testing.T) {
	r, jwtManager, mock := newTestRouterWithMock(t)

	routes := []struct{ path, own string }{
		{"/api/backups", "backups.view"},
		{"/api/audit-logs", "audit.view"},
		{"/api/admin/notifications", "notifications.view"},
		{"/api/systemManage/getUserList", "system.users.view"},
	}
	for _, tc := range routes {
		t.Run(tc.path, func(t *testing.T) {
			ownOnly, err := jwtManager.GenerateAccessToken("u1", "custom", "custom", "r1", jwt.KindStaff, []string{tc.own})
			require.NoError(t, err)
			expectStaffPerms(mock, "u1", tc.own)
			assert.Equal(t, http.StatusForbidden, do(r, "GET", tc.path, ownOnly).Code, "thiếu client.admin")

			gateOnly, err := jwtManager.GenerateAccessToken("u1", "custom", "custom", "r1", jwt.KindStaff, []string{"client.admin"})
			require.NoError(t, err)
			expectStaffPerms(mock, "u1", "client.admin")
			assert.Equal(t, http.StatusForbidden, do(r, "GET", tc.path, gateOnly).Code, "thiếu %s", tc.own)

			both, err := jwtManager.GenerateAccessToken("u1", "custom", "custom", "r1", jwt.KindStaff, []string{"client.admin", tc.own})
			require.NoError(t, err)
			expectStaffPerms(mock, "u1", "client.admin", tc.own)
			// Qua cổng quyền rồi mới tới handler; DB giả có thể làm nó lỗi 500
			// nhưng không được là 403.
			assert.NotEqual(t, http.StatusForbidden, do(r, "GET", tc.path, both).Code)
		})
	}
}

// Quyền theo database chứ không theo token: sửa vai trò có hiệu lực ngay cho cả
// API lẫn menu, không phải đăng nhập lại. Token sống 24 giờ, nên trước đây quyền
// vừa cấp vẫn bị 403 và không hiện trong menu cho tới khi đăng nhập lại.
func TestStaffPermissionsFollowDatabaseNotToken(t *testing.T) {
	r, jwtManager, mock := newTestRouterWithMock(t)

	// Quyền vừa gỡ: token còn ghi, database đã bỏ.
	oldToken, err := jwtManager.GenerateAccessToken("u1", "cashier", "staff", "r1", jwt.KindStaff,
		[]string{"client.admin", "backups.view"})
	require.NoError(t, err)
	expectStaffPerms(mock, "u1", "members.view")
	assert.Equal(t, http.StatusForbidden, do(r, "GET", "/api/backups", oldToken).Code)

	// Quyền vừa cấp: token chưa có, database đã có.
	newToken, err := jwtManager.GenerateAccessToken("u1", "cashier", "staff", "r1", jwt.KindStaff, nil)
	require.NoError(t, err)
	expectStaffPerms(mock, "u1", "client.admin", "backups.view")
	assert.NotEqual(t, http.StatusForbidden, do(r, "GET", "/api/backups", newToken).Code)

	expectStaffPerms(mock, "u1", "client.admin", "backups.view")
	w := do(r, "GET", "/api/route/getUserRoutes", newToken)
	assert.Equal(t, http.StatusOK, w.Code)
	assert.Contains(t, w.Body.String(), `"vnet_backups"`)
}

func TestUnauthenticatedRequestsAreRejected(t *testing.T) {
	r, _ := newTestRouter(t)

	w := do(r, "GET", "/api/members", "")

	assert.Equal(t, http.StatusUnauthorized, w.Code)
}

// Swagger documents every endpoint and stays off in production.
func TestSwaggerNotRegisteredInReleaseMode(t *testing.T) {
	gin.SetMode(gin.TestMode)

	mockDB, _, err := sqlmock.New()
	require.NoError(t, err)
	t.Cleanup(func() { mockDB.Close() })
	db, err := gorm.Open(postgres.New(postgres.Config{Conn: mockDB}), &gorm.Config{})
	require.NoError(t, err)

	cfg := &config.Config{}
	cfg.Server.Mode = config.ModeRelease
	cfg.Server.UploadDir = t.TempDir()

	r := gin.New()
	Register(r, db, jwt.New("s", time.Hour, time.Hour, "t"), hub.New(nil), cfg)

	assert.Equal(t, http.StatusNotFound, do(r, "GET", "/swagger/index.html", "").Code)
}

// A member who learns another room's id must not be able to read it. Chat rooms
// are reachable by members by design, so the guard lives inside the handler.
func TestMemberCannotReachAnotherChatRoom(t *testing.T) {
	r, jwtManager := newTestRouter(t)
	token := memberToken(t, jwtManager, "member-1")

	// The mock database answers no rows, so the participant check fails closed
	// and the request is refused before any message is read.
	for _, tc := range []struct{ method, path string }{
		{"GET", "/api/chat/rooms/someone-elses-room/messages"},
		{"PUT", "/api/chat/rooms/someone-elses-room/read"},
	} {
		t.Run(tc.method+" "+tc.path, func(t *testing.T) {
			require.True(t, routeExists(r, tc.method, tc.path))
			w := do(r, tc.method, tc.path, token)
			assert.NotEqual(t, http.StatusOK, w.Code, "must not succeed for a non-participant")
		})
	}
}

// /api/health phải hỏi database: trước đây nó luôn trả "ok", nên bộ cài và
// Docker healthcheck báo khoẻ trong khi mọi API đều 500 vì mất kết nối DB.
func TestHealth_ReflectsDatabase(t *testing.T) {
	gin.SetMode(gin.TestMode)
	mockDB, mock, err := sqlmock.New(sqlmock.MonitorPingsOption(true))
	require.NoError(t, err)
	t.Cleanup(func() { _ = mockDB.Close() })
	db, err := gorm.Open(postgres.New(postgres.Config{Conn: mockDB}), &gorm.Config{DisableAutomaticPing: true})
	require.NoError(t, err)

	cfg := &config.Config{}
	cfg.Server.Mode = "test"
	cfg.Server.UploadDir = t.TempDir()
	r := gin.New()
	Register(r, db, jwt.New("test-secret", time.Hour, 7*24*time.Hour, "test"), hub.New(nil), cfg)

	mock.ExpectPing()
	w := do(r, http.MethodGet, "/api/health", "")
	assert.Equal(t, http.StatusOK, w.Code)
	assert.JSONEq(t, `{"code":0,"message":"success","data":{"status":"ok","version":"dev","schema":"ok"}}`, w.Body.String())

	service.SchemaError = "bước nào đó hỏng"
	t.Cleanup(func() { service.SchemaError = "" })
	mock.ExpectPing()
	w = do(r, http.MethodGet, "/api/health", "")
	assert.Equal(t, http.StatusOK, w.Code, "nâng database hỏng thì máy chủ vẫn phục vụ")
	assert.Contains(t, w.Body.String(), `"schema":"error"`)
	assert.NotContains(t, w.Body.String(), "bước nào đó hỏng", "endpoint không cần đăng nhập, không lộ chi tiết")

	mock.ExpectPing().WillReturnError(errors.New("connection refused"))
	w = do(r, http.MethodGet, "/api/health", "")
	assert.Equal(t, http.StatusServiceUnavailable, w.Code)
	assert.Contains(t, w.Body.String(), "db_down")

	assert.NoError(t, mock.ExpectationsWereMet())
}

// Một thao tác HTTP thành một dòng nhật ký có NGƯỜI LÀM — thứ mà 73 trên 127
// thao tác ghi ở tầng service đang thiếu.
func TestGhiThaoTacNhanVien(t *testing.T) {
	mockDB, mock, err := sqlmock.New()
	require.NoError(t, err)
	t.Cleanup(func() { _ = mockDB.Close() })
	db, err := gorm.Open(postgres.New(postgres.Config{Conn: mockDB}), &gorm.Config{})
	require.NoError(t, err)
	audit := service.NewAuditService(db)
	id := "3f9a1c2e-0000-4000-8000-000000000001"

	mock.ExpectBegin()
	mock.ExpectQuery(`INSERT INTO "audit_logs"`).
		WithArgs("request", "products", id, "u-1", "PUT /api/products/:id → 200", sqlmock.AnyArg(), "10.0.0.5").
		WillReturnRows(sqlmock.NewRows([]string{"id", "created_at"}).AddRow("a1", time.Now()))
	mock.ExpectCommit()
	ghiThaoTacNhanVien(audit, nil, middleware.StaffAction{
		UserID: "u-1", Method: "PUT", Route: "/api/products/:id", Path: "/api/products/" + id,
		EntityID: id, IP: "10.0.0.5", RequestID: "abc12345", Status: 200,
		Body: []byte(`{"price":12000}`),
	})

	// :id không phải uuid (cột uuid) thì bỏ, không được làm hỏng cả dòng.
	mock.ExpectBegin()
	mock.ExpectQuery(`INSERT INTO "audit_logs"`).
		WithArgs("request", "settings", nil, "u-1", "PUT /api/settings/:group → 403", sqlmock.AnyArg(), "10.0.0.5").
		WillReturnRows(sqlmock.NewRows([]string{"id", "created_at"}).AddRow("a2", time.Now()))
	mock.ExpectCommit()
	ghiThaoTacNhanVien(audit, nil, middleware.StaffAction{
		UserID: "u-1", Method: "PUT", Route: "/api/settings/:group", EntityID: "", IP: "10.0.0.5", Status: 403,
	})

	assert.NoError(t, mock.ExpectationsWereMet())
}

// Route nhịp tim không cần đăng nhập, nên trước đây ai trong mạng quán cũng gửi
// được nhịp tim cho máy bất kỳ: chọn giờ khởi động để phiên bị chốt lùi và hoàn
// tiền, ghi đè IP, và nhận mật khẩu VNC trong phản hồi. Nay nhịp tim tới từ IP
// khác IP của một máy đang báo đều thì bị từ chối trước khi ghi bất cứ gì.
func TestHeartbeatByCode_TuIPKhacThiTuChoi(t *testing.T) {
	r, _, mock := newTestRouterWithMock(t)
	vuaBao := time.Now().Add(-10 * time.Second)
	mock.ExpectQuery(`SELECT \* FROM "machines" WHERE machine_code = \$1`).
		WithArgs("MAY07", 1).
		WillReturnRows(sqlmock.NewRows([]string{"id", "machine_code", "status", "ip_address", "last_heartbeat"}).
			AddRow("m7", "MAY07", "in_use", "192.168.1.207", vuaBao))

	req := httptest.NewRequest("POST", "/api/machines/by-code/MAY07/heartbeat",
		strings.NewReader(`{"uptime":10670,"ip":"192.168.1.207"}`))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("X-Forwarded-For", "192.168.1.207") // tự khai, không được tin
	req.RemoteAddr = "192.168.1.230:50000"
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)

	assert.Equal(t, http.StatusForbidden, w.Code)
	assert.NotContains(t, w.Body.String(), "vnc_password")
	assert.NoError(t, mock.ExpectationsWereMet(), "không được ghi gì vào máy")
}

// /auth/qr-login từng đổi một mã hội viên (lộ qua WebSocket không cần token)
// thành token đăng nhập, không cần mật khẩu. Không ứng dụng nào còn gọi nó.
func TestQRLogin_DaGo(t *testing.T) {
	r, _, mock := newTestRouterWithMock(t)
	req := httptest.NewRequest("POST", "/api/auth/qr-login", strings.NewReader(`{"qr_code":"m1"}`))
	req.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)
	assert.NotEqual(t, http.StatusOK, w.Code)
	assert.NotContains(t, w.Body.String(), "access_token")
	assert.NoError(t, mock.ExpectationsWereMet(), "không được tra hội viên nào")
}

// member_id trong thân yêu cầu do máy trạm tự khai. Token hội viên mà gửi mã
// của người khác thì đơn vẫn phải đứng tên chính người gọi.
func TestOrderTopupRequest_TokenHoiVienChiChoChinhMinh(t *testing.T) {
	r, m, mock := newTestRouterWithMock(t)
	mock.MatchExpectationsInOrder(false)
	mock.ExpectBegin()
	mock.ExpectExec(`SELECT pg_advisory_xact_lock`).WillReturnResult(sqlmock.NewResult(0, 0))
	mock.ExpectQuery(`SELECT \* FROM "orders" WHERE order_code LIKE`).WillReturnRows(sqlmock.NewRows([]string{"id"}))
	// Cột thứ 4 của câu INSERT là member_id.
	args := []driver.Value{sqlmock.AnyArg(), sqlmock.AnyArg(), sqlmock.AnyArg(), "mem-1"}
	for range 12 {
		args = append(args, sqlmock.AnyArg())
	}
	mock.ExpectQuery(`INSERT INTO "orders" \("order_code","status","order_type","member_id",`).
		WithArgs(args...).
		WillReturnRows(sqlmock.NewRows([]string{"id"}).AddRow("o1"))
	mock.ExpectCommit()

	req := httptest.NewRequest("POST", "/api/orders/topup-request",
		strings.NewReader(`{"member_id":"mem-khac","amount":50000}`))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Bearer "+memberToken(t, m, "mem-1"))
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)

	assert.Equal(t, http.StatusCreated, w.Code, "đơn phải đứng tên người gọi, không phải mã tự khai: %s", w.Body.String())
}

// Màn hình khoá máy trạm chưa có token: các route mua bằng QR ở đó phải tới được handler
// mà không đăng nhập (handler tự kiểm mã máy + IP). Route hội viên tự mua combo thì vẫn
// đòi token.
func TestKioskQRRoutesKhongCanDangNhap(t *testing.T) {
	r, jwtManager := newTestRouter(t)
	for _, tc := range []struct{ method, path string }{
		{"GET", "/api/kiosk/qr-options?machine_code=MAY05"},
		{"POST", "/api/kiosk/qr"},
		{"GET", "/api/kiosk/qr/22222222-2222-2222-2222-222222222222?machine_code=MAY05&token=x"},
		{"POST", "/api/kiosk/qr/22222222-2222-2222-2222-222222222222/cancel"},
	} {
		t.Run(tc.method+" "+tc.path, func(t *testing.T) {
			require.True(t, routeExists(r, tc.method, strings.Split(tc.path, "?")[0]), "route is not registered")
			w := do(r, tc.method, tc.path, "")
			assert.NotEqual(t, http.StatusUnauthorized, w.Code)
			assert.NotEqual(t, http.StatusNotFound, w.Code)
		})
	}

	for _, tc := range []struct{ method, path string }{
		{"GET", "/api/qr/combos?machine_code=MAY05"},
		{"POST", "/api/qr/combos/33333333-3333-3333-3333-333333333333"},
	} {
		t.Run("can token "+tc.path, func(t *testing.T) {
			assert.Equal(t, http.StatusUnauthorized, do(r, tc.method, tc.path, "").Code)
			w := do(r, tc.method, tc.path, memberToken(t, jwtManager, "member-1"))
			assert.NotEqual(t, http.StatusUnauthorized, w.Code)
			assert.NotEqual(t, http.StatusForbidden, w.Code)
		})
	}
}

// Sau khi cập nhật máy chủ, trang còn mở từ bản cũ hỏi tệp build không còn: phải
// là 404, không phải index.html kèm 200. index.html thì không được dùng lại bản cũ.
func TestRegisterAdminUI_AfterUpgrade(t *testing.T) {
	gin.SetMode(gin.TestMode)
	r := gin.New()
	RegisterAdminUI(r, fstest.MapFS{
		"index.html":          {Data: []byte("<html>moi</html>")},
		"assets/index-NEW.js": {Data: []byte("export {}")},
	})

	w := do(r, "GET", "/assets/index-NEW.js", "")
	assert.Equal(t, http.StatusOK, w.Code)
	assert.Contains(t, w.Header().Get("Content-Type"), "javascript")

	w = do(r, "GET", "/assets/index-OLD.js", "")
	assert.Equal(t, http.StatusNotFound, w.Code)
	assert.NotContains(t, w.Body.String(), "<html>")

	for _, path := range []string{"/", "/vnet/machine-assets"} {
		w = do(r, "GET", path, "")
		assert.Equal(t, http.StatusOK, w.Code, path)
		assert.Equal(t, "<html>moi</html>", w.Body.String(), path)
		assert.Equal(t, "no-cache", w.Header().Get("Cache-Control"), path)
	}
}
