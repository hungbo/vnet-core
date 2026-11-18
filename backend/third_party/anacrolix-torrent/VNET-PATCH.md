# Bản vá VNET của anacrolix/torrent v1.61.0

Thư mục này là bản sao của `github.com/anacrolix/torrent@v1.61.0`, đã bỏ các tệp `*_test.go` và `testdata/`.
`backend/go.mod` trỏ vào đây bằng `replace`. Khác bản gốc đúng một chỗ: hai tệp `webseed/client.go` và `webseed/request.go` (diff ở cuối).

## Vì sao

Khi tải qua webseed, thư viện dựng request trong lúc giữ khoá client (`Client.updateWebseedRequests` →
`webseed.Client.StartNewRequest`). Với mỗi đoạn tệp của một request, `newRequest` gọi `info.UpvertedFiles()` hai lần,
mỗi lần chép lại danh sách **toàn bộ** tệp của torrent. Game nhiều tệp nhỏ (Dota 2: hàng chục nghìn tệp) vì thế tốn cỡ
(số tệp)² thao tác trong lúc giữ khoá.

Ở quán ngày 2026-11-16, lúc tải Dota 2:
- vnet-server ăn 282% CPU.
- Mọi việc cần khoá client đứng chờ nhiều phút; menu game của máy trạm treo tới 8 phút.

Bản gốc mới nhất lúc vá (v1.62.0) vẫn còn lỗi này.

## Vá gì

`webseed.Client` dựng `info.UpvertedFiles()` một lần ở `SetInfo` (info không đổi sau đó). `StartNewRequest` và
`UrlForFileIndex` dùng danh sách đó qua hai hàm mới `urlForFile` / `newRequestForFile`. `urlForFileIndex` và `newRequest`
giữ nguyên chữ ký để test của upstream vẫn dùng được.

Đo bằng bản thử 20.000 tệp nhỏ tải qua webseed trên Mac (`research/api-games-cham-2026-11-16/` ở thư mục gốc workspace):
xem số trước/sau trong `ketqua.md` ở đó.

## Khi nâng anacrolix/torrent

1. Xem bản mới đã tự sửa chưa: `webseed/request.go` còn gọi `info.UpvertedFiles()` trong `newRequest` không.
2. Đã sửa: xoá thư mục này và dòng `replace` trong `backend/go.mod`.
3. Chưa sửa: chép bản mới vào đây (bỏ `*_test.go`, `testdata/`), áp lại diff dưới đây, chạy test của `internal/gameupdate`.

## Diff

```diff
diff -ru a/webseed/client.go webseed/client.go
--- a/webseed/client.go
+++ b/webseed/client.go
@@ -77,6 +77,9 @@
 
 	fileIndex *segments.Index
 	info      *metainfo.Info
+	// VNET: info.UpvertedFiles() dựng một lần ở SetInfo. Bản gốc dựng lại toàn bộ danh sách tệp cho từng đoạn tệp của
+	// mỗi request (trong lúc giữ khoá client), tốn cỡ (số tệp)² với game nhiều tệp nhỏ. Xem VNET-PATCH.md.
+	files []metainfo.FileInfo
 	// The pieces we can request with the Url. We're more likely to ban/block at the file-level
 	// given that's how requests are mapped to webseeds, but the torrent.Client works at the piece
 	// level. We can map our file-level adjustments to the pieces here. This probably need to be
@@ -100,12 +103,13 @@
 	}
 	me.fileIndex = fileIndex
 	me.info = info
+	me.files = info.UpvertedFiles()
 	me.Pieces.AddRange(0, uint64(info.NumPieces()))
 }
 
 // Returns the URL for the given file index. This is assumed to be globally unique.
 func (ws *Client) UrlForFileIndex(fileIndex int) string {
-	return urlForFileIndex(ws.Url, fileIndex, ws.info, ws.PathEscaper)
+	return urlForFile(ws.Url, ws.files[fileIndex], ws.info, ws.PathEscaper)
 }
 
 func (ws *Client) StartNewRequest(ctx context.Context, r RequestSpec, debugLogger *slog.Logger) Request {
@@ -114,9 +118,9 @@
 	panicif.Nil(ws.fileIndex)
 	panicif.Nil(ws.info)
 	for i, e := range ws.fileIndex.LocateIter(r) {
-		req, err := newRequest(
+		req, err := newRequestForFile(
 			ctx,
-			ws.Url, i, ws.info, e.Start, e.Length,
+			ws.Url, ws.files[i], ws.info, e.Start, e.Length,
 			ws.PathEscaper,
 		)
 		panicif.Err(err)
diff -ru a/webseed/request.go webseed/request.go
--- a/webseed/request.go
+++ b/webseed/request.go
@@ -51,7 +51,15 @@
 	info *metainfo.Info,
 	pathEscaper PathEscaper,
 ) string {
-	fileInfo := info.UpvertedFiles()[fileIndex]
+	return urlForFile(url_, info.UpvertedFiles()[fileIndex], info, pathEscaper)
+}
+
+// VNET: như urlForFileIndex nhưng nhận thẳng FileInfo, để Client dùng danh sách tệp dựng sẵn.
+func urlForFile(
+	url_ string, fileInfo metainfo.FileInfo,
+	info *metainfo.Info,
+	pathEscaper PathEscaper,
+) string {
 	if strings.HasSuffix(url_, "/") {
 		// BEP specifies that we append the file path. We need to escape each component of the path
 		// for things like spaces and '#'.
@@ -68,8 +76,18 @@
 	offset, length int64,
 	pathEscaper PathEscaper,
 ) (*http.Request, error) {
-	fileInfo := info.UpvertedFiles()[fileIndex]
-	url_ = urlForFileIndex(url_, fileIndex, info, pathEscaper)
+	return newRequestForFile(ctx, url_, info.UpvertedFiles()[fileIndex], info, offset, length, pathEscaper)
+}
+
+// VNET: như newRequest nhưng nhận thẳng FileInfo (xem urlForFile).
+func newRequestForFile(
+	ctx context.Context,
+	url_ string, fileInfo metainfo.FileInfo,
+	info *metainfo.Info,
+	offset, length int64,
+	pathEscaper PathEscaper,
+) (*http.Request, error) {
+	url_ = urlForFile(url_, fileInfo, info, pathEscaper)
 	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url_, nil)
 	if err != nil {
 		return nil, err
```
