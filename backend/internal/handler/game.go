package handler

import (
	"errors"
	"io"
	"net/http"
	"path/filepath"
	"strings"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/vnet/core/internal/middleware"
	"github.com/vnet/core/internal/service"
	"github.com/vnet/core/pkg/response"
	"gorm.io/gorm"
)

type GameHandler struct {
	svc *service.GameService
}

func NewGameHandler(svc *service.GameService) *GameHandler {
	return &GameHandler{svc: svc}
}

// Service cho main.go chạy vòng nền trên cùng một đối tượng mà các route dùng.
func (h *GameHandler) Service() *service.GameService { return h.svc }

func gameError(c *gin.Context, err error) {
	switch {
	case errors.Is(err, gorm.ErrRecordNotFound):
		response.NotFound(c, "không tìm thấy game")
	case errors.Is(err, service.ErrGameMasterOnly), errors.Is(err, service.ErrGameCafeOnly), errors.Is(err, service.ErrGameRoleOff), errors.Is(err, service.ErrGameHubEnv), errors.Is(err, service.ErrGameLocalOnMaster):
		response.Forbidden(c, err.Error())
	default:
		response.BadRequest(c, err.Error())
	}
}

// Info
// @Summary      Vai trò cập nhật game của máy chủ này
// @Tags         Games
// @Produce      json
// @Success      200  {object}  response.Response
// @Router       /api/games/info [get]
func (h *GameHandler) Info(c *gin.Context) {
	response.Success(c, h.svc.Info())
}

// SetHub
// @Summary      Quán nối Hub (hoặc master) để cập nhật game
// @Description  Đọc thử catalog bằng key trước khi lưu; đúng thì bật vai quán ngay, không cần khởi động lại. Key trống là giữ key đã lưu (chỉ khi địa chỉ không đổi).
// @Tags         Games
// @Accept       json
// @Produce      json
// @Success      200  {object}  response.Response
// @Router       /api/games/hub [put]
func (h *GameHandler) SetHub(c *gin.Context) {
	var req service.GameHubRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		handleValidationError(c, err)
		return
	}
	info, err := h.svc.SetHub(c.Request.Context(), req)
	if err != nil {
		gameError(c, err)
		return
	}
	response.Success(c, info)
}

// ClearHub
// @Summary      Ngắt kết nối Hub: xoá địa chỉ và key, game đã tải giữ nguyên
// @Tags         Games
// @Produce      json
// @Success      200  {object}  response.Response
// @Router       /api/games/hub [delete]
func (h *GameHandler) ClearHub(c *gin.Context) {
	info, err := h.svc.ClearHub()
	if err != nil {
		gameError(c, err)
		return
	}
	response.Success(c, info)
}

// List
// @Summary      Danh sách game và trạng thái cập nhật
// @Tags         Games
// @Produce      json
// @Success      200  {object}  response.Response
// @Router       /api/games [get]
func (h *GameHandler) List(c *gin.Context) {
	games, err := h.svc.List()
	if err != nil {
		response.InternalError(c, err.Error(), err)
		return
	}
	response.Success(c, games)
}

// Menu
// @Summary      Menu game cho máy trạm
// @Description  Game đang bật và có tệp chạy, kèm root (GAME_ROOT như máy trạm thấy). Hội viên và nhân viên đều gọi được.
// @Tags         Games
// @Produce      json
// @Param        v  query  int  false  "2: máy trạm biết trường folder (game nằm ở thư mục khác tên game); không gửi thì không có các mục đó"
// @Success      200  {object}  response.Response{data=service.GameMenu}
// @Router       /api/game-menu [get]
// @Security     BearerAuth
func (h *GameHandler) Menu(c *gin.Context) {
	menu, err := h.svc.Menu()
	if err != nil {
		response.InternalError(c, err.Error(), err)
		return
	}
	if c.Query("v") != "2" {
		menu.Items = service.MenuChoMayTramCu(menu.Items)
	}
	response.Success(c, menu)
}

// MenuVersion
// @Summary      Dấu version của dữ liệu menu game
// @Description  Chuỗi rẻ để máy trạm hỏi thường xuyên: version không đổi thì không cần kéo lại GET /api/game-menu. Hội viên và nhân viên đều gọi được.
// @Tags         Games
// @Produce      json
// @Success      200  {object}  response.Response
// @Router       /api/game-menu/version [get]
// @Security     BearerAuth
func (h *GameHandler) MenuVersion(c *gin.Context) {
	v, err := h.svc.MenuVersion()
	if err != nil {
		response.InternalError(c, err.Error(), err)
		return
	}
	response.Success(c, gin.H{"version": v})
}

// Launch
// @Summary      Ghi một lượt bấm "Chơi" trên menu máy trạm
// @Description  Máy trạm gọi sau khi mở được game; trang Game đếm lượt chơi từ đây.
// @Tags         Games
// @Accept       json
// @Produce      json
// @Param        body  body  service.GameLaunchRequest  true  "Mục menu vừa bấm"
// @Success      200  {object}  response.Response
// @Router       /api/game-menu/launch [post]
func (h *GameHandler) Launch(c *gin.Context) {
	var req service.GameLaunchRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		handleValidationError(c, err)
		return
	}
	memberID := ""
	if middleware.GetKind(c) == "member" {
		memberID = middleware.GetUserID(c)
	}
	if err := h.svc.RecordLaunch(&req, memberID); err != nil {
		if errors.Is(err, service.ErrGameNotFound) {
			response.NotFound(c, err.Error())
			return
		}
		response.InternalError(c, "Không ghi được lượt chơi", err)
		return
	}
	response.Success(c, nil)
}

// ResetLaunches
// @Summary      Xoá lượt chơi đã ghi (reset cột Lượt chơi)
// @Description  Có {id}: xoá lượt bấm "Chơi" của một game; không có: của mọi game. Nhãn Hot và thứ tự menu máy trạm đếm lại từ đầu. Không khôi phục được.
// @Tags         Games
// @Produce      json
// @Param        id   path  string  false  "Game ID (bỏ trống ở route reset tất cả)"
// @Success      200  {object}  response.Response  "data.deleted: số lượt đã xoá"
// @Router       /api/games/{id}/reset-launches [post]
// @Router       /api/games/reset-launches [post]
func (h *GameHandler) ResetLaunches(c *gin.Context) {
	n, err := h.svc.ResetLaunches(c.Param("id"))
	if err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			gameError(c, err)
			return
		}
		response.InternalError(c, "Không xoá được lượt chơi", err)
		return
	}
	response.Success(c, gin.H{"deleted": n})
}

// Create
// @Summary      Thêm game để phân phối (chỉ master)
// @Description  Thư mục GAME_ROOT/<name> phải có sẵn.
// @Tags         Games
// @Accept       json
// @Produce      json
// @Success      201  {object}  response.Response
// @Router       /api/games [post]
func (h *GameHandler) Create(c *gin.Context) {
	var req service.CreateGameRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		handleValidationError(c, err)
		return
	}
	g, err := h.svc.Create(&req)
	if err != nil {
		gameError(c, err)
		return
	}
	response.Created(c, g)
}

// CreateLocal
// @Summary      Thêm game cục bộ của quán (không đồng bộ với Hub)
// @Description  Quán tự tải game rồi khai thư mục (folder: đường dẫn đầy đủ trên máy chủ, ở đâu cũng được; không gửi là GAME_ROOT/<name>) và tệp chạy; game lên menu máy trạm, catalog không ghi đè. Không dùng được ở master.
// @Tags         Games
// @Accept       json
// @Produce      json
// @Success      201  {object}  response.Response
// @Router       /api/games/local [post]
func (h *GameHandler) CreateLocal(c *gin.Context) {
	var req service.CreateGameRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		handleValidationError(c, err)
		return
	}
	g, err := h.svc.CreateLocal(&req)
	if err != nil {
		gameError(c, err)
		return
	}
	response.Created(c, g)
}

// LocalBrowse
// @Summary      Thư mục con của một thư mục trên máy chủ, để chọn thư mục game qua nhiều cấp (thêm/sửa game cục bộ)
// @Tags         Games
// @Produce      json
// @Param        path  query  string  false  "Thư mục tuyệt đối trên máy chủ, ví dụ E:\Online Games; bỏ trống là các ổ đĩa"
// @Success      200  {object}  response.Response{data=[]service.LocalDir}
// @Router       /api/games/local/browse [get]
func (h *GameHandler) LocalBrowse(c *gin.Context) {
	dirs, err := h.svc.LocalBrowse(c.Query("path"))
	if err != nil {
		gameError(c, err)
		return
	}
	response.Success(c, dirs)
}

// Drives
// @Summary      Các ổ đĩa của máy chủ kèm tên ổ và dung lượng trống, để chọn ổ lưu game (máy trạm thấy cùng chữ ổ)
// @Tags         Games
// @Produce      json
// @Success      200  {object}  response.Response{data=[]service.GameDrive}
// @Router       /api/games/drives [get]
func (h *GameHandler) Drives(c *gin.Context) {
	drives, err := h.svc.Drives()
	if err != nil {
		gameError(c, err)
		return
	}
	response.Success(c, drives)
}

// LocalLaunchers
// @Summary      Tệp chạy (.exe, .bat, .cmd, .lnk) hoặc tệp icon (.exe, .ico) trong một thư mục game, gồm cả thư mục con
// @Tags         Games
// @Produce      json
// @Param        folder  query  string  true   "Tên thư mục game trong GAME_ROOT, hoặc đường dẫn đầy đủ trên máy chủ"
// @Param        kind    query  string  false  "launcher (mặc định) hoặc icon"
// @Success      200  {object}  response.Response
// @Router       /api/games/local/launchers [get]
func (h *GameHandler) LocalLaunchers(c *gin.Context) {
	files, err := h.svc.LocalFiles(c.Query("folder"), c.Query("kind"))
	if err != nil {
		gameError(c, err)
		return
	}
	response.Success(c, files)
}

// Update
// @Summary      Sửa game: bật/tắt, tự cập nhật, ưu tiên (master và game cục bộ sửa được cả tên, launcher; game cục bộ đổi được thư mục qua folder)
// @Tags         Games
// @Accept       json
// @Produce      json
// @Param        id  path  string  true  "Game ID"
// @Success      200  {object}  response.Response
// @Router       /api/games/{id} [put]
func (h *GameHandler) Update(c *gin.Context) {
	var req service.UpdateGameRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		handleValidationError(c, err)
		return
	}
	g, err := h.svc.Update(c.Param("id"), &req)
	if err != nil {
		gameError(c, err)
		return
	}
	response.Success(c, g)
}

// UpdateCustom
// @Summary      Tuỳ chỉnh riêng của quán trên một game: tên hiển thị, icon, gốc game trên máy trạm, lệnh chạy trước
// @Description  Catalog không bao giờ ghi đè. Chuỗi rỗng bỏ tuỳ chỉnh đó; run_first thay hẳn lệnh chạy trước của game gốc, reset_run_first quay về game gốc. Không dùng ở master.
// @Tags         Games
// @Accept       json
// @Produce      json
// @Param        id  path  string  true  "Game ID"
// @Success      200  {object}  response.Response
// @Router       /api/games/{id}/custom [put]
func (h *GameHandler) UpdateCustom(c *gin.Context) {
	var req service.GameCustomRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		handleValidationError(c, err)
		return
	}
	g, err := h.svc.SetCustom(c.Param("id"), &req)
	if err != nil {
		gameError(c, err)
		return
	}
	response.Success(c, g)
}

// Delete
// @Summary      Bỏ game khỏi danh mục (master, hoặc game cục bộ ở quán; tệp trên ổ giữ nguyên)
// @Tags         Games
// @Param        id  path  string  true  "Game ID"
// @Success      200  {object}  response.Response
// @Router       /api/games/{id} [delete]
func (h *GameHandler) Delete(c *gin.Context) {
	if err := h.svc.Delete(c.Param("id")); err != nil {
		gameError(c, err)
		return
	}
	response.Success(c, nil)
}

// Publish
// @Summary      Publish ngay bản hiện tại của một game (chỉ master)
// @Tags         Games
// @Param        id  path  string  true  "Game ID"
// @Success      200  {object}  response.Response
// @Router       /api/games/{id}/publish [post]
func (h *GameHandler) Publish(c *gin.Context) {
	g, err := h.svc.PublishNow(c.Request.Context(), c.Param("id"))
	if err != nil {
		gameError(c, err)
		return
	}
	response.Success(c, g)
}

// Sync
// @Summary      Tải ngay một game từ master (chỉ máy chủ quán)
// @Tags         Games
// @Description  Thân tuỳ chọn {"drive": "E:"}: ổ quán chọn, game lưu ở E:\\Games (công cụ ở E:\\Tools). Hoặc {"install_root": "E:\\Games"}: thư mục lưu đầy đủ (tự tạo nếu chưa có). Bỏ trống là giữ thư mục game đã có. "use_existing": true nhận thư mục game đã có dữ liệu (băm lại, chỉ tải phần lệch, xoá tệp không thuộc game).
// @Param        id  path  string  true  "Game ID"
// @Success      200  {object}  response.Response
// @Router       /api/games/{id}/sync [post]
func (h *GameHandler) Sync(c *gin.Context) {
	var req struct {
		Drive       string `json:"drive"`
		InstallRoot string `json:"install_root"`
		UseExisting bool   `json:"use_existing"`
	}
	if c.Request.ContentLength != 0 {
		if err := c.ShouldBindJSON(&req); err != nil && !errors.Is(err, io.EOF) {
			handleValidationError(c, err)
			return
		}
	}
	root := req.InstallRoot
	if req.Drive != "" {
		root = req.Drive
	}
	if err := h.svc.SyncNowWith(c.Param("id"), root, req.UseExisting); err != nil {
		gameError(c, err)
		return
	}
	response.Success(c, nil)
}

// Pause
// @Summary      Dừng tải một game (chỉ máy chủ quán)
// @Tags         Games
// @Description  Hủy lượt tải đang chạy hoặc bỏ game khỏi hàng đợi; game thành "paused" và không tự tải lại. Tệp đã tải giữ trên ổ. Tiếp tục bằng POST /api/games/{id}/sync (thân trống): chỉ tải phần còn thiếu.
// @Param        id  path  string  true  "Game ID"
// @Success      200  {object}  response.Response
// @Router       /api/games/{id}/pause [post]
func (h *GameHandler) Pause(c *gin.Context) {
	if err := h.svc.PauseDownload(c.Param("id")); err != nil {
		gameError(c, err)
		return
	}
	response.Success(c, nil)
}

// HubCatalog
// @Summary      Danh mục đầy đủ của Hub kèm tình trạng ở quán (chỉ máy chủ quán)
// @Tags         Games
// @Produce      json
// @Success      200  {object}  response.Response{data=service.HubCatalogView}
// @Router       /api/games/hub-catalog [get]
func (h *GameHandler) HubCatalog(c *gin.Context) {
	v, err := h.svc.HubCatalog(c.Request.Context())
	if err != nil {
		gameError(c, err)
		return
	}
	response.Success(c, v)
}

// DownloadHubGame
// @Summary      Tải một game của Hub vào thư mục quán chọn (chỉ máy chủ quán)
// @Description  Game quán chưa nhận từ Hub thì chọn nó trên Hub trước. drive là ổ quán chọn (game lưu ở <ổ>\\Games, công cụ ở <ổ>\\Tools); install_root là thư mục đầy đủ trên máy chủ (game nằm ở install_root\\name); game đã tải bỏ trống cả hai để tải tiếp vào chỗ cũ. use_existing: true nhận thư mục game đã có dữ liệu (băm lại, chỉ tải phần lệch).
// @Tags         Games
// @Accept       json
// @Produce      json
// @Success      200  {object}  response.Response
// @Router       /api/games/hub-download [post]
func (h *GameHandler) DownloadHubGame(c *gin.Context) {
	var req struct {
		Name        string `json:"name" binding:"required"`
		Drive       string `json:"drive"`
		InstallRoot string `json:"install_root"`
		UseExisting bool   `json:"use_existing"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		handleValidationError(c, err)
		return
	}
	root := req.InstallRoot
	if req.Drive != "" {
		root = req.Drive
	}
	if err := h.svc.DownloadHubGame(c.Request.Context(), req.Name, root, req.UseExisting); err != nil {
		gameError(c, err)
		return
	}
	response.Success(c, nil)
}

// SelectHubGames
// @Summary      Quán chọn thêm, bỏ chọn game hoặc quay về nhận mọi game
// @Tags         Games
// @Accept       json
// @Produce      json
// @Success      200  {object}  response.Response{data=service.HubSelectionResult}
// @Router       /api/games/hub-selection [put]
func (h *GameHandler) SelectHubGames(c *gin.Context) {
	var req service.HubSelectionRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		handleValidationError(c, err)
		return
	}
	res, err := h.svc.SelectHubGames(c.Request.Context(), req)
	if err != nil {
		gameError(c, err)
		return
	}
	response.Success(c, res)
}

// BulkSync
// @Summary      Tải hàng loạt / sửa chữa nhiều game: xếp vào hàng đợi tải ngay
// @Tags         Games
// @Accept       json
// @Produce      json
// @Success      200  {object}  response.Response
// @Router       /api/games/bulk-sync [post]
func (h *GameHandler) BulkSync(c *gin.Context) {
	var req struct {
		Names []string `json:"names" binding:"required"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		handleValidationError(c, err)
		return
	}
	n, err := h.svc.BulkSync(req.Names)
	if err != nil {
		gameError(c, err)
		return
	}
	response.Success(c, gin.H{"queued": n})
}

// Queue
// @Summary      Hàng đợi tải game: game đang tải, tốc độ, game đang chờ
// @Tags         Games
// @Produce      json
// @Success      200  {object}  response.Response{data=service.QueueView}
// @Router       /api/games/queue [get]
func (h *GameHandler) Queue(c *gin.Context) {
	v, err := h.svc.Queue(time.Now())
	if err != nil {
		gameError(c, err)
		return
	}
	response.Success(c, v)
}

// GetLimits
// @Summary      Trần băng thông tải game của quán (Mbps, 0 là không giới hạn)
// @Tags         Games
// @Produce      json
// @Success      200  {object}  response.Response{data=service.GameLimits}
// @Router       /api/games/limits [get]
func (h *GameHandler) GetLimits(c *gin.Context) {
	response.Success(c, h.svc.Limits())
}

// SetLimits
// @Summary      Đặt trần băng thông tải game; áp ngay cho lượt tải đang chạy
// @Tags         Games
// @Accept       json
// @Produce      json
// @Success      200  {object}  response.Response{data=service.GameLimits}
// @Router       /api/games/limits [put]
func (h *GameHandler) SetLimits(c *gin.Context) {
	var req service.GameLimits
	if err := c.ShouldBindJSON(&req); err != nil {
		handleValidationError(c, err)
		return
	}
	l, err := h.svc.SetLimits(req)
	if err != nil {
		gameError(c, err)
		return
	}
	response.Success(c, l)
}

// ------------------------------------------------- dành cho các quán (khoá catalog)

func (h *GameHandler) requireKey(c *gin.Context) bool {
	if !h.svc.CheckCatalogKey(c.GetHeader(service.GameCatalogKeyHeader)) {
		response.Unauthorized(c, "sai khoá catalog game")
		return false
	}
	return true
}

// Catalog
// @Summary      Catalog game của master cho các quán
// @Tags         Games
// @Produce      json
// @Param        X-Game-Key  header  string  true  "GAME_CATALOG_KEY"
// @Success      200  {object}  response.Response
// @Router       /api/game-catalog [get]
func (h *GameHandler) Catalog(c *gin.Context) {
	if !h.requireKey(c) {
		return
	}
	items, err := h.svc.Catalog()
	if err != nil {
		gameError(c, err)
		return
	}
	response.Success(c, items)
}

// Torrent
// @Summary      Tệp .torrent của bản mới nhất
// @Tags         Games
// @Produce      application/x-bittorrent
// @Param        X-Game-Key  header  string  true  "GAME_CATALOG_KEY"
// @Param        name        path    string  true  "Tên game"
// @Success      200
// @Router       /api/game-catalog/{name}/torrent [get]
func (h *GameHandler) Torrent(c *gin.Context) {
	if !h.requireKey(c) {
		return
	}
	b, err := h.svc.Torrent(c.Param("name"))
	if err != nil {
		gameError(c, err)
		return
	}
	c.Data(http.StatusOK, "application/x-bittorrent", b)
}

// seedWriteIdle: một lần ghi tới quán được chờ tối đa bấy lâu trước khi bỏ kết nối. http.Server có
// WriteTimeout 30 giây cho CẢ phản hồi, nên một tệp 3 MB ở đường truyền 50 kB/s bị cắt giữa chừng,
// còn engine BitTorrent xin cả đoạn hàng chục MB một lần — quán WAN chậm không bao giờ tải xong.
// Không đổi WriteTimeout toàn cục (các API khác vẫn cần 30 giây); chỉ phần phát tệp được gia hạn.
var seedWriteIdle = 2 * time.Minute

// seedWriter đẩy hạn ghi của kết nối ra seedWriteIdle kể từ lúc có byte đi ra, nên chỉ một kết nối
// đứng im (quán đã mất mạng) mới bị cắt, còn kết nối chậm mà vẫn chạy thì không.
type seedWriter struct {
	http.ResponseWriter
	rc   *http.ResponseController
	next time.Time
}

func (w *seedWriter) Write(b []byte) (int, error) {
	// Gia hạn tối đa 4 lần mỗi seedWriteIdle thay vì mỗi lần ghi 32 kB.
	if now := time.Now(); !now.Before(w.next) {
		_ = w.rc.SetWriteDeadline(now.Add(seedWriteIdle)) // ResponseWriter không hỗ trợ thì giữ hạn mặc định
		w.next = now.Add(seedWriteIdle / 4)
	}
	return w.ResponseWriter.Write(b)
}

// Seed phục vụ GAME_ROOT làm webseed (BEP19): /seed/<token>/<tên game>/<tệp>.
// Hỗ trợ Range qua http.ServeContent, không liệt kê thư mục. Chỉ phát game đang
// bật và đã publish; token suy ra từ GAME_CATALOG_KEY (xem GameService.SeedToken).
func (h *GameHandler) Seed(root string) gin.HandlerFunc {
	fs := http.Dir(root)
	return func(c *gin.Context) {
		if !h.svc.CheckSeedToken(c.Param("token")) {
			c.Status(http.StatusNotFound)
			return
		}
		name := c.Param("filepath")
		parts := strings.Split(strings.TrimPrefix(name, "/"), "/")
		for _, p := range parts {
			if p == "" || p == "." || p == ".." {
				c.Status(http.StatusNotFound)
				return
			}
		}
		// Đoạn đầu là tên game, và SeedServable chỉ nhận tên đã đăng ký (không bắt
		// đầu bằng dấu chấm) — nên .vnet-gameupdate ở gốc GAME_ROOT không ra ngoài
		// được. Tệp ẩn BÊN TRONG một game (Roblox có .manifest.yaml) là một phần
		// của bản đã publish, phải phát được, không thì quán kẹt ở piece đó mãi.
		if len(parts) < 2 || !h.svc.SeedServable(parts[0]) {
			c.Status(http.StatusNotFound)
			return
		}
		f, err := fs.Open(name)
		if err != nil {
			c.Status(http.StatusNotFound)
			return
		}
		defer f.Close()
		fi, err := f.Stat()
		if err != nil || fi.IsDir() {
			c.Status(http.StatusNotFound)
			return
		}
		http.ServeContent(&seedWriter{ResponseWriter: c.Writer, rc: http.NewResponseController(c.Writer)},
			c.Request, filepath.Base(name), fi.ModTime(), f)
	}
}
