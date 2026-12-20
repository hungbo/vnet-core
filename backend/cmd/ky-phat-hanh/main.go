// ky-phat-hanh cho phép các quán cài một bản máy chủ: tải zip mà CI đã đăng, kiểm nó, ký, rồi đăng thêm bản kê
// update.json và chữ ký lên đúng Release đó. Bản chưa qua bước này thì không quán nào thấy.
//
//	go run ./cmd/ky-phat-hanh tao-khoa     # một lần duy nhất
//	go run ./cmd/ky-phat-hanh 1.1.36       # mỗi lần phát hành, sau khi CI xong
//
// Khoá nằm trên máy của chủ VNET chứ không nằm ở GitHub: ai chiếm được tài khoản GitHub cũng không phát được mã
// tới máy chủ của quán. Xem docs/PHAT-HANH.md.
package main

import (
	"archive/zip"
	"bufio"
	"bytes"
	"context"
	"crypto/sha256"
	"debug/buildinfo"
	"encoding/hex"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	"github.com/vnet/core/internal/serverupdate"
)

const repo = "hungbo/vnet-core"

// installerFiles đổi nghĩa là có thứ chỉ bộ cài mới đưa được tới quán.
var installerFiles = []string{"installer/vnet-server.nsi", "installer/vnet-server-install.ps1", "scripts/build-server-windows.sh"}

func main() {
	if err := run(); err != nil {
		fmt.Fprintln(os.Stderr, "\nDỪNG:", err)
		os.Exit(1)
	}
}

func run() error {
	home, err := os.UserHomeDir()
	if err != nil {
		return err
	}
	keyDir := filepath.Join(home, ".vnet-khoa")
	key := flag.String("khoa", filepath.Join(keyDir, "phat-hanh"), "tệp khoá riêng")
	minFrom := flag.String("min-from", "", "bản thấp nhất được chỉ thay exe (để trống thì lệnh tự tính và hỏi)")
	local := flag.String("zip", "", "dùng zip có sẵn trên máy thay vì tải từ GitHub (để thử)")
	noUpload := flag.Bool("khong-dang", false, "chỉ ký và để lại tệp ở thư mục hiện tại, không đăng lên GitHub")
	flag.Parse()
	if flag.NArg() != 1 {
		flag.Usage()
		return errors.New("cần một tham số: số bản (ví dụ 1.1.36) hoặc tao-khoa")
	}
	if flag.Arg(0) == "tao-khoa" {
		return createKeys(keyDir)
	}

	version := strings.TrimPrefix(flag.Arg(0), serverupdate.TagPrefix)
	if !serverupdate.ValidVersion(version) {
		return fmt.Errorf("số bản %q phải có dạng X.Y.Z", version)
	}
	tag := serverupdate.TagPrefix + version
	in := bufio.NewReader(os.Stdin)

	work, err := os.MkdirTemp("", "vnet-ky-")
	if err != nil {
		return err
	}
	defer func() { _ = os.RemoveAll(work) }()

	pkg := *local
	if pkg == "" {
		fmt.Println("-> Tải", serverupdate.PackageName(version), "từ Release", tag)
		if err := runCmd("gh", "release", "download", tag, "--repo", repo, "--dir", work,
			"--pattern", serverupdate.PackageName(version), "--pattern", "SHA256SUMS.txt"); err != nil {
			return fmt.Errorf("không tải được, CI đã chạy xong chưa? %w", err)
		}
		pkg = filepath.Join(work, serverupdate.PackageName(version))
		sums, err := os.ReadFile(filepath.Join(work, "SHA256SUMS.txt"))
		if err != nil {
			return err
		}
		if err := checkSums(pkg, string(sums)); err != nil {
			return err
		}
	}
	m, err := inspectPackage(pkg, version)
	if err != nil {
		return err
	}

	if *local == "" {
		msg, err := output("gh", "api", "repos/"+repo+"/git/ref/tags/"+tag, "-q", ".object.type+\" \"+.object.sha")
		if err != nil {
			return err
		}
		if kind, sha, _ := strings.Cut(strings.TrimSpace(msg), " "); kind == "tag" {
			if msg, err = output("gh", "api", "repos/"+repo+"/git/tags/"+sha, "-q", ".message"); err != nil {
				return err
			}
			m.Notes = tagNotes(msg)
		}
	}
	if m.Notes == "" {
		fmt.Println("\nCHÚ Ý: lời nhắn của tag không có phần \"có gì mới\", chủ quán sẽ chỉ thấy số bản.")
	}

	if m.MinFrom, err = decideMinFrom(*minFrom, version, in); err != nil {
		return err
	}
	m.SignedAt = time.Now().UTC().Format(serverupdate.TimeFormat)
	if err := m.Check(); err != nil {
		return err
	}

	fmt.Printf("\nBản          : %s\nDung lượng   : %.1f MB\nSHA-256      : %s\nChỉ thay exe : từ %s trở lên (thấp hơn phải dùng bộ cài)\nCó gì mới    :\n%s\n\n",
		m.Version, float64(m.Size)/(1<<20), m.SHA256, m.MinFrom, indent(m.Notes))
	question := "Ký và cho MỌI quán thấy bản này?"
	if *noUpload {
		question = "Ký bản này (không đăng)?"
	}
	if ok, err := confirm(in, question); err != nil || !ok {
		return errors.Join(err, errors.New("chưa ký gì"))
	}

	data, err := json.MarshalIndent(m, "", "  ")
	if err != nil {
		return err
	}
	out := work
	if *noUpload {
		out = "."
	}
	manifestPath := filepath.Join(out, serverupdate.ManifestName)
	sigPath := filepath.Join(out, serverupdate.SignatureName)
	if err := os.WriteFile(manifestPath, data, 0o644); err != nil {
		return err
	}
	// ssh-keygen hỏi trước khi ghi đè chữ ký cũ; câu hỏi đó chỉ làm rối.
	_ = os.Remove(sigPath)
	if err := runCmd("ssh-keygen", "-Y", "sign", "-n", serverupdate.SignNamespace, "-f", *key, manifestPath); err != nil {
		return fmt.Errorf("không ký được: %w", err)
	}
	sig, err := os.ReadFile(sigPath)
	if err != nil {
		return err
	}
	// Kiểm bằng đúng mã và đúng khoá mà máy chủ quán dùng: ký nhầm khoá thì biết ngay ở đây.
	if _, err := serverupdate.ParseManifest(data, sig, serverupdate.TrustedKeys()); err != nil {
		return fmt.Errorf("chữ ký vừa tạo không được máy chủ VNET chấp nhận (khoá này đã có trong internal/serverupdate/keys.go chưa?): %w", err)
	}
	if *noUpload {
		fmt.Println("\nĐã ký:", manifestPath, sigPath)
		return nil
	}
	if err := runCmd("gh", "release", "upload", tag, manifestPath, sigPath, "--repo", repo, "--clobber"); err != nil {
		return err
	}
	fmt.Printf("\nXONG. Các quán thấy bản %s trong vòng 6 giờ, hoặc ngay khi bấm \"Kiểm ngay\".\nRút lại: gh release delete-asset %s %s --repo %s --yes\n",
		version, tag, serverupdate.SignatureName, repo)
	return nil
}

// inspectPackage kiểm zip có đúng một vnet-server.exe của đúng bản này, dựng cho Windows và không mang khoá thử.
func inspectPackage(path, version string) (*serverupdate.Manifest, error) {
	st, err := os.Stat(path)
	if err != nil {
		return nil, err
	}
	sum, err := serverupdate.FileSHA256(path)
	if err != nil {
		return nil, err
	}
	zr, err := zip.OpenReader(path)
	if err != nil {
		return nil, fmt.Errorf("zip hỏng: %w", err)
	}
	defer func() { _ = zr.Close() }()
	if len(zr.File) != 1 || zr.File[0].Name != serverupdate.ExeName {
		return nil, fmt.Errorf("zip phải chứa đúng một tệp %s", serverupdate.ExeName)
	}
	rc, err := zr.File[0].Open()
	if err != nil {
		return nil, err
	}
	defer func() { _ = rc.Close() }()
	exe, err := io.ReadAll(rc)
	if err != nil {
		return nil, err
	}
	info, err := buildinfo.Read(bytes.NewReader(exe))
	if err != nil {
		return nil, fmt.Errorf("không đọc được thông tin dựng của exe: %w", err)
	}
	set := map[string]string{}
	for _, s := range info.Settings {
		set[s.Key] = s.Value
	}
	if err := checkBuild(info.Path, set, version); err != nil {
		return nil, err
	}
	exeSum := sha256.Sum256(exe)
	return &serverupdate.Manifest{V: 1, Version: version, File: serverupdate.PackageName(version), Size: st.Size(),
		SHA256: sum, ExeSHA256: hex.EncodeToString(exeSum[:])}, nil
}

func checkBuild(path string, set map[string]string, version string) error {
	ld := set["-ldflags"]
	switch {
	case !strings.HasSuffix(path, "/cmd/server"):
		return fmt.Errorf("exe dựng từ %s, không phải máy chủ", path)
	case set["GOOS"] != "windows" || set["GOARCH"] != "amd64":
		return fmt.Errorf("exe dựng cho %s/%s, cần windows/amd64", set["GOOS"], set["GOARCH"])
	case !hasField(ld, "main.version="+version):
		return fmt.Errorf("exe không mang số bản %s (cờ dựng: %s)", version, ld)
	case strings.Contains(ld, "serverupdate."):
		return errors.New("exe được dựng với khoá hay nguồn THỬ, không được phát hành")
	case !strings.Contains(set["-tags"], "timetzdata"):
		return errors.New("exe thiếu -tags timetzdata: giờ giới nghiêm và giá theo giờ sẽ lệch sang UTC")
	}
	return nil
}

func hasField(s, want string) bool {
	for _, f := range strings.Fields(s) {
		if strings.Trim(f, `"'`) == want {
			return true
		}
	}
	return false
}

func checkSums(path, sums string) error {
	got, err := serverupdate.FileSHA256(path)
	if err != nil {
		return err
	}
	name := filepath.Base(path)
	for _, line := range strings.Split(sums, "\n") {
		if f := strings.Fields(line); len(f) == 2 && strings.TrimPrefix(f[1], "*") == name {
			if f[0] != got {
				return fmt.Errorf("%s có băm %s, SHA256SUMS.txt ghi %s", name, got, f[0])
			}
			return nil
		}
	}
	return fmt.Errorf("SHA256SUMS.txt không có dòng nào của %s", name)
}

// tagNotes bỏ dòng tiêu đề ("server 1.1.36") và các dòng ký tên cuối của lời nhắn tag.
func tagNotes(msg string) string {
	msg = strings.ReplaceAll(msg, "\r\n", "\n")
	_, body, _ := strings.Cut(strings.TrimSpace(msg), "\n")
	var keep []string
	for _, l := range strings.Split(body, "\n") {
		if !strings.HasPrefix(strings.ToLower(l), "co-authored-by:") {
			keep = append(keep, strings.TrimRight(l, " \t"))
		}
	}
	return strings.TrimSpace(strings.Join(keep, "\n"))
}

// decideMinFrom lấy min_from của bản đã ký gần nhất, trừ khi bộ cài đã đổi từ đó tới nay.
func decideMinFrom(flagValue, version string, in *bufio.Reader) (string, error) {
	if flagValue != "" {
		return flagValue, nil
	}
	prev, err := serverupdate.NewClient().Latest(context.Background(), "0.0.0")
	if err != nil {
		return "", fmt.Errorf("không xem được bản đã ký trước đó (có thể đặt tay bằng -min-from): %w", err)
	}
	if prev == nil {
		fmt.Println("\nĐây là bản đầu tiên được ký.")
		return version, nil
	}
	from := serverupdate.TagPrefix + prev.Version
	root, err := output("git", "rev-parse", "--show-toplevel")
	if err != nil {
		return "", err
	}
	args := append([]string{"-C", strings.TrimSpace(root), "diff", "--stat", from, serverupdate.TagPrefix + version, "--"}, installerFiles...)
	diff, err := output("git", args...)
	if err != nil {
		return "", fmt.Errorf("không so được bộ cài giữa hai tag, thử `git fetch --tags`: %w", err)
	}
	if strings.TrimSpace(diff) == "" {
		return prev.MinFrom, nil
	}
	fmt.Printf("\nBộ cài đã đổi từ %s tới nay:\n%s\n", from, diff)
	need, err := confirm(in, "Quán có BẮT BUỘC phải chạy bộ cài để có thay đổi này không (đổi PostgreSQL, đổi cấu hình dịch vụ)?")
	if err != nil {
		return "", err
	}
	if need {
		return version, nil
	}
	return prev.MinFrom, nil
}

// createKeys tạo khoá chính và khoá dự phòng. ssh-keygen tự hỏi mật khẩu; lệnh này không bao giờ thấy nó.
func createKeys(dir string) error {
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	names := []struct{ file, label string }{{"phat-hanh", "VNET phat hanh"}, {"du-phong", "VNET du phong"}}
	for _, n := range names {
		if _, err := os.Stat(filepath.Join(dir, n.file)); err == nil {
			return fmt.Errorf("%s đã có. Không ghi đè khoá đang dùng", filepath.Join(dir, n.file))
		}
	}
	var pubs []string
	for _, n := range names {
		path := filepath.Join(dir, n.file)
		fmt.Printf("\n== Khoá %q. Đặt mật khẩu dài, ghi lại ở chỗ an toàn. ==\n", n.file)
		if err := runCmd("ssh-keygen", "-t", "ed25519", "-C", n.label, "-f", path); err != nil {
			return err
		}
		// -P "" mở được nghĩa là khoá không có mật khẩu: ai chép được tệp là ký được.
		if err := exec.Command("ssh-keygen", "-y", "-P", "", "-f", path).Run(); err == nil {
			_, _ = os.Remove(path), os.Remove(path+".pub")
			return errors.New("khoá phải có mật khẩu, đã xoá khoá vừa tạo; chạy lại lệnh này")
		}
		pub, err := os.ReadFile(path + ".pub")
		if err != nil {
			return err
		}
		pubs = append(pubs, strings.TrimSpace(string(pub)))
	}
	fmt.Printf("\nXONG. Chép %s sang USB hay chỗ cất riêng rồi xoá khỏi máy này.\n", filepath.Join(dir, "du-phong"))
	fmt.Println("Dán hai dòng sau vào publicKeys trong backend/internal/serverupdate/keys.go (khoá công khai, không bí mật):")
	for _, p := range pubs {
		fmt.Printf("\t%q,\n", p)
	}
	return nil
}

func confirm(in *bufio.Reader, question string) (bool, error) {
	fmt.Printf("%s [c = có / k = không] ", question)
	s, err := in.ReadString('\n')
	if err != nil && s == "" {
		return false, errors.New("không có câu trả lời")
	}
	return strings.EqualFold(strings.TrimSpace(s), "c"), nil
}

func indent(s string) string {
	if s == "" {
		return "  (trống)"
	}
	return "  " + strings.ReplaceAll(s, "\n", "\n  ")
}

func runCmd(name string, args ...string) error {
	cmd := exec.Command(name, args...)
	cmd.Stdin, cmd.Stdout, cmd.Stderr = os.Stdin, os.Stdout, os.Stderr
	return cmd.Run()
}

func output(name string, args ...string) (string, error) {
	cmd := exec.Command(name, args...)
	cmd.Stderr = os.Stderr
	b, err := cmd.Output()
	return string(b), err
}
