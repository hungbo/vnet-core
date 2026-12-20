# Phát hành bản mới (GitHub Release)

Đẩy tag lên GitHub thì GitHub Actions (`.github/workflows/release.yml`) tự dựng bộ cài và đăng vào mục **Releases**. Máy chủ và máy khách có số phiên bản riêng nên có tag riêng.

| Tag | Release | Tệp đính kèm |
|---|---|---|
| `server-X.Y.Z` | VNET Server X.Y.Z | `vnet-server-setup-X.Y.Z.exe`, `SHA256SUMS.txt`; sau khi ký có thêm `vnet-server-X.Y.Z.zip`, `update.json`, `update.json.sig` |
| `client-X.Y.Z` | VNET Client X.Y.Z | `vnet-client-setup-X.Y.Z.exe`, `vnet-client-amd64.exe`, `vnet-client-arm64.exe`, `SHA256SUMS.txt` |

Tệp `.zip` chỉ chứa `vnet-server.exe`, dành cho máy chủ đã cài tự cập nhật từ trang quản trị (xem *Ký để các quán tự cập nhật*). Tên tệp không có chữ `v`. Giai đoạn alpha, mọi Release đều gắn nhãn **Pre-release**. Hai tệp `vnet-client-<kiến trúc>.exe` là tệp dùng để công bố bản cập nhật ở trang quản trị.

## Quy trình

1. Tính năng đã commit, push và qua phần *Verification* trong [AGENTS.md](../AGENTS.md).
2. Cắt tag (annotated) trên đúng commit đó rồi push. Chỉ cắt tag của phần có thay đổi:

   Lời nhắn của tag máy chủ từ dòng thứ hai trở đi là phần **có gì mới** mà chủ quán đọc trên trang quản trị và trong Release. Viết cho chủ quán, không viết cho người lập trình.

   ```bash
   git tag -a server-1.1.18 -m "server 1.1.18" -m "- Thêm nút A ở trang B
   - Sửa lỗi C"
   git tag -a client-1.0.20 -m "client 1.0.20"
   git push origin server-1.1.18 client-1.0.20
   ```

3. Theo dõi ở tab **Actions** → *Release*. Server là phần lâu nhất (dựng trang quản trị, tải PostgreSQL ~320 MB khi cache trống).
4. Mở trang Releases, tải bộ cài về, so SHA-256, cài thử lên một máy.
5. Bản máy chủ đã thử xong thì ký để các quán tự cập nhật (mục dưới).
6. Bản ổn thì bỏ nhãn: `gh release edit server-1.1.18 --prerelease=false`.
7. Máy trạm đã cài: công bố bản cập nhật ở trang quản trị → **Cập nhật máy khách**, dùng `vnet-client-amd64.exe` và SHA-256 trong `SHA256SUMS.txt` (xem [HUONG-DAN.md](HUONG-DAN.md)).

Tag chỉ chạy workflow nằm **trong commit mà nó trỏ tới**. Các tag cắt trước khi có `release.yml` (đến `server-1.1.17` và `client-1.0.19`) sẽ không có Release.

## Ký để các quán tự cập nhật

Máy chủ ở quán chỉ mời cài bản có chữ ký đúng khoá của chủ VNET. Chưa ký thì không quán nào thấy bản đó, kể cả khi Release đã đăng. Nhãn Pre-release không ảnh hưởng.

```bash
cd backend && go run ./cmd/ky-phat-hanh 1.1.36
```

Lệnh dựng `vnet-server.exe` từ tag **trên máy này** (cần Go và pnpm, khoảng vài phút), cho xem commit và nội dung, hỏi xác nhận rồi hỏi mật khẩu khoá. Xong thì đăng zip, `update.json` và `update.json.sig` lên đúng Release đó. Không ký tệp do GitHub dựng: ai chiếm được tài khoản GitHub là thay được tệp đó trước lúc ký.

- **Bộ cài đã đổi từ bản ký trước** (`installer/`, `scripts/build-server-windows.sh`): lệnh hỏi quán có bắt buộc chạy bộ cài không. Đổi PostgreSQL hay cấu hình dịch vụ thì trả lời có: quán ở bản thấp hơn sẽ được báo phải dùng bộ cài thay vì nút Cập nhật.
- **Rút lại một bản lỗi:** `gh release delete-asset server-1.1.36 update.json.sig --repo hungbo/vnet-core --yes`. Quán nào đã cài thì phát bản sửa có số cao hơn; không có đường lùi số bản.
- **Database chỉ được THÊM trong một bản:** khi bản mới không khoẻ, quán tự quay về exe cũ trên database đã nâng. Muốn xoá hay đổi kiểu cột thì làm ở bản sau, khi bản trước đã thôi dùng cột đó.

### Khoá ký

Tạo một lần duy nhất, trên máy của chủ VNET:

```bash
cd backend && go run ./cmd/ky-phat-hanh tao-khoa
```

Lệnh tạo hai khoá trong `~/.vnet-khoa` (`phat-hanh` và `du-phong`), mỗi khoá tự đặt mật khẩu, rồi in hai dòng khoá **công khai** để dán vào `backend/internal/serverupdate/keys.go`. Khoá có hiệu lực từ bản phát hành đầu tiên mang nó.

- Cất `du-phong` ở chỗ khác (USB), xoá khỏi máy. Mất khoá chính thì ký bằng `-khoa <đường dẫn khoá dự phòng>`.
- Khoá riêng và mật khẩu không bao giờ vào repo, GitHub hay tin nhắn. Mất cả hai khoá thì phải đi cài tay ở từng quán một bản mang khoá mới.
- Vẫn nên bật đăng nhập hai lớp cho tài khoản GitHub: bộ cài đầy đủ do GitHub dựng và không có chữ ký này.

## Chạy thử mà không phát hành

Đẩy một nhánh tên `ci/<gì-đó>`: workflow dựng đủ các bộ cài với số phiên bản `0.0.0-ci` nhưng **không** tạo Release. Tệp nằm ở mục *Artifacts* cuối trang lần chạy, giữ 3 ngày. Dùng khi sửa `release.yml` hoặc script build, để khỏi cắt tag chỉ để thử.

## Khi lỗi

- **Job dựng đỏ, chưa có Release:** sửa, commit, rồi cắt lại tag. Tag đang trỏ vào commit cũ nên phải xoá trước:

  ```bash
  git push origin :refs/tags/server-1.1.18 && git tag -d server-1.1.18
  ```

- **Release đã đăng nhưng tệp sai:** `gh release delete server-1.1.18 --cleanup-tag --yes`, sửa rồi cắt lại. Đừng thay tệp trên Release đã đăng: người tải trước đó giữ bản cũ mà số phiên bản vẫn trùng.

## Những thứ được ghim

| Thứ | Nằm ở | Lưu ý |
|---|---|---|
| PostgreSQL portable | `PG_VERSION`, `PG_SHA256` trong `scripts/build-server-windows.sh` | Đổi bản **chính** (16 → 17) là phá dữ liệu quán đang chạy |
| TightVNC (remote desktop) | URL và SHA-256 trong job `client-installer` | `installer/tightvnc.msi` bị `.gitignore`; thiếu nó bộ cài vẫn build nhưng máy trạm không remote được, nên CI tải về và kiểm băm |
| pnpm | `version` trong job `server` | Cùng bản chính với máy phát triển: `admin/pnpm-workspace.yaml` dùng khoá `allowBuilds` của pnpm 11 |
| Go | dòng `go` trong `backend/go.mod`, `client/go.mod` | |
| Chữ trong ghi chú Release | `.github/release-notes/server.md`, `client.md` | |

## Dựng tay trên máy (khi CI hỏng)

Hai script ghi thẳng vào `dist/`, `client/dist/` và `backend/cmd/server/embed/` (kể cả `index.html` đang được git theo dõi), và `build-client.sh` còn `rm -rf client/dist`. Dựng trong một worktree tại đúng tag để không đụng cây làm việc:

```bash
git worktree add ../vnet-release server-1.1.18
cd ../vnet-release
bash scripts/build-server-windows.sh 1.1.18      # cần makensis; ra dist/vnet-server-setup-1.1.18.exe
bash scripts/build-client.sh 1.0.20              # ra client/dist/vnet-client-{amd64,arm64}.exe
```

Với `build-client.sh`, tham số thứ hai là **một chuỗi** (`"amd64 arm64"`); để trống thì dựng cả hai. Bộ cài máy khách (Inno Setup) chỉ dựng được trên Windows.

Bộ cài chưa ký số nên Windows SmartScreen sẽ cảnh báo lúc mở; ghi chú Release đã dặn người dùng bấm *More info* → *Run anyway*.
