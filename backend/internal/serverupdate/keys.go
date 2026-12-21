package serverupdate

import "strings"

// publicKeys là khoá công khai của chủ VNET, mỗi dòng là nội dung một tệp .pub do ssh-keygen tạo. Bản phát hành
// chỉ được mời cài khi chữ ký khớp MỘT trong các khoá này. Nên có hai: khoá chính và khoá dự phòng cất riêng,
// để mất khoá chính vẫn phát hành được bản tiếp theo mà không phải đi cài tay từng quán.
//
// Cách tạo khoá: docs/PHAT-HANH.md, mục "Khoá ký". Khoá RIÊNG không bao giờ được nằm trong repo.
var publicKeys = []string{
	"ssh-ed25519 AAAAC3NzaC1lZDI1NTE5AAAAIH86td55fWhBQDO2qMioDNAazPxocV2TUTm7AuKQbtFO VNET phat hanh", // phat-hanh: khoá chính
	"ssh-ed25519 AAAAC3NzaC1lZDI1NTE5AAAAIJrj3MUoIQnX/dRRgCGu7im95ymSAOapGOUdckaKJPiT VNET du phong", // du-phong: cất riêng, chỉ dùng khi mất khoá chính
}

// Hai biến dưới chỉ để thử, gán lúc biên dịch bằng -ldflags "-X …/serverupdate.testKey=… -X …testFeed=…".
// cmd/ky-phat-hanh từ chối ký exe được dựng với chúng.
var (
	testKey  string
	testFeed string
)

// TrustedKeys là các khoá bản dựng này tin.
func TrustedKeys() []string {
	if testKey != "" {
		return []string{strings.ReplaceAll(testKey, "_", " ")}
	}
	return publicKeys
}

// defaultFeed: kho mã công khai nên không cần khoá API; GitHub cho 60 lượt mỗi giờ mỗi địa chỉ mạng.
const defaultFeed = "https://api.github.com/repos/hungbo/vnet-core/releases?per_page=50"

// FeedURL là nơi đọc danh sách Release.
func FeedURL() string {
	if testFeed != "" {
		return testFeed
	}
	return defaultFeed
}
