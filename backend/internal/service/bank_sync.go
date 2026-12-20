package service

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"math"
	"net/http"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/vnet/core/internal/model"
	"gorm.io/gorm/clause"
)

// Giao dịch tiền vào đến từ ThueAPI: ngân hàng → ThueAPI → webhook của Hub → quán.
// Máy chủ quán chỉ chạy trong mạng nội bộ nên không nhận webhook được. Hub giữ giao
// dịch, báo quán qua kênh sự kiện (KickBankSync), quán đọc theo số thứ tự tăng dần.
// Quán tắt hay rớt mạng thì lần đọc sau bắt bù, không mất tiền nào.

const (
	bankSyncGroup     = "bank_sync"
	bankSyncCursorKey = "cursor"
	bankProviderName  = "thueapi"
	// Đọc định kỳ phòng khi lỡ tin báo của Hub.
	bankSyncEvery = 15 * time.Second
	// Lỡ 3 lần đọc liên tiếp là mất kết nối: mã QR mới sẽ không xác nhận được tiền.
	qrSourceOfflineAfter = 50 * time.Second
	// Trước khi tạo mã thì hỏi Hub ngay lúc đó. Vừa hỏi xong trong chừng này thì dùng lại kết
	// quả, để nhiều người cùng bấm không dội Hub.
	qrCheckReuse   = 500 * time.Millisecond
	qrCheckTimeout = 6 * time.Second
)

// Vì sao lúc này chưa tạo mã QR được. Trang quản trị dịch từng mã (vnetPages.qrPay.reasons).
const (
	qrOff             = "off"               // công tắc tắt
	qrNoAccount       = "no_account"        // chưa cài tài khoản nhận tiền
	qrHubNotConnected = "hub_not_connected" // quán chưa nối Hub
	qrHubKey          = "hub_key"           // Hub không nhận key của quán
	qrHubNoSource     = "hub_no_source"     // Hub chưa có nguồn giao dịch cho quán này
	qrHubDown         = "hub_down"          // không đọc được Hub
	qrBankDown        = "bank_down"         // Hub không đọc được ThueAPI
	qrBankDenied      = "bank_denied"       // ThueAPI từ chối khoá của Hub
	qrBankExpired     = "bank_expired"      // gói ThueAPI hết hạn
	qrBankUnlinked    = "bank_unlinked"     // ThueAPI mất liên kết với tài khoản nhận tiền
	qrBankMismatch    = "bank_mismatch"     // tài khoản nhận tiền không có trong ThueAPI
	qrSaveFailed      = "save_failed"       // quán đọc được giao dịch mà không lưu được
)

// Không đi theo chuyển hướng: key quán chỉ gửi đúng tới địa chỉ Hub đã cài.
var bankSyncClient = &http.Client{
	Timeout:       10 * time.Second,
	CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
}

var (
	// Mã nạp: VN + 6 ký tự, bỏ 0/O, 1/I/L cho khỏi đọc nhầm (xem taoMaNap).
	reQRCode     = regexp.MustCompile(`VN[2-9A-HJKMNP-Z]{6}`)
	reSeparators = regexp.MustCompile(`[\s.\-_/]`)
	bankTimezone = time.FixedZone("ICT", 7*60*60)
)

// Mã ngân hàng của ThueAPI → mã trong qrBanks.
var bankFromGateway = map[string]string{"MBB": "mb", "VCB": "vcb"}

type hubBankEvent struct {
	Seq             int64  `json:"seq"`
	TxID            string `json:"tx_id"`
	Bank            string `json:"bank"`
	BankRef         string `json:"bank_ref"`
	Amount          int64  `json:"amount"`
	Content         string `json:"content"`
	Direction       string `json:"direction"`
	TransactionDate string `json:"transaction_date"`
}

// hubBankSource: Hub cho biết nó có đang đọc được giao dịch từ ThueAPI không. Hub bản cũ
// không gửi phần này (nil).
type hubBankSource struct {
	State    string `json:"state"`
	Accounts []struct {
		Last4  string `json:"last4"`
		Active bool   `json:"active"`
	} `json:"accounts"`
}

// checked: Hub có tự kiểm ThueAPI không (Hub bản cũ, hay Hub chỉ có webhook thì không).
func (b *hubBankSource) checked() bool { return b != nil && b.State != "unchecked" }

// reason: vì sao tiền chuyển vào tài khoản này lúc này không được ghi nhận; rỗng là được.
func (b *hubBankSource) reason(accountNo string) string {
	if !b.checked() {
		return ""
	}
	switch b.State {
	case "ok":
	case "denied":
		return qrBankDenied
	case "expired":
		return qrBankExpired
	case "off":
		return qrHubNoSource
	default: // "down", "checking"
		return qrBankDown
	}
	if len(b.Accounts) == 0 { // Hub chưa đọc được danh sách
		return ""
	}
	out := qrBankMismatch
	for _, a := range b.Accounts {
		if !strings.HasSuffix(accountNo, a.Last4) {
			continue
		}
		if a.Active {
			return ""
		}
		out = qrBankUnlinked
	}
	return out
}

// bankReadError là lỗi đọc Hub kèm lý do ở trên.
type bankReadError struct {
	reason string
	msg    string
}

func (e *bankReadError) Error() string { return e.msg }

// qrCodesIn trả về mọi chuỗi có dạng mã nạp trong nội dung, cả khi ngân hàng
// người gửi chèn dấu cách hay dấu chấm vào giữa. Có thể lẫn chuỗi không phải
// mã (vd. đuôi tên người): nơi gọi chỉ nhận chuỗi trùng một yêu cầu đang chờ.
func qrCodesIn(content string) []string {
	upper := strings.ToUpper(content)
	seen := map[string]bool{}
	var out []string
	for _, s := range []string{upper, reSeparators.ReplaceAllString(upper, "")} {
		for _, c := range reQRCode.FindAllString(s, -1) {
			if !seen[c] {
				seen[c] = true
				out = append(out, c)
			}
		}
	}
	return out
}

func clip(s string, n int) string {
	r := []rune(s)
	if len(r) > n {
		return string(r[:n])
	}
	return s
}

func bankEventHash(txID string) string {
	sum := sha256.Sum256([]byte(bankProviderName + "\n" + txID))
	return hex.EncodeToString(sum[:])
}

func (s *QRPayService) notificationFrom(e hubBankEvent) model.BankNotification {
	n := model.BankNotification{
		ReceivedAt: s.now(),
		Package:    bankProviderName,
		Text:       e.Content,
		Hash:       bankEventHash(e.TxID),
		Bank:       bankFromGateway[e.Bank],
		Amount:     e.Amount,
		Incoming:   true,
		BankRef:    clip(e.BankRef, 60),
		Content:    e.Content,
		Status:     model.BankNotifUnmatched,
	}
	if t, err := time.ParseInLocation("2006-01-02 15:04:05", e.TransactionDate, bankTimezone); err == nil {
		n.PostedAt = &t
	}
	return n
}

// ingestBankEvent lưu một giao dịch tiền vào và, nếu được, khớp nó với một mã nạp
// đang chờ. Đọc lại cùng giao dịch (Hash) thì bỏ qua, nên không bao giờ cộng hai lần.
func (s *QRPayService) ingestBankEvent(e hubBankEvent) error {
	if e.Direction != "IN" {
		return nil
	}
	n := s.notificationFrom(e)
	// Khoản đã ghi từ hồi còn đọc thông báo điện thoại có cùng nội dung và số tiền: không ghi lần nữa.
	var seen int64
	if err := s.db.Model(&model.BankNotification{}).
		Where("package <> ? AND amount = ? AND content = ?", bankProviderName, n.Amount, n.Content).Count(&seen).Error; err != nil {
		return err
	}
	if seen > 0 {
		return nil
	}
	res := s.db.Clauses(clause.OnConflict{Columns: []clause.Column{{Name: "hash"}}, DoNothing: true}).Create(&n)
	if res.Error != nil {
		return res.Error
	}
	if res.RowsAffected == 0 {
		return nil
	}
	s.match(&n)
	s.changed("bank-notifications")
	return nil
}

// readHub đọc từ Hub các giao dịch sau số thứ tự after, và ghi nhớ kết quả: đọc được không,
// Hub nói gì về ThueAPI.
func (s *QRPayService) readHub(ctx context.Context, after int64) ([]hubBankEvent, error) {
	events, source, err := s.fetchBankEvents(ctx, after)
	if err != nil && errors.Is(ctx.Err(), context.Canceled) {
		return nil, err // máy chủ đang tắt, không phải Hub hỏng
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.lastTry, s.readReason = s.now(), ""
	if err != nil {
		s.readReason = qrHubDown
		var re *bankReadError
		if errors.As(err, &re) {
			s.readReason = re.reason
		}
		return nil, err
	}
	s.lastSync, s.source = s.lastTry, source
	return events, nil
}

func (s *QRPayService) fetchBankEvents(ctx context.Context, after int64) ([]hubBankEvent, *hubBankSource, error) {
	chuaNoi := &bankReadError{reason: qrHubNotConnected, msg: "quán chưa nối Hub"}
	if s.hubAccess == nil {
		return nil, nil, chuaNoi
	}
	base, key := s.hubAccess()
	if base == "" || key == "" {
		return nil, nil, chuaNoi
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, base+"/api/bank-events?after="+strconv.FormatInt(after, 10), nil)
	if err != nil {
		return nil, nil, err
	}
	req.Header.Set(GameCatalogKeyHeader, key)
	res, err := bankSyncClient.Do(req)
	if err != nil {
		return nil, nil, err
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		_, _ = io.Copy(io.Discard, res.Body)
		e := &bankReadError{reason: qrHubDown, msg: fmt.Sprintf("Hub trả %d", res.StatusCode)}
		switch res.StatusCode {
		case http.StatusUnauthorized:
			e.reason = qrHubKey
		case http.StatusNotFound:
			e.reason = qrHubNoSource
		}
		return nil, nil, e
	}
	var body struct {
		Events []hubBankEvent `json:"events"`
		Source *hubBankSource `json:"source"`
	}
	if err := json.NewDecoder(res.Body).Decode(&body); err != nil {
		return nil, nil, err
	}
	return body.Events, body.Source, nil
}

// sourceReason: vì sao lúc này tiền QR không được ghi nhận, theo những lần đọc gần đây;
// rỗng là được. Rớt mạng một hai lần đọc thì chưa tính, Hub đã trả lời rõ (key sai...) thì
// tính ngay.
func (s *QRPayService) sourceReason(accountNo string) string {
	s.mu.Lock()
	defer s.mu.Unlock()
	switch {
	case s.readReason != "" && s.readReason != qrHubDown:
		return s.readReason
	case !s.sourceOnline(s.now()):
		return qrHubDown
	case s.saveFailed:
		return qrSaveFailed
	}
	return s.source.reason(accountNo)
}

// checkSource như sourceReason nhưng hỏi Hub ngay lúc này, và lần hỏi này hỏng là hỏng.
// Dùng trước khi tạo mã: khách sắp chuyển tiền thật.
func (s *QRPayService) checkSource(accountNo string) string {
	// Nhiều người cùng tạo mã thì chỉ một lần hỏi Hub, kể cả khi Hub treo.
	s.checkMu.Lock()
	defer s.checkMu.Unlock()
	s.mu.Lock()
	fresh := !s.lastTry.IsZero() && s.now().Sub(s.lastTry) < qrCheckReuse
	s.mu.Unlock()
	if !fresh {
		ctx, cancel := context.WithTimeout(context.Background(), qrCheckTimeout)
		defer cancel()
		// Chỉ hỏi tình trạng, không lấy giao dịch: việc đó của RunBankSync.
		_, _ = s.readHub(ctx, math.MaxInt64)
		s.watchSource(accountNo)
	}
	s.mu.Lock()
	failed := s.readReason
	s.mu.Unlock()
	if failed != "" {
		return failed
	}
	return s.sourceReason(accountNo)
}

func (s *QRPayService) bankCursor() int64 {
	return settingInt(settingsGroup(s.db, bankSyncGroup), bankSyncCursorKey, 0)
}

func (s *QRPayService) saveBankCursor(seq int64) error {
	value := strconv.FormatInt(seq, 10)
	row := model.SystemSetting{GroupName: bankSyncGroup, Key: bankSyncCursorKey, Value: value}
	return s.db.Clauses(clause.OnConflict{
		Columns:   []clause.Column{{Name: "group_name"}, {Name: "key"}},
		DoUpdates: clause.Assignments(map[string]interface{}{"value": value, "updated_at": s.now()}),
	}).Create(&row).Error
}

// syncBankEvents đọc hết giao dịch mới. Lỗi ở một giao dịch thì dừng lại, không
// nhích số thứ tự, lần sau đọc lại đúng giao dịch đó.
func (s *QRPayService) syncBankEvents(ctx context.Context) error {
	cursor := s.bankCursor()
	for {
		events, err := s.readHub(ctx, cursor)
		if err != nil {
			return err
		}
		if len(events) == 0 {
			s.setSaveFailed(false)
			return nil
		}
		for _, e := range events {
			if err := s.ingestBankEvent(e); err != nil {
				s.setSaveFailed(true)
				return fmt.Errorf("giao dịch %d: %w", e.Seq, err)
			}
			cursor = e.Seq
			if err := s.saveBankCursor(cursor); err != nil {
				s.setSaveFailed(true)
				return err
			}
		}
	}
}

func (s *QRPayService) setSaveFailed(failed bool) {
	s.mu.Lock()
	s.saveFailed = failed
	s.mu.Unlock()
}

// KickBankSync: Hub vừa báo có giao dịch mới.
func (s *QRPayService) KickBankSync() {
	select {
	case s.kick <- struct{}{}:
	default:
	}
}

// watchSource báo trang quản trị khi vừa mất hay có lại nguồn giao dịch, hay hỏng vì lý do khác.
func (s *QRPayService) watchSource(accountNo string) {
	reason := s.sourceReason(accountNo)
	s.mu.Lock()
	flipped := reason != s.lastReason
	s.lastReason = reason
	s.mu.Unlock()
	if flipped {
		s.changed("qr")
	}
}

// RunBankSync chạy cho tới khi ctx kết thúc.
func (s *QRPayService) RunBankSync(ctx context.Context) {
	// Khoá của điện thoại đã bỏ. GET /settings/:group mở cho mọi tài khoản nên không để nó nằm lại.
	s.db.Where("group_name = ? AND key = ?", QRPaymentGroup, "device_key").Delete(&model.SystemSetting{})
	t := time.NewTicker(bankSyncEvery)
	defer t.Stop()
	lastErr := ""
	for {
		msg := ""
		if err := s.syncBankEvents(ctx); err != nil && ctx.Err() == nil {
			msg = err.Error()
		}
		if msg != "" && msg != lastErr {
			log.Printf("[qr] đọc giao dịch ngân hàng: %s", msg)
		}
		lastErr = msg
		s.watchSource(s.config().AccountNo)
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		case <-s.kick:
		}
	}
}
