#!/bin/bash
set -e

# Dựng một mình vnet-server.exe cho Windows (trang quản trị nhúng sẵn) vào thư mục cho trước.
#
#   bash scripts/build-server-exe.sh 1.2.0 /tmp/ra      # ra /tmp/ra/vnet-server.exe
#
# Hai nơi gọi: scripts/build-server-windows.sh (bộ cài) và backend/cmd/ky-phat-hanh (gói tự cập nhật). Cờ dựng chỉ
# sửa ở đây để hai tệp luôn giống nhau.
#
# Cần: Go 1.25+, pnpm.

VERSION=${1:?thiếu số phiên bản}
OUT_DIR=$(mkdir -p "${2:?thiếu thư mục ra}" && cd "$2" && pwd)
ROOT=$(cd "$(dirname "$0")/.." && pwd)
ICON="$ROOT/client/src/build/windows/icon.ico"

# Số phiên bản dạng a.b.c.d cho thông tin tệp của Windows; "dev" thành 0.0.0.0.
WIN_VER=$(echo "$VERSION" | sed 's/^v//')
echo "$WIN_VER" | grep -Eq '^[0-9]+(\.[0-9]+){0,3}$' || WIN_VER=0.0.0.0
while [ "$(echo "$WIN_VER" | tr -cd . | wc -c)" -lt 3 ]; do WIN_VER="$WIN_VER.0"; done

# -------------------------------------------------------------- trang quản trị
echo "-> Building Admin UI..."
cd "$ROOT/admin"
# .env mang mã phản hồi 8888/7777/9999 và chế độ route; build thiếu nó cho ra
# trang quản trị hỏng (xem Dockerfile).
test -f .env || { echo "LỖI: thiếu admin/.env" >&2; exit 1; }
# Chỉ cài khi chưa có, và gọi thẳng vite thay vì `pnpm build`: pnpm 11 chạy
# lại `pnpm install` trước mỗi script, rồi dừng hẳn vì các mục allowBuilds
# trong pnpm-workspace.yaml còn để trống — dù node_modules đã đầy đủ.
[ -d node_modules ] || pnpm install --frozen-lockfile
./node_modules/.bin/vite build --mode prod
# Dọn bản build cũ trước khi chép: vite đặt tên tệp theo băm nội dung, nên chép
# đè cứ cộng dồn — thư mục này từng phình tới 400 MB và nhét hết vào .exe.
# index.html được giữ vì đó là tệp giữ chỗ có trong git.
mkdir -p ../backend/cmd/server/embed
find ../backend/cmd/server/embed -mindepth 1 -maxdepth 1 ! -name index.html -exec rm -rf {} +
cp -r dist/* ../backend/cmd/server/embed/

# ---------------------------------------------------------------------- Go
echo "-> Building vnet-server.exe..."
cd "$ROOT/backend"
# Icon và thông tin phiên bản cho vnet-server.exe — cùng icon với máy khách.
# Tệp .syso cạnh mã nguồn thì `go build` tự nhúng; xoá ngay để không lọt vào git.
WINRES_DIR=$(mktemp -d)
cp "$ICON" "$WINRES_DIR/icon.ico"
cat > "$WINRES_DIR/winres.json" <<JSON
{
  "RT_GROUP_ICON": { "APP": { "0000": "icon.ico" } },
  "RT_VERSION": {
    "#1": {
      "0000": {
        "fixed": { "file_version": "$WIN_VER", "product_version": "$WIN_VER" },
        "info": {
          "0409": {
            "CompanyName": "VNET",
            "FileDescription": "VNET Server",
            "FileVersion": "$WIN_VER",
            "LegalCopyright": "VNET",
            "OriginalFilename": "vnet-server.exe",
            "ProductName": "VNET Server",
            "ProductVersion": "$WIN_VER"
          }
        }
      }
    }
  }
}
JSON
(cd cmd/server && go run github.com/tc-hib/go-winres@v0.3.3 make \
    --in "$WINRES_DIR/winres.json" --arch amd64 --out rsrc)
rm -rf "$WINRES_DIR"

# -tags timetzdata: Windows không có cơ sở dữ liệu múi giờ của Go. Thiếu nó thì
# LoadLocation("Asia/Ho_Chi_Minh") thất bại, và giá theo giờ, giờ giới nghiêm,
# lịch chạy job lệch sang UTC — không báo lỗi gì.
GOOS=windows GOARCH=amd64 CGO_ENABLED=0 go build -buildvcs=false -tags timetzdata \
  -ldflags="-s -w -X main.version=$VERSION" -o "$OUT_DIR/vnet-server.exe" ./cmd/server
rm -f cmd/server/rsrc_windows_*.syso
