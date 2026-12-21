package handler

import (
	"fmt"
	"io"
	"os"
	"path"
	"path/filepath"
	"strings"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/vnet/core/pkg/response"
)

type UploadHandler struct {
	uploadDir   string
	maxFileSize int64
}

func NewUploadHandler(uploadDir string, maxFileSize int64) *UploadHandler {
	return &UploadHandler{uploadDir: uploadDir, maxFileSize: maxFileSize}
}

// Limits cho trang quản trị biết trần dung lượng thật (MAX_FILE_SIZE) để ghi đúng số đó và
// báo ngay lúc chọn tệp, thay vì tải lên xong mới bị từ chối.
func (h *UploadHandler) Limits(c *gin.Context) {
	response.Success(c, gin.H{"max_file_size": h.maxFileSize})
}

func (h *UploadHandler) Upload(c *gin.Context) {
	file, err := c.FormFile("file")
	if err != nil {
		response.BadRequest(c, "Không tìm thấy file")
		return
	}

	if file.Size > h.maxFileSize {
		response.BadRequest(c, fmt.Sprintf("Kích thước file vượt quá %dMB", h.maxFileSize>>20))
		return
	}

	ext := strings.ToLower(filepath.Ext(file.Filename))
	allowed := map[string]bool{".jpg": true, ".jpeg": true, ".png": true, ".gif": true, ".webp": true}
	if !allowed[ext] {
		response.BadRequest(c, "Định dạng file không hợp lệ. Chỉ chấp nhận: jpg, jpeg, png, gif, webp")
		return
	}

	dateDir := time.Now().Format("2006/01/02")
	saveDir := filepath.Join(h.uploadDir, dateDir)
	if err := os.MkdirAll(saveDir, 0755); err != nil {
		response.InternalError(c, "Không thể tạo thư mục upload", err)
		return
	}

	filename := fmt.Sprintf("%d%s", time.Now().UnixNano(), ext)
	dst := filepath.Join(saveDir, filename)

	src, err := file.Open()
	if err != nil {
		response.InternalError(c, "Không thể mở file", err)
		return
	}
	defer src.Close()

	out, err := os.Create(dst)
	if err != nil {
		response.InternalError(c, "Không thể lưu file", err)
		return
	}
	defer out.Close()

	if _, err := io.Copy(out, src); err != nil {
		response.InternalError(c, "Không thể ghi file", err)
		return
	}

	// Địa chỉ công khai dựng từ route tĩnh, KHÔNG phải từ đường dẫn trên đĩa.
	// UPLOAD_DIR trong Docker là đường tuyệt đối (/app/uploads), nên "/" + dst
	// cho ra "/app/uploads/..." — không khớp route /uploads nên rơi vào trang
	// quản trị nhúng và trả về HTML. Thẻ <img> im lặng hiện ô trắng: ảnh sản
	// phẩm và ảnh giấy tờ hội viên tải lên bằng bản Docker chưa từng hiện được.
	response.Success(c, gin.H{
		"url":      path.Join("/uploads", dateDir, filename),
		"filename": filename,
		"size":     file.Size,
	})
}
