package serverupdate

import (
	"archive/zip"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"time"
)

// downloadTimeout: 20 MB trên đường 100 kB/s mất hơn ba phút.
const downloadTimeout = 30 * time.Minute

// Download tải zip của bản a vào dir, kiểm băm, giải nén vnet-server.exe ra và kiểm băm của chính nó. Trả đường
// dẫn exe. onProgress nhận số byte đã tải.
//
// dir phải là thư mục chỉ SYSTEM và quản trị viên ghi được (C:\VNET\update): tệp trong đó sẽ chạy bằng SYSTEM.
func (c *Client) Download(ctx context.Context, a *Available, dir string, onProgress func(done int64)) (string, error) {
	ctx, cancel := context.WithTimeout(ctx, downloadTimeout)
	defer cancel()
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return "", err
	}
	zipPath := filepath.Join(dir, PackageName(a.Version))
	resp, err := c.open(ctx, a.PackageURL)
	if err != nil {
		return "", err
	}
	defer func() { _ = resp.Body.Close() }()
	defer func() { _ = os.Remove(zipPath) }() // exe đã giải nén là đủ; hỏng giữa chừng thì không để lại tệp cụt

	// Chặn ngay ở dung lượng đã ký: máy chủ tệp trả bao nhiêu cũng không lấp đầy được ổ đĩa của quán.
	body := io.Reader(io.LimitReader(resp.Body, a.Size+1))
	if onProgress != nil {
		body = &progressReader{r: body, report: onProgress}
	}
	if err := writeVerified(zipPath, body, a.Size, a.SHA256); err != nil {
		return "", err
	}

	zr, err := zip.OpenReader(zipPath)
	if err != nil {
		return "", fmt.Errorf("tệp zip hỏng: %w", err)
	}
	defer func() { _ = zr.Close() }()
	// Chỉ lấy đúng một tệp theo tên, không dùng đường dẫn nào trong zip.
	for _, f := range zr.File {
		if f.Name != ExeName {
			continue
		}
		rc, err := f.Open()
		if err != nil {
			return "", err
		}
		defer func() { _ = rc.Close() }()
		exe := filepath.Join(dir, "vnet-server-"+a.Version+".exe")
		if err := writeVerified(exe, io.LimitReader(rc, maxPackageSize), -1, a.ExeSHA256); err != nil {
			return "", err
		}
		return exe, nil
	}
	return "", fmt.Errorf("trong zip không có %s", ExeName)
}

// writeVerified ghi r ra path qua tệp .part, chỉ đổi tên khi đủ byte và đúng băm. size < 0 là không kiểm độ dài.
func writeVerified(path string, r io.Reader, size int64, sum string) error {
	tmp := path + ".part"
	f, err := os.OpenFile(tmp, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o755)
	if err != nil {
		return err
	}
	h := sha256.New()
	n, err := io.Copy(io.MultiWriter(f, h), r)
	if err == nil {
		// Mất điện ngay sau khi đổi tên mà dữ liệu còn trong bộ đệm thì tệp có tên đúng nhưng ruột toàn số 0.
		err = f.Sync()
	}
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	if err == nil && size >= 0 && n != size {
		err = fmt.Errorf("tải về %d byte, bản kê ghi %d", n, size)
	}
	if err == nil && hex.EncodeToString(h.Sum(nil)) != sum {
		err = errors.New("mã SHA-256 không khớp bản kê đã ký")
	}
	if err == nil {
		err = os.Rename(tmp, path)
	}
	if err != nil {
		_ = os.Remove(tmp)
		return fmt.Errorf("%s: %w", filepath.Base(path), err)
	}
	return nil
}

// FileSHA256 băm một tệp.
func FileSHA256(path string) (string, error) {
	f, err := os.Open(path)
	if err != nil {
		return "", err
	}
	defer func() { _ = f.Close() }()
	h := sha256.New()
	if _, err := io.Copy(h, f); err != nil {
		return "", err
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}

type progressReader struct {
	r      io.Reader
	done   int64
	last   time.Time
	report func(int64)
}

func (p *progressReader) Read(b []byte) (int, error) {
	n, err := p.r.Read(b)
	p.done += int64(n)
	// Mỗi lần đọc chỉ vài chục KB; báo từng lần là hàng nghìn tin cho trang quản trị.
	if err != nil || time.Since(p.last) > 500*time.Millisecond {
		p.last = time.Now()
		p.report(p.done)
	}
	return n, err
}
