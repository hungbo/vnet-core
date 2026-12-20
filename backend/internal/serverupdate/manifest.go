// Package serverupdate để vnet-server tự cập nhật từ GitHub Release: tìm bản mới đã ký (feed.go), tải và kiểm
// tệp (download.go), rồi thay vnet-server.exe và tự quay về bản cũ khi bản mới không khoẻ (apply.go).
//
// Kế hoạch và lý do của từng lựa chọn: research/tu-cap-nhat-server-plan.md; cách phát hành: docs/PHAT-HANH.md.
package serverupdate

import (
	"bytes"
	"crypto/ed25519"
	"crypto/sha512"
	"encoding/base64"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"strconv"
	"strings"
)

// Tệp trong mỗi Release máy chủ. Bản kê và chữ ký do cmd/ky-phat-hanh đăng lên sau khi CI dựng xong; thiếu
// một trong hai thì không quán nào thấy bản đó.
const (
	ManifestName  = "update.json"
	SignatureName = "update.json.sig"
	TagPrefix     = "server-"
	ExeName       = "vnet-server.exe"
	// SignNamespace là tham số -n của ssh-keygen: chữ ký làm cho việc khác bằng cùng khoá không dùng được ở đây.
	SignNamespace = "vnet-server-update"
)

const (
	manifestVersion = 1
	maxPackageSize  = 300 << 20
	// TimeFormat của signed_at.
	TimeFormat = "2006-01-02T15:04:05Z07:00"
)

// Manifest là nội dung update.json, phần được ký.
type Manifest struct {
	V       int    `json:"v"`
	Version string `json:"version"`
	File    string `json:"file"`
	Size    int64  `json:"size"`
	SHA256  string `json:"sha256"`
	// ExeSHA256 là băm của vnet-server.exe trong zip: kiểm lại ngay trước khi thay, lúc zip đã giải nén.
	ExeSHA256 string `json:"exe_sha256"`
	// MinFrom là bản thấp nhất được chỉ thay exe. Quán ở bản thấp hơn phải chạy bộ cài (đổi PostgreSQL, đổi
	// bước cài đặt). Giá trị này chỉ tăng qua các bản, nên quán nhảy cóc nhiều bản vẫn được chặn đúng.
	MinFrom  string `json:"min_from"`
	Notes    string `json:"notes"`
	SignedAt string `json:"signed_at"`
}

// PackageName là tên tệp zip của một bản.
func PackageName(version string) string { return "vnet-server-" + version + ".zip" }

// SetupName là tên bộ cài đầy đủ của một bản.
func SetupName(version string) string { return "vnet-server-setup-" + version + ".exe" }

var (
	versionRe = regexp.MustCompile(`^(0|[1-9]\d{0,5})\.(0|[1-9]\d{0,5})\.(0|[1-9]\d{0,5})$`)
	sha256Re  = regexp.MustCompile(`^[0-9a-f]{64}$`)
)

// ValidVersion: đúng dạng X.Y.Z. Bản dựng riêng ("dev", "1.1.34-thu") không hợp lệ và không được mời cập nhật.
func ValidVersion(v string) bool { return versionRe.MatchString(v) }

// CompareVersions so hai số bản hợp lệ, trả -1, 0, 1.
func CompareVersions(a, b string) int {
	pa, pb := strings.Split(a, "."), strings.Split(b, ".")
	for i := 0; i < len(pa) && i < len(pb); i++ {
		x, _ := strconv.Atoi(pa[i])
		y, _ := strconv.Atoi(pb[i])
		if x != y {
			if x > y {
				return 1
			}
			return -1
		}
	}
	return 0
}

// Check kiểm các trường của bản kê.
func (m *Manifest) Check() error {
	switch {
	case m.V != manifestVersion:
		return fmt.Errorf("bản kê phiên bản %d, máy chủ này chỉ hiểu phiên bản %d", m.V, manifestVersion)
	case !ValidVersion(m.Version):
		return fmt.Errorf("số bản %q không có dạng X.Y.Z", m.Version)
	case !ValidVersion(m.MinFrom):
		return fmt.Errorf("min_from %q không có dạng X.Y.Z", m.MinFrom)
	case CompareVersions(m.MinFrom, m.Version) > 0:
		return fmt.Errorf("min_from %s cao hơn chính bản %s", m.MinFrom, m.Version)
	case m.File != PackageName(m.Version):
		return fmt.Errorf("tên tệp %q không khớp số bản %s", m.File, m.Version)
	case m.Size <= 0 || m.Size > maxPackageSize:
		return fmt.Errorf("dung lượng %d không hợp lệ", m.Size)
	case !sha256Re.MatchString(m.SHA256) || !sha256Re.MatchString(m.ExeSHA256):
		return errors.New("băm SHA-256 không hợp lệ")
	}
	return nil
}

// ParseManifest kiểm chữ ký trên đúng các byte nhận được rồi mới đọc nội dung.
func ParseManifest(data, sig []byte, trusted []string) (*Manifest, error) {
	if err := VerifySSHSig(data, sig, trusted); err != nil {
		return nil, err
	}
	var m Manifest
	if err := json.Unmarshal(data, &m); err != nil {
		return nil, fmt.Errorf("bản kê hỏng: %w", err)
	}
	if err := m.Check(); err != nil {
		return nil, err
	}
	return &m, nil
}

// ErrNoKey: bản dựng này chưa mang khoá công khai nào nên không tin được bản phát hành nào cả.
var ErrNoKey = errors.New("bản máy chủ này chưa có khoá kiểm chữ ký")

const sshKeyType = "ssh-ed25519"

// VerifySSHSig kiểm chữ ký do `ssh-keygen -Y sign -n vnet-server-update` tạo ra (định dạng: PROTOCOL.sshsig của
// OpenSSH). Dùng ssh-keygen để khoá riêng và mật khẩu của nó không bao giờ đi qua mã của mình. trusted là các
// dòng khoá công khai "ssh-ed25519 AAAA… ghi chú".
func VerifySSHSig(data, armored []byte, trusted []string) error {
	if len(trusted) == 0 {
		return ErrNoKey
	}
	blob, err := unarmor(armored)
	if err != nil {
		return err
	}
	r := &sshReader{b: blob}
	if string(r.take(6)) != "SSHSIG" || binary.BigEndian.Uint32(r.take(4)) != 1 {
		return errors.New("chữ ký không đúng định dạng SSHSIG")
	}
	keyBlob, namespace, reserved, hashAlg, sigBlob := r.str(), r.str(), r.str(), r.str(), r.str()
	if r.bad || len(r.b) != 0 {
		return errors.New("chữ ký bị cắt cụt")
	}
	if string(namespace) != SignNamespace {
		return fmt.Errorf("chữ ký làm cho việc khác (%q)", namespace)
	}
	if string(hashAlg) != "sha512" {
		return fmt.Errorf("chữ ký dùng băm %q, chỉ nhận sha512", hashAlg)
	}

	var pub ed25519.PublicKey
	for _, line := range trusted {
		b, err := publicKeyBlob(line)
		if err != nil {
			return err
		}
		if bytes.Equal(b, keyBlob) {
			pub = ed25519.PublicKey(b[len(b)-ed25519.PublicKeySize:])
		}
	}
	if pub == nil {
		return errors.New("chữ ký không phải của chủ VNET")
	}

	sr := &sshReader{b: sigBlob}
	kind, raw := sr.str(), sr.str()
	if sr.bad || len(sr.b) != 0 || string(kind) != sshKeyType || len(raw) != ed25519.SignatureSize {
		return errors.New("chữ ký hỏng")
	}
	sum := sha512.Sum512(data)
	signed := []byte("SSHSIG")
	for _, part := range [][]byte{namespace, reserved, hashAlg, sum[:]} {
		signed = binary.BigEndian.AppendUint32(signed, uint32(len(part)))
		signed = append(signed, part...)
	}
	if !ed25519.Verify(pub, signed, raw) {
		return errors.New("chữ ký không khớp nội dung")
	}
	return nil
}

func unarmor(armored []byte) ([]byte, error) {
	s := strings.ReplaceAll(strings.TrimSpace(string(armored)), "\r", "")
	s, ok1 := strings.CutPrefix(s, "-----BEGIN SSH SIGNATURE-----")
	s, ok2 := strings.CutSuffix(s, "-----END SSH SIGNATURE-----")
	if !ok1 || !ok2 {
		return nil, errors.New("tệp chữ ký không đúng định dạng")
	}
	b, err := base64.StdEncoding.DecodeString(strings.ReplaceAll(s, "\n", ""))
	if err != nil {
		return nil, fmt.Errorf("tệp chữ ký hỏng: %w", err)
	}
	return b, nil
}

// publicKeyBlob đọc dòng "ssh-ed25519 AAAA… ghi chú" ra phần nhị phân.
func publicKeyBlob(line string) ([]byte, error) {
	f := strings.Fields(line)
	if len(f) < 2 || f[0] != sshKeyType {
		return nil, fmt.Errorf("khoá công khai %q không phải ssh-ed25519", line)
	}
	b, err := base64.StdEncoding.DecodeString(f[1])
	if err != nil {
		return nil, fmt.Errorf("khoá công khai hỏng: %w", err)
	}
	r := &sshReader{b: b}
	kind, key := r.str(), r.str()
	if r.bad || len(r.b) != 0 || string(kind) != sshKeyType || len(key) != ed25519.PublicKeySize {
		return nil, errors.New("khoá công khai hỏng")
	}
	return b, nil
}

// sshReader đọc lần lượt các chuỗi có độ dài đứng trước. Thiếu byte thì bad = true và mọi lần đọc sau ra rỗng.
type sshReader struct {
	b   []byte
	bad bool
}

func (r *sshReader) take(n int) []byte {
	if r.bad || n > len(r.b) {
		r.bad = true
		return make([]byte, min(n, 4))
	}
	out := r.b[:n]
	r.b = r.b[n:]
	return out
}

func (r *sshReader) str() []byte {
	n := binary.BigEndian.Uint32(r.take(4))
	if r.bad || int64(n) > int64(len(r.b)) {
		r.bad = true
		return nil
	}
	return r.take(int(n))
}
