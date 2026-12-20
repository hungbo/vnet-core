package service

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"

	"github.com/DATA-DOG/go-sqlmock"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

const (
	qrTestMember   = "44444444-4444-4444-4444-444444444444"
	qrTestAccount  = "0123456789"
	cauTamHong     = "Tạm thời chưa nhận được chuyển khoản bằng QR, vui lòng trả tiền mặt ở quầy"
	cauQuanChuaBat = "Quán chưa nhận thanh toán bằng QR, vui lòng trả tiền mặt ở quầy"
)

func expectCaiDatQR(mock sqlmock.Sqlmock, bat bool, soTK string) {
	mock.ExpectQuery(`SELECT \* FROM "system_settings" WHERE group_name = \$1`).WithArgs(QRPaymentGroup).
		WillReturnRows(sqlmock.NewRows([]string{"group_name", "key", "value"}).
			AddRow(QRPaymentGroup, "enabled", fmt.Sprint(bat)).AddRow(QRPaymentGroup, "bank", "mb").AddRow(QRPaymentGroup, "account_no", soTK))
}

// hubGia là Hub giả: trả đúng mã và thân đang đặt, đếm số lần bị hỏi.
type hubGia struct {
	*httptest.Server
	status int
	body   string
	hoi    atomic.Int32
}

func newHubGia(t *testing.T, status int, body string) *hubGia {
	h := &hubGia{status: status, body: body}
	h.Server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		h.hoi.Add(1)
		w.WriteHeader(h.status)
		_, _ = w.Write([]byte(h.body))
	}))
	t.Cleanup(h.Close)
	return h
}

func nguon(state, accounts string) string {
	return `{"events":[],"source":{"state":"` + state + `","accounts":[` + accounts + `]}}`
}

// Mọi đường tạo mã QR. Với yêu cầu ở đây, qua được cửa chung thì từng đường dừng ngay ở
// bước kiểm kế tiếp của nó (quaCua), chưa đụng tới đơn nào.
var duongTaoMa = []struct {
	ten    string
	truoc  func(mock sqlmock.Sqlmock) // truy vấn trước cửa chung
	sau    func(mock sqlmock.Sqlmock) // truy vấn sau cửa chung, khi qua được
	tao    func(s *QRPayService) error
	quaCua string
}{
	{
		ten: "nap tien (quay va hoi vien)",
		tao: func(s *QRPayService) error {
			_, err := s.CreateTopup(CreateQRTopupRequest{MemberID: qrTestMember, Amount: 1}, "")
			return err
		},
		quaCua: "số tiền nạp QR phải từ",
	},
	{
		ten: "tra don",
		tao: func(s *QRPayService) error {
			_, err := s.PayOrder("khong-phai-uuid", qrTestMember)
			return err
		},
		quaCua: "không tìm thấy đơn hàng",
	},
	{
		ten: "hoi vien mua combo",
		sau: expectMayKiosk,
		tao: func(s *QRPayService) error {
			_, err := s.BuyCombo("khong-phai-uuid", qrTestMember, "MAY05")
			return err
		},
		quaCua: "không tìm thấy gói cước",
	},
	{
		ten:   "man hinh khoa: tai khoan cu",
		truoc: expectMayKiosk,
		tao: func(s *QRPayService) error {
			_, err := s.KioskCreate(KioskQRRequest{MachineCode: "MAY05", Kind: kioskKindTopup, Amount: 20000, Username: "hieu4"}, "192.168.1.205")
			return err
		},
		quaCua: "nhập đủ tài khoản và mật khẩu",
	},
	{
		ten:   "man hinh khoa: khach moi nap",
		truoc: expectMayKiosk,
		tao: func(s *QRPayService) error {
			_, err := s.KioskCreate(KioskQRRequest{MachineCode: "MAY05", Kind: kioskKindTopup, Amount: 1}, "192.168.1.205")
			return err
		},
		quaCua: "số tiền nạp QR phải từ",
	},
	{
		ten:   "man hinh khoa: khach moi mua combo",
		truoc: expectMayKiosk,
		tao: func(s *QRPayService) error {
			_, err := s.KioskCreate(KioskQRRequest{MachineCode: "MAY05", Kind: kioskKindCombo, ComboID: "khong-phai-uuid"}, "192.168.1.205")
			return err
		},
		quaCua: "không tìm thấy gói cước",
	},
}

func qrTestSvc(t *testing.T, hubURL, key string) (*QRPayService, sqlmock.Sqlmock) {
	db, mock := newMockDB(t)
	s := NewQRPayService(db, nil, &AuditService{db: db}, nil, nil).
		WithKiosk(&ComboService{db: db}, nil, &AuthService{db: db}).
		WithHubAccess(func() (string, string) { return hubURL, key })
	return s, mock
}

// Từng kiểu hỏng, ở từng đường tạo mã: bị chặn trước khi đụng tới đơn hay mã nào (sqlmock
// báo lỗi nếu có truy vấn thừa), khách thấy câu bảo trả tiền mặt, trang quản trị biết hỏng ở
// khâu nào. Quán vừa đọc được Hub 10 giây trước, nên chặn được là nhờ hỏi lại ngay lúc tạo.
func TestQRPay_HongThiKhongTaoMa(t *testing.T) {
	const dung = `{"last4":"6789","active":true}`
	cases := []struct {
		ten     string
		tat     bool // công tắc tắt
		soTK    string
		status  int
		body    string
		hubTat  bool
		chuaNoi bool
		luuHong bool
		reason  string
		cau     string
		hoiHub  int32
	}{
		{ten: "cong tac tat", tat: true, status: 200, body: nguon("ok", dung), reason: qrOff, cau: cauQuanChuaBat},
		{ten: "chua cai tai khoan", soTK: "-", status: 200, body: nguon("ok", dung), reason: qrNoAccount, cau: cauQuanChuaBat},
		{ten: "quan chua noi Hub", chuaNoi: true, reason: qrHubNotConnected, cau: cauTamHong},
		{ten: "Hub tat", hubTat: true, reason: qrHubDown, cau: cauTamHong},
		{ten: "Hub loi 500", status: 500, reason: qrHubDown, cau: cauTamHong, hoiHub: 1},
		{ten: "bi chan truoc khi toi Hub", status: 403, body: "<html>", reason: qrHubDown, cau: cauTamHong, hoiHub: 1},
		{ten: "Hub tra trang la", status: 200, body: "<html>", reason: qrHubDown, cau: cauTamHong, hoiHub: 1},
		{ten: "key quan sai", status: 401, body: `{"data":{"reason":"key_invalid"}}`, reason: qrHubKey, cau: cauTamHong, hoiHub: 1},
		{ten: "Hub khong co nguon cho quan nay", status: 404, reason: qrHubNoSource, cau: cauTamHong, hoiHub: 1},
		{ten: "Hub chua cai ThueAPI", status: 200, body: nguon("off", ""), reason: qrHubNoSource, cau: cauTamHong, hoiHub: 1},
		{ten: "ThueAPI loi", status: 200, body: nguon("down", dung), reason: qrBankDown, cau: cauTamHong, hoiHub: 1},
		{ten: "Hub chua doc xong ThueAPI", status: 200, body: nguon("checking", ""), reason: qrBankDown, cau: cauTamHong, hoiHub: 1},
		{ten: "ThueAPI tu choi khoa", status: 200, body: nguon("denied", dung), reason: qrBankDenied, cau: cauTamHong, hoiHub: 1},
		{ten: "goi ThueAPI het han", status: 200, body: nguon("expired", dung), reason: qrBankExpired, cau: cauTamHong, hoiHub: 1},
		{ten: "tai khoan mat lien ket", status: 200, body: nguon("ok", `{"last4":"6789","active":false}`), reason: qrBankUnlinked, cau: cauTamHong, hoiHub: 1},
		{ten: "cai nham so tai khoan", status: 200, body: nguon("ok", `{"last4":"0000","active":true}`), reason: qrBankMismatch, cau: cauTamHong, hoiHub: 1},
		{ten: "quan khong luu duoc giao dich", status: 200, body: nguon("ok", dung), luuHong: true, reason: qrSaveFailed, cau: cauTamHong, hoiHub: 1},
	}
	for _, c := range cases {
		for _, d := range duongTaoMa {
			t.Run(c.ten+"/"+d.ten, func(t *testing.T) {
				h := newHubGia(t, c.status, c.body)
				url, key := h.URL, "khoa-quan"
				if c.chuaNoi {
					url, key = "", ""
				}
				if c.hubTat {
					h.Close()
				}
				s, mock := qrTestSvc(t, url, key)
				s.lastSync = time.Now().Add(-10 * time.Second)
				s.lastTry = s.lastSync
				s.saveFailed = c.luuHong
				soTK := qrTestAccount
				if c.soTK == "-" {
					soTK = ""
				}
				if d.truoc != nil {
					d.truoc(mock)
				}
				expectCaiDatQR(mock, !c.tat, soTK)

				assert.EqualError(t, d.tao(s), c.cau)
				require.NoError(t, mock.ExpectationsWereMet())
				assert.Equal(t, c.hoiHub, h.hoi.Load())
				if c.reason == qrHubDown {
					// Rớt một lần thì nút chưa ẩn (đỡ nhấp nháy), quá hạn mới tính là mất kết nối.
					s.lastSync = time.Now().Add(-qrSourceOfflineAfter)
				}
				cfg := QRConfig{Enabled: !c.tat, Bank: "mb", AccountNo: soTK}
				assert.Equal(t, c.reason, s.notReadyReason(cfg))
			})
		}
	}
}

// Chạy tốt, kể cả với Hub bản cũ hay Hub chỉ có webhook (không biết gì về ThueAPI).
func TestQRPay_ThongThiTaoMaDuoc(t *testing.T) {
	for ten, body := range map[string]string{
		"du ca":                       nguon("ok", `{"last4":"0000","active":false},{"last4":"6789","active":true}`),
		"Hub chua doc duoc tai khoan": nguon("ok", ""),
		"Hub chi co webhook":          nguon("unchecked", ""),
		"Hub ban cu":                  `{"events":[]}`,
	} {
		for _, d := range duongTaoMa {
			t.Run(ten+"/"+d.ten, func(t *testing.T) {
				h := newHubGia(t, 200, body)
				s, mock := qrTestSvc(t, h.URL, "khoa-quan") // máy chủ quán vừa khởi động, chưa đọc Hub lần nào
				if d.truoc != nil {
					d.truoc(mock)
				}
				expectCaiDatQR(mock, true, qrTestAccount)
				if d.sau != nil {
					d.sau(mock)
				}
				assert.ErrorContains(t, d.tao(s), d.quaCua)
				require.NoError(t, mock.ExpectationsWereMet())
				assert.EqualValues(t, 1, h.hoi.Load())
			})
		}
	}
}

// Nút ở máy trạm theo cùng một cửa, nhưng không hỏi Hub: mọi máy trạm hỏi mỗi phút.
func TestQRPay_MoiKhachTheoCungCongTac(t *testing.T) {
	h := newHubGia(t, 200, nguon("ok", ""))
	hoi := func(tao func(s *QRPayService) (*KioskOptions, error), bat bool, lastSync time.Time) *KioskOptions {
		s, mock := qrTestSvc(t, h.URL, "khoa-quan")
		s.lastSync = lastSync
		expectMayKiosk(mock)
		expectCaiDatQR(mock, bat, qrTestAccount)
		if bat && !lastSync.IsZero() {
			mock.MatchExpectationsInOrder(false)
			mock.ExpectQuery(`SELECT \* FROM "system_settings" WHERE group_name = \$1`).WithArgs("topup").WillReturnRows(sqlmock.NewRows([]string{"key"}))
			mock.ExpectQuery(`SELECT \* FROM "combos"`).WillReturnRows(sqlmock.NewRows([]string{"id"}))
		}
		o, err := tao(s)
		require.NoError(t, err)
		return o
	}
	for ten, tao := range map[string]func(s *QRPayService) (*KioskOptions, error){
		"man hinh khoa": func(s *QRPayService) (*KioskOptions, error) { return s.KioskOptions("MAY05", "192.168.1.205") },
		"dang choi":     func(s *QRPayService) (*KioskOptions, error) { return s.MemberCombos("MAY05") },
	} {
		t.Run(ten, func(t *testing.T) {
			assert.True(t, hoi(tao, true, time.Now()).Ready)
			o := hoi(tao, false, time.Now())
			assert.False(t, o.Ready)
			assert.Equal(t, cauQuanChuaBat, o.Reason)
			o = hoi(tao, true, time.Time{})
			assert.False(t, o.Ready)
			assert.Equal(t, cauTamHong, o.Reason)
		})
	}
	assert.Zero(t, h.hoi.Load())
}

// Tạo mã liên tiếp thì không dội Hub; hết hạn dùng lại thì hỏi lại.
func TestQRPay_CheckSourceDungLai(t *testing.T) {
	h := newHubGia(t, 200, nguon("ok", ""))
	s, _ := qrTestSvc(t, h.URL, "khoa-quan")
	now := time.Now()
	s.now = func() time.Time { return now }
	assert.Empty(t, s.checkSource(qrTestAccount))
	h.status = 500
	assert.Empty(t, s.checkSource(qrTestAccount))
	assert.EqualValues(t, 1, h.hoi.Load())

	now = now.Add(qrCheckReuse)
	assert.Equal(t, qrHubDown, s.checkSource(qrTestAccount))
	assert.Equal(t, qrHubDown, s.checkSource(qrTestAccount), "vừa hỏng xong cũng dùng lại, không bắt người sau chờ")
	assert.EqualValues(t, 2, h.hoi.Load())
	assert.Empty(t, s.sourceReason(qrTestAccount), "hỏng lẻ một lần chưa ẩn nút")
}

// Đọc được giao dịch mà không lưu được thì tiền cũng không vào: QR phải dừng, và tự dùng lại
// khi lưu được.
func TestQRPay_KhongLuuDuocGiaoDich(t *testing.T) {
	h := newHubGia(t, 200, `{"events":[{"seq":5,"tx_id":"1","bank":"MBB","amount":2000,"content":"x","direction":"IN"}],"source":{"state":"ok"}}`)
	s, mock := qrTestSvc(t, h.URL, "khoa-quan")
	cursor := func() {
		mock.ExpectQuery(`SELECT \* FROM "system_settings" WHERE group_name = \$1`).WithArgs(bankSyncGroup).WillReturnRows(sqlmock.NewRows([]string{"key"}))
	}
	cursor()
	mock.ExpectQuery(`SELECT count\(\*\) FROM "bank_notifications"`).WillReturnError(errors.New("hết chỗ trống"))
	assert.ErrorContains(t, s.syncBankEvents(context.Background()), "giao dịch 5")
	assert.Equal(t, qrSaveFailed, s.sourceReason(qrTestAccount))

	h.body = nguon("ok", "")
	cursor()
	require.NoError(t, s.syncBankEvents(context.Background()))
	assert.Empty(t, s.sourceReason(qrTestAccount))
}

// Đơn nạp đã tạo mà không sinh được mã thì đơn bị huỷ, không treo ở trang Đơn hàng.
func TestQRPay_KhongSinhDuocMaThiHuyDon(t *testing.T) {
	const donID = "55555555-5555-5555-5555-555555555555"
	h := newHubGia(t, 200, nguon("ok", ""))
	s, mock := qrTestSvc(t, h.URL, "khoa-quan")
	s.orders = &OrderService{db: s.db, audit: s.audit}
	expectCaiDatQR(mock, true, qrTestAccount)
	mock.ExpectQuery(`SELECT "id" FROM "members"`).WillReturnRows(sqlmock.NewRows([]string{"id"}).AddRow(qrTestMember))
	mock.ExpectBegin()
	mock.ExpectExec(`SELECT pg_advisory_xact_lock`).WillReturnResult(sqlmock.NewResult(0, 0))
	mock.ExpectQuery(`SELECT \* FROM "orders" WHERE order_code LIKE`).WillReturnRows(sqlmock.NewRows([]string{"id"}))
	mock.ExpectQuery(`INSERT INTO "orders"`).WillReturnRows(sqlmock.NewRows([]string{"id"}).AddRow(donID))
	mock.ExpectCommit()
	mock.ExpectQuery(`SELECT \* FROM "order_items"`).WillReturnRows(sqlmock.NewRows([]string{"id"}))
	mock.ExpectBegin()
	mock.ExpectQuery(`INSERT INTO "audit_logs"`).WillReturnRows(sqlmock.NewRows([]string{"id"}).AddRow("a"))
	mock.ExpectCommit()
	for range 5 {
		mock.ExpectBegin()
		mock.ExpectQuery(`INSERT INTO "qr_requests"`).WillReturnError(errors.New("hết chỗ trống"))
		mock.ExpectRollback()
	}
	mock.ExpectQuery(`SELECT "id","order_type" FROM "orders"`).WillReturnRows(sqlmock.NewRows([]string{"id", "order_type"}).AddRow(donID, "topup"))
	mock.ExpectBegin()
	mock.ExpectExec(`UPDATE "orders" SET "status"=\$1`).WithArgs("cancelled", donID, "pending", "topup").WillReturnResult(sqlmock.NewResult(0, 1))
	mock.ExpectCommit()

	_, err := s.CreateTopup(CreateQRTopupRequest{MemberID: qrTestMember, Amount: 20000}, "")
	assert.ErrorContains(t, err, "hết chỗ trống")
	require.NoError(t, mock.ExpectationsWereMet())
}
