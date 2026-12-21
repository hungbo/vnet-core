# Kiểm chứng phần Windows — làm tay trên máy thật

Năm tính năng dưới đây gọi thẳng API của Windows. Không máy Mac/Linux nào chạy
được, và `scripts/verify.py` cũng không với tới — nên đây là phần **duy nhất**
của hệ thống chưa có phép kiểm tự động.

Chuẩn bị:

```
bash scripts/build-client.sh          # sinh dist/vnet-client-amd64.exe (và arm64)
bash scripts/build-client.sh dev arm64   # chỉ arm64
```

**Đầu tiên hãy mở thử tệp .exe và xem giao diện có lên không.** Nếu hiện hộp
thoại `Wails applications will not build without the correct build tags` thì
binary build thiếu `-tags desktop,production` — script hiện đã tự chặn trường
hợp này, nhưng tệp cũ build trước đó vẫn hỏng, phải build lại.

Chép tệp `.exe` sang một máy Windows **dùng thử được** (đừng chạy trên máy đang
phục vụ khách — bài 1 khoá bàn phím, bài 3 sửa tệp hosts, bài 4 cài đè ứng dụng).
Mở Cài đặt trong máy khách, khai đúng **Mã máy** và **Địa chỉ server**.

Chạy bộ kiểm đơn vị dành riêng cho Windows trước:

```
cd client\src
go test ./...
```

`locker_windows_test.go` chỉ chạy trên Windows; nó phủ bảng phím bị chặn. Phần
còn lại dưới đây phải thử tay.

---

## 0. Bộ cài, dịch vụ nền và cửa sổ

Phần này **không kiểm được từ máy Mac/Linux** — chỉ biên dịch được. Đây là danh
sách bắt buộc trước khi giao cho quán.

1. Chạy `vnet-client-setup-<phiên bản>.exe` với quyền quản trị. Khai địa chỉ máy
   chủ và tài khoản quản trị máy trạm (tên, mật khẩu, nhập lại). Mã máy không hỏi.
2. Mở `services.msc` → phải thấy **VNETClient**, trạng thái *Running*, khởi động
   *Automatic*.
3. Mở `C:\Program Files\VNET Client\config.json` → phải có `server_url`,
   `local_admin_username` và `local_admin_hash` (chuỗi `pbkdf2-sha256$...`).
4. **Khởi động lại máy và KHÔNG đăng nhập Windows.** Ở trang quản trị:
   - máy phải hiện **online**,
   - bấm **Tắt máy** phải có tác dụng.
   Đây là lỗ hổng chính đang sửa: bản cũ chỉ nối WebSocket sau khi khách đăng
   nhập, nên máy trống không nhận được lệnh nào.
5. Đăng nhập Windows → giao diện tự bật, **dán mép phải**, cao hết màn hình, và
   nằm trên cả game toàn màn hình.
6. Mở Task Manager, kết thúc `vnet-client.exe` (bản giao diện) → dịch vụ phải bật
   lại nó trong vòng khoảng 5 giây.
7. Bấm **Đồ ăn** → mở một **cửa sổ Windows riêng**, kéo thả và phóng to được.
   Bấm lần hai → **không** mở cửa sổ thứ hai, chỉ đưa cửa sổ cũ lên trước.
8. Vào game toàn màn hình, nhân viên nhắn tin từ trang quản trị → **cửa sổ hỗ trợ
   phải hiện lên trên game**.
9. Ở trang quản trị: Cài đặt → tab **Tính năng** → tắt Điểm danh. Tải lại giao
   diện máy trạm → nút "Điểm danh" biến mất, và lưới ô còn lại vẫn **đều nhau**.
10. Gỡ cài đặt → dịch vụ biến mất khỏi `services.msc`.

## 1. Khoá màn hình + chặn phím

1. Máy khách đăng nhập, đang ở màn hình chính.
2. Trong admin: **Máy → Khoá**, nhập lý do "hết giờ chơi".
3. Trên máy trạm, lớp phủ phải hiện lý do đó.

Bấm lần lượt và xác nhận **không** thoát ra được:

| Phím | Kỳ vọng |
|---|---|
| `Win` | không mở Start |
| `Alt+Tab` | không chuyển cửa sổ |
| `Alt+F4` | không đóng ứng dụng |
| `Ctrl+Esc` | không mở Start |
| `Alt+Esc` | không chuyển cửa sổ |

Đồng thời phải gõ được chữ thường (thử gõ vào ô lý do nếu có) — chặn quá tay
cũng là lỗi.

**Giới hạn đã biết, không phải lỗi:** `Ctrl+Alt+Del` KHÔNG chặn được. Windows xử
lý tổ hợp này ở tầng dưới hook. Lớp khoá là rào cản, không phải nhà tù.

4. Trong admin: **Máy → Mở khoá** → lớp phủ biến mất, máy về đúng trạng thái
   trước khi khoá: khách đang chơi thì thanh dọc vẫn nổi trên và phím thoát vẫn
   bị chặn; máy chưa ai đăng nhập thì về màn hình khoá.
5. Mở cửa sổ **Hỗ trợ** rồi khoá lại từ admin → cửa sổ hỗ trợ phải **tự đóng**,
   không được phóng toàn màn hình đè lên lớp phủ.

## 1b. Đồng hồ đếm ngược và hết tiền giữa phiên

1. Nạp cho tài khoản thử một số tiền nhỏ (ví dụ đủ chơi 3 phút ở giá đang cài).
2. Đăng nhập trên máy trạm. Đồng hồ phải hiện **"Số dư còn chơi được"** và **đếm
   ngược**, không phải "Đã chơi" đếm lên.
3. Còn dưới 5 phút thì số phải **đổi màu cảnh báo**.
4. Nạp thêm tiền ở quầy → đồng hồ trên máy trạm phải **dài ra ngay**, không phải
   chờ tới phút sau.
5. Để chạy cho hết tiền. Đúng lúc số dư cạn:
   - phiên phải tự đóng,
   - máy phải về **màn hình khoá có ô đăng nhập**, kèm dòng "Hết số dư — vui lòng
     nạp thêm để chơi tiếp" (dòng này tự ẩn sau hai phút),
   - cửa sổ phụ đang mở phải tự đóng,
   - máy phải về trạng thái sẵn sàng ở trang Máy,
   - nạp thêm tiền rồi đăng nhập lại được ngay, không cần ai bấm Mở khoá.
6. Kiểm trang Giao dịch của khách: **đúng một dòng** "Tiền giờ" cho cả phiên, và
   số tiền bằng đúng phần số dư đã giảm.

## 2. In hoá đơn ra máy in nhiệt

1. Admin → **Máy in** → khai máy in thật (IP + cổng 9100).
2. Cài đặt → tab **Hoá đơn**: đặt tiêu đề, chân trang, mã số thuế.
3. Đơn hàng → **In hoá đơn**.

Trên tờ giấy phải thấy: tên quán, mã số thuế, tiêu đề vừa đặt, danh sách món,
tổng tiền, chân trang vừa đặt — và **giấy tự cắt**.

Quan trọng nhất: **dấu tiếng Việt phải đúng** (`Cà phê sữa`, không phải
`Ca phe sua` hay ô vuông). Nếu sai, kiểm lại `code_page` và `encoding` của máy in
trong trang Máy in.

## 3. Chặn website (ghi tệp hosts + trang chặn cổng 80)

1. Admin → **Lịch sử & chặn web** → **Luật chặn** → thêm `facebook.com`, gán cho nhóm máy đang thử.
2. Trên máy trạm, mở `C:\Windows\System32\drivers\etc\hosts` bằng Notepad
   (chạy với quyền quản trị).
3. Phải thấy một khối `# VNET BEGIN … # VNET END` chứa `127.0.0.1 facebook.com`.
   **Các dòng khác trong tệp phải còn nguyên** — đây là chỗ dễ hỏng nhất.
4. Mở trình duyệt vào `http://facebook.com` → trang chặn của VNET. Vào
   `https://facebook.com` → lỗi kết nối của trình duyệt (đúng như thiết kế).
5. Gỡ khỏi danh sách chặn → khối `# VNET …` biến mất, tệp hosts trở lại như cũ.

### 3b. Tên con, trang HTTPS, DNS an toàn (CHƯA ai thử trên Windows thật)

Mã ở `client/src/webblock_os_windows.go` và `webdns.go`. Đang chặn `facebook.com` cho máy thử; mở PowerShell quyền quản trị.

1. `Resolve-DnsName m.facebook.com` → `127.0.0.1`. Ra địa chỉ khác là luật NRPT chưa ăn: xem
   `Get-DnsClientNrptRule` (phải có một luật tên miền `.facebook.com`, máy chủ `127.0.0.1`) và dòng `[chặn web]` trong
   nhật ký dịch vụ (cổng 53 bận thì có dòng "không mở được cổng DNS").
2. `Resolve-DnsName google.com` → địa chỉ thật. Vào vài trang không bị chặn, mở một game online: phải như thường.
3. Chrome, Edge, Cốc Cốc, mỗi trình duyệt vào `https://m.facebook.com` → lỗi kết nối. Quầy → **Nhật ký vi phạm** có
   `m.facebook.com` trong vài giây; bấm tải lại liên tục thì vẫn chỉ một dòng trong 5 phút.
4. Chrome → Cài đặt → Bảo mật → **Sử dụng DNS an toàn**: bị khoá ở trạng thái tắt. Cốc Cốc không bị khoá: thử chọn một
   nhà cung cấp rồi vào `https://facebook.com` (phải vẫn bị chặn) và `https://m.facebook.com` (ghi lại kết quả).
5. Thêm luật **Cho phép** `work.facebook.com`, chờ một phút: `Resolve-DnsName work.facebook.com` ra địa chỉ thật.
6. Xoá hết luật, chờ một phút: `Get-DnsClientNrptRule` không còn luật của VNET, `m.facebook.com` vào được, ô DNS an toàn
   của Chrome mở lại được.
7. Tắt ngang dịch vụ lúc đang chặn (`taskkill /f /im vnet-client.exe`): các trang khác vẫn vào bình thường.

### 3c. Lịch sử web (CHƯA ai thử trên Windows thật)

Phần đọc tệp History đã thử với Chrome thật trên macOS; trên Windows cần xem đường dẫn hồ sơ và quyền đọc.

1. **Cài đặt → Máy trạm**: bật **Ghi lịch sử web**. Trong vòng một phút màn hình khoá của máy thử có dòng báo.
2. Đăng nhập bằng một hội viên. Mỗi trình duyệt Chrome, Edge, Cốc Cốc mở hai trang khác nhau, một trang mở ba lần.
3. Quầy → **Lịch sử web**: trong khoảng một phút có đủ các trang, đúng máy, đúng hội viên, đúng số lần; không có địa chỉ
   đầy đủ. Thử cả trình duyệt chạy từ ổ game (có `--user-data-dir`).
4. Rút dây mạng, mở thêm hai trang, cắm lại sau 3 phút → hai trang đó hiện ra, đúng giờ lúc mở.
5. Đang chơi game toàn màn hình: cột CPU của `vnet-client.exe` trong Task Manager gần 0.
6. Tắt **Ghi lịch sử web** → dòng báo biến mất, mở trang mới thì quầy không thấy thêm gì.

## 4. Cài bản cập nhật

1. `bash scripts/build-server.sh` rồi `bash scripts/build-client.sh` với số hiệu
   phiên bản cao hơn bản đang chạy.
2. Admin → **Cập nhật máy khách** → công bố bản mới, dán **đúng chuỗi SHA-256**
   mà `build-client.sh` in ra.
3. Máy khách (tài khoản nhân viên) → Cài đặt → **Kiểm tra cập nhật** → hiện bản mới.
4. Để một khách đang chơi: xem `logs\service.log` → dòng "có bản ... nhưng máy
   đang có khách — để lần sau", tệp .exe **không đổi**.
5. Khách đăng xuất. Trong vòng 10 phút (khởi động lại dịch vụ thì 90 giây):
   dòng "đã cài bản ...", giao diện tắt rồi bật lại, ô "Phiên bản" hiện số mới,
   và không còn tệp `vnet-client.exe.old*` nào sau lần kiểm kế tiếp.
6. Thử bản băm SAI: sửa một ký tự trong ô Băm → dịch vụ phải **từ chối**, tệp
   .exe không đổi.

## 5. Chụp màn hình (GDI)

1. Máy trạm đang mở một cửa sổ dễ nhận ra.
2. Admin → **Máy → Chụp màn hình**.
3. Ảnh hiện ra phải là **màn hình thật của máy đó**, không phải ảnh đen hoặc ảnh
   của máy khác.
4. Thử với máy có hai màn hình: ảnh phải phủ hết vùng làm việc.

---

## 6. Máy tự khai cấu hình

Máy trạm đọc cấu hình MỘT lần lúc khởi động rồi gửi kèm mỗi lần báo cáo. Ba
trong bốn giá trị lấy qua gopsutil nên chạy được ở mọi nơi; riêng **tên GPU phải
hỏi WMI qua PowerShell**, và đó là thứ duy nhất trong cả gói không kiểm được từ
máy không phải Windows.

1. Chạy máy trạm, xem nhật ký dòng `cấu hình máy: CPU=... GPU=... RAM=...GB Ổ đĩa=...GB`.
   Bốn giá trị phải khớp với **Task Manager → Performance**.
2. Admin → **Máy → Sửa**: bốn ô CPU / GPU / RAM / Ổ cứng phải tự điền đúng, kể
   cả khi trước đó bỏ trống hoặc gõ sai. Đây là chỗ trước đây phải nhập tay.
3. Máy **hai card đồ hoạ** (đồ hoạ tích hợp + card rời): ô GPU phải ra **card
   rời**, không phải card tích hợp.
4. Máy **không có card rời**: ô GPU vẫn phải có tên card tích hợp, không được rỗng.
5. Không được thấy cửa sổ đen PowerShell nhấp nháy trên màn hình khách lúc máy
   trạm khởi động.
6. Rút mạng vài phút rồi cắm lại: cột **IP** và **MAC** trên trang Máy phải
   giữ nguyên chứ không nhấp nháy trống — mỗi báo cáo cách nhau 15 giây.
7. Admin → **Máy → Phần cứng**: cột **Đã bật** phải khớp với `systeminfo | find
   "System Boot Time"`.
8. Ổ đĩa: cột **Ổ cứng** phải là phần trăm ổ `C:` thật, không phải 0%. Đường dẫn
   `"/"` cứng trong bản cũ không trỏ tới đâu trên Windows.

---

## 7. Màn hình khoá và quyền dùng máy

Toàn bộ mục này KHÔNG dính gì tới đăng nhập/khoá máy của Windows. Quán thường
để Windows tự đăng nhập vào một tài khoản dùng chung, nên khoá của Windows không
bảo vệ được gì.

1. Bật máy, chưa ai đăng nhập VNET: màn hình phải bị **phủ kín** bởi ô đăng nhập
   VNET. Không thấy desktop, không thấy taskbar, không mở được ứng dụng nào.
2. Thử `Alt+Tab`, `Win`, `Ctrl+Esc`, `Alt+F4`: không thoát ra được.
   (`Ctrl+Alt+Del` thì Windows luôn ưu tiên — không hook được, và không nên hook.)
3. Trang quản trị phải thấy máy ở trạng thái **Sẵn sàng**, không phải Ngoại tuyến.
4. Đăng nhập bằng tài khoản hội viên: màn hình mở ra, cửa sổ thu về **thanh dọc
   mép phải**, dùng máy bình thường. `Alt+Tab`, `Win`, `Alt+F4` dùng được như
   máy thường (chuyển giữa game và Discord, tắt game).
4b. Đăng nhập bằng tài khoản **nhân viên** vào CÙNG ô đó: phải ra màn hình quản
   trị ("Không tính giờ"), và trang quản trị **không được** thấy phiên nào mới
   mở cho máy này.
5. Bấm **Đăng xuất**: quay lại đúng màn hình khoá phủ kín ở bước 1, và các phím
   ở bước 2 lại bị chặn.
6. Khách hết tiền giữa phiên: máy tự về màn hình khoá, không kẹt ở desktop.
7. Khởi động lại máy trong lúc đang đăng nhập: bật lên phải là màn hình khoá,
   không phải tự vào lại phiên cũ.
8. **Reboot giữa phiên (đóng băng)**: đang chơi thì khởi động lại máy. Bật lên
   phải là màn hình khoá. Xem trang quản trị → phiên cũ phải **đã đóng** (chốt
   sổ tới lúc reboot), máy không còn "đang dùng". Đăng nhập lại (kể cả cùng tài
   khoản) phải mở **phiên MỚI**, không nối lại phiên cũ.
9. Reboot rồi **bỏ đó không đăng nhập ai**: sau khoảng một phút, phiên cũ trên
   trang quản trị phải tự đóng — máy không được nằm ở màn hình khoá mà đồng hồ
   vẫn chạy.
10. **Tắt máy giữa phiên mà không đăng xuất** (và KHÔNG bật lại): sau khoảng
    2–3 phút, phiên trên trang quản trị phải tự đóng, và tiền chỉ tính tới lúc
    máy còn báo tín hiệu — không tính phần máy đã tắt. Máy được giải phóng cho
    khách kế tiếp.

### 7a. Kích thước và vị trí cửa sổ

Phần tính toán đã có bài kiểm ở `window_test.go` cho năm độ phân giải, nhưng
việc Wails đặt cửa sổ đúng chỗ thì chỉ Windows mới trả lời được.

1. Thanh điều khiển phải **cao khoảng 70% màn hình** và **căn giữa theo chiều
   dọc** ở mép phải — không che khay hệ thống, không chạm mép trên.
2. Bấm **Đồ ăn**: cửa sổ mới phải nằm **giữa màn hình**, rộng ~70% và cao ~80%.
   Không được nằm đè lên thanh điều khiển ở mép phải.
3. Bấm **Hỗ trợ**: giống hệt bước 2.
4. Máy hai màn hình: cửa sổ phải ra giữa **màn hình đang chứa thanh điều khiển**,
   không phải màn hình thứ nhất.
5. Trong cửa sổ Đồ ăn, **giỏ hàng hiện sẵn ở cột bên phải** — không phải bấm
   biểu tượng giỏ mới thấy.
6. Thanh điều khiển phải **nằm trên** mọi cửa sổ khác, kể cả game toàn màn hình.
7. Bấm nút **–** ở góc phải thanh: thanh thu về một **dải hẹp bám mép phải**.
   Bấm vào dải đó thì mở lại. Dải phải vẫn nằm trên các cửa sổ khác.
8. Đăng xuất trong lúc đang thu gọn: phải quay về màn hình khoá **phủ kín**,
   không phải một dải hẹp.
9. Chưa đăng nhập: **không** có nút ẩn nào — lớp khoá không được thu gọn.

### 7b. Tài khoản quản trị máy trạm

Đường vào chắc chắn có khi mất mạng. Không thử được thì đừng giao máy cho khách.

1. Màn hình khoá phải hiện **tên máy** ngay dưới logo, đúng tên máy Windows.
   Không còn nút "Mở khoá kỹ thuật" hay ô PIN.
2. **Rút dây mạng** khỏi máy trạm. Đợi một phút. Thử tài khoản hội viên: phải
   báo lỗi kết nối, máy vẫn khoá.
3. Gõ tài khoản quản trị máy trạm với mật khẩu **sai**: bị từ chối, máy vẫn
   khoá, mỗi lần sai chậm khoảng một giây.
4. Gõ **đúng**: màn hình mở ra, cửa sổ thu nhỏ, dùng được desktop. Không có
   phiên nào được mở và không có tiền nào bị trừ.
5. Trong lúc đang bảo trì, dừng dịch vụ nền: máy **không được tự tắt** (lớp
   chống phá đứng yên khi đang bảo trì).
6. Đăng nhập một hội viên: chế độ bảo trì phải tắt, máy quay về hoạt động bình
   thường.
7. Cắm mạng lại. Ở trang quản trị, **Cài đặt → Máy trạm**, đặt tài khoản khác
   rồi Lưu. Trong khoảng 15 giây, tài khoản mới mở được máy, tài khoản đặt lúc
   cài **không** mở được nữa. Rút mạng: tài khoản mới vẫn mở được.
8. Xoá tên tài khoản ở trang quản trị rồi Lưu: máy quay về tài khoản đặt lúc cài.
9. Mở `config.json` và `policy.json` bằng Notepad: **không được thấy mật khẩu**,
   chỉ thấy chuỗi bắt đầu bằng `pbkdf2-sha256$`. Gọi `GET /api/settings/client`
   bằng tài khoản hội viên: **không** được có `local_admin_hash`.

### 7c. Mất mạng: tài khoản nhân viên KHÔNG mở được máy

Bản cũ ghi tên và băm mật khẩu nhân viên vào `%AppData%\VNET\offline-staff.json`
để mở máy lúc mất mạng. Tệp đó nằm trong thư mục của tài khoản Windows dùng chung
của khách: khách đọc được băm để dò mật khẩu, và ghi được để tự thêm một "nhân viên"
rồi rút dây mạng mở máy. Đường đó đã bỏ; lúc mất mạng chỉ tài khoản quản trị máy
trạm mở được máy.

1. Khi **còn mạng**, đăng nhập bằng một tài khoản nhân viên rồi đăng xuất.
2. **Rút dây mạng**, đăng nhập lại đúng tài khoản đó: phải **bị từ chối** với câu
   "Không kết nối được máy chủ. Khi mất mạng chỉ tài khoản quản trị máy trạm mở
   được máy". Máy vẫn khoá.
3. Vẫn mất mạng, đăng nhập bằng **tài khoản quản trị máy trạm**: máy mở ở chế độ
   bảo trì, không có phiên, không trừ tiền.
4. Mở thư mục `%AppData%\VNET`: **không có** `offline-staff.json` (giao diện xoá tệp
   do bản cũ để lại mỗi lần khởi động).

### 7d. Không còn tài khoản mặc định

Bản cũ mở được mọi máy bằng `admin` / `admin` cho tới lần đăng nhập nhân viên
đầu tiên. Cửa đó đã bỏ; đường vào lúc mới cài là tài khoản quản trị máy trạm.

1. Cài lên một máy sạch, **không cắm mạng**. Đăng nhập `admin` / `admin` (khác
   mật khẩu đã đặt lúc cài): phải **bị từ chối**.
2. Đăng nhập bằng tài khoản quản trị máy trạm đã đặt lúc cài: phải mở được.

## 8. Lớp chống phá giờ chơi

**Không thử mục này trên máy đang có khách.** Nó kết thúc bằng việc tắt máy.

1. `services.msc` → dịch vụ **VNET Client Agent** phải ở chế độ Automatic, và
   trong tab *Recovery* cả ba lần hỏng đều là *Restart the Service*.
2. Tắt dịch vụ bằng `sc stop VNETClientAgent`: Windows phải **tự bật lại** sau
   khoảng 5 giây. Đây là lớp bảo vệ chính, không phải lớp canh trong giao diện.
3. Đặt dịch vụ sang **Disabled** rồi tắt nó. Giao diện sẽ thử bật lại mỗi 5 giây
   và thất bại; sau khoảng **30 giây** máy phải **khởi động lại** (hoặc tắt, nếu
   **Cài đặt → Máy trạm** chọn tắt máy). Xem `%LOCALAPPDATA%\VNET\logs\ui.log`:
   phải có các dòng `[guard] ... (n/6 lượt)` trước đó.
4. Tạo tệp `maintenance.flag` trong thư mục cài đặt rồi lặp lại bước 3: máy
   **không được tắt**. Xoá tệp đi thì mới tắt lại như bước 3.

4b. **Tác vụ canh chừng** (lớp bịt lỗ `sc stop` mà SCM bỏ sót):
   - `taskschd.msc` → thư mục **VNET**: phải có hai tác vụ, cả hai chạy dưới
     tài khoản **SYSTEM**.
   - Chạy `sc stop VNETClient` (dừng SẠCH, khác với kill ở bước 2). SCM sẽ
     **không** bật lại. Tác vụ theo sự kiện phải bật lại trong vài giây; nếu nó
     không đăng ký được thì tác vụ theo nhịp bật lại trong vòng một phút.
   - Tắt tác vụ theo sự kiện trong Task Scheduler rồi lặp lại: phải vẫn bật lại
     trong vòng một phút.
   - Xem Task Scheduler → History của tác vụ theo sự kiện: nó chỉ được chạy khi
     **dịch vụ VNET** dừng, không phải mỗi lần bất kỳ dịch vụ nào đổi trạng thái.
   - Gỡ cài đặt: cả hai tác vụ phải biến mất khỏi `taskschd.msc`.
5. Tắt máy bình thường bằng nút Start → Shut down: **không** được có dòng
   `[guard]` nào trong nhật ký. Dịch vụ dừng trước giao diện lúc tắt máy là
   chuyện thường, đọc nhầm thành phá hoại là sai.
6. Bật máy lên và bấm giờ: trong **90 giây** đầu lớp canh phải im lặng kể cả khi
   dịch vụ chưa kịp chạy.
7. Chạy `vnet-client.exe` từ một thư mục bất kỳ khi **chưa cài dịch vụ**: không
   bao giờ được tắt máy.
8. Giết tiến trình giao diện trong Task Manager: dịch vụ phải bật lại nó trong
   khoảng 5 giây, và máy quay về màn hình khoá.

---

## 9. Giám sát máy trạm từ trang quản trị

Cần một máy trạm THẬT đang đăng nhập và nối WebSocket, và một trình duyệt mở
trang **Máy** trên trang quản trị. Ba chức năng này chỉ chạy ở tiến trình giao
diện (session của người dùng), không phải dịch vụ nền.

1. **Chụp màn hình**: ở trang Máy, mở dropdown "Khác" của máy đó → **Chụp màn
   hình**. Trong vài giây một hộp thoại hiện ảnh màn hình hiện tại của máy khách.
   - Máy đang tắt/không nối: bấm phải hiện cảnh báo "chưa kết nối", không phải lỗi đỏ.
   - Ảnh phải là màn hình desktop của KHÁCH, không phải màn hình khoá VNET.
2. **Xem ứng dụng**: dropdown "Khác" → **Xem ứng dụng**. Bảng hiện danh sách ứng
   dụng đang chạy, gộp theo tên, sắp theo RAM giảm dần. Chrome nhiều tiến trình
   con phải gộp thành MỘT dòng với tổng RAM, không phải 30 dòng.
3. **Tắt ứng dụng**: trong bảng trên, bấm **Tắt** ở một ứng dụng vô hại (ví dụ
   notepad đang mở). Xác nhận → ứng dụng tắt, bảng tự nạp lại và dòng đó biến mất.
   - Thử tắt một tiến trình trong danh sách cấm (không hiện nút, hoặc nếu gọi
     thẳng API thì `killed = -1`): `vnet-client`, `csrss`, `winlogon`, `lsass`,
     `services`, `wininit`, `smss`, `svchost`. Máy KHÔNG được sập, lớp khoá VNET
     KHÔNG được tắt.
4. Nhật ký kiểm toán: mỗi lần chụp/xem/tắt phải có một dòng `remote_screenshot`
   / `remote_process-list` / `remote_process-kill` trong bảng `audit_logs`, kèm
   ai bấm và máy nào.

---

## Ghi lại kết quả

Mỗi mục ghi **đạt / sai** kèm một câu mô tả thứ nhìn thấy. Mục nào sai thì chụp
màn hình hoặc chép nguyên văn thông báo lỗi — mô tả "không chạy" không đủ để
tìm ra nguyên nhân.

---

## 10. Giám sát giao diện, mất kết nối, cảnh báo

Đặt **Cài đặt → Máy trạm** về 30 giây / 90 giây cho nhanh; xong thì trả lại 60 / 300.

1. **Giao diện treo.** Đóng băng tiến trình giao diện (Resource Monitor → Suspend
   Process). Trong khoảng 15–20 giây dịch vụ phải tắt nó và bật bản mới;
   `logs\service.log` có dòng `[giám sát] giao diện không phản hồi...`.
2. **Mất kết nối, bậc một.** Hội viên đang chơi, tắt máy chủ VNET. Sau ngưỡng khoá
   màn hình phải phủ kín với dòng "Mất kết nối máy chủ — đang thử lại".
3. Bật lại máy chủ trước ngưỡng khởi động lại: màn hình tự mở, phiên cũ vẫn còn.
4. **Mất kết nối, bậc hai.** Tắt máy chủ quá ngưỡng khởi động lại: máy phải khởi
   động lại. Bật lên (máy chủ vẫn tắt) phải ở màn hình khoá và **không** khởi
   động lại lần nữa.
5. **Card mạng lạ.** Cắm một USB Wi-Fi hoặc điện thoại phát mạng. Trong 30 giây
   trang Máy hiện nhãn vàng **Có mạng lạ** và một thông báo; máy trạm không bị
   ngắt. Rút ra thì nhãn mất.
6. **Tài khoản Windows.** Máy đăng nhập bằng tài khoản quản trị: nhãn đỏ **TK
   Windows quản trị**. Đổi sang tài khoản thường: nhãn mất.
7. **Bằng tài khoản thường**, thử `sc stop VNETClient`, sửa `config.json`, tạo
   `maintenance.flag`: cả ba phải bị từ chối. Tắt giao diện trong Task Manager:
   bật lại trong vài giây.
8. Đặt biến môi trường người dùng `VNET_SERVER_URL` trỏ đi nơi khác rồi tắt giao
   diện cho nó bật lại: đăng nhập vẫn phải được (bản phát hành bỏ qua biến này).

## 11. Bốn mục ở Cài đặt → Máy trạm (client mới hơn 1.0.35)

Khoảng 25 phút trên một máy không có khách. Ghi lại giá trị đang đặt trước khi đổi,
xong thì trả lại.

1. **Trả QR ở màn hình khoá.** Đặt *Không ai đăng nhập bao lâu thì tắt máy* = 1 phút.
   Để máy ở màn hình khoá, mở **Nạp tiền / Mua combo bằng QR** trước khi hết phút,
   tạo mã cho **Khách mới** rồi để yên 3 phút: máy không được tắt. Huỷ mã, bấm
   **Quay lại đăng nhập**: máy tắt sau khoảng 1 phút.
2. **Bỏ màn QR rồi đi.** Vẫn 1 phút: mở màn QR, không tạo mã, không chạm máy. Máy phải
   tự tắt sau khoảng 11 phút.
3. **Chặn ứng dụng.** Thêm `notepad++` và `Riot Client` (hoặc đổi tên một tệp `.exe`
   thành tên có dấu cách, có dấu). Trong khoảng 15 giây mở lên là bị tắt; `service.log`
   có `[chặn ứng dụng] đã tắt ...`. Thêm `C:\a.exe`: trang báo lỗi đúng số dòng.
4. **Tắt giao diện liên tục.** Đăng nhập một hội viên, chọn *Tắt máy* ở *Khi phần mềm
   máy trạm bị tắt*, rồi chạy trong cửa sổ lệnh của khách:
   `for /l %i in (1,0,2) do @taskkill /f /im vnet-client.exe & @timeout /t 1 >nul`.
   Máy phải **tắt** trong khoảng một phút; Nhật ký lỗi có dòng `ui-tamper`. Chọn
   *Khởi động lại* rồi làm lại: máy phải khởi động lại.
   (Lệnh của khách không tắt được dịch vụ nền, chỉ tắt được giao diện.)
5. **Lối thoát.** Khởi động lại, **không đăng nhập hội viên nào**, mở máy bằng tài khoản
   quản trị máy trạm rồi chạy lệnh trên 3 phút: máy không được tắt hay khởi động lại,
   giao diện vẫn được bật lại.
6. **Hình nền.** Đặt ba ảnh, *Đổi ảnh sau* 120 giây, xoá tệp của ảnh thứ hai trong thư
   mục `uploads` của máy chủ, khởi động lại máy trạm: ảnh thứ nhất và thứ ba phải thay
   phiên nhau. `ui.log` có `[hình nền] không tải được ...` mỗi phút.

## 12. Tách gói Riot: máy chủ gộp metadata, nhận thư mục có sẵn (CHƯA ai thử trên Windows thật)

Kế hoạch và quyết định: `research/tach-riot-plan.md` (thư mục gốc, ngoài repo). Cần máy chủ quán có bản này và gamemaster 0.1.35
đã phát hai gói "Lien Minh Huyen Thoai" (LMHT + ĐTCL) và "VALORANT". Làm ban đêm (giới nghiêm 22:00–06:00), trên một máy trạm
không có khách.

1. **Trước khi tải gói mới** (chỉ có "Riot Games"): trang Game vẫn như cũ; nhịp tim gửi
   `riot_metadata_source = E:\Games\Riot Games\_vnet\ProgramData\Riot Games` (xem `policy.json` cạnh `vnet-client.exe` trên
   máy trạm hay `logs\service.log`). Không có thư mục `E:\Games\.vnet-riot`.
2. **Tải gói mới lần đầu.** Bấm Tải "Lien Minh Huyen Thoai": suốt lúc tải lần đầu, nguồn metadata vẫn là gói cũ (gói chưa xong bản
   đầu thì không được dùng).
3. **Hai gói xong, gói cũ còn bật.** `server.log` có `[game] gộp metadata Riot của 3 gói vào E:\Games\.vnet-riot\...`.
   Gói có priority cao nhất thắng phần chung (`RiotClientInstalls.json`, `Metadata\Riot Client`) và mỗi sản phẩm nó có.
4. **Tắt dòng "Riot Games" ở quán.** Trong vòng 1 phút: `E:\Games\.vnet-riot\_vnet\ProgramData\Riot Games\RiotClientInstalls.json` có
   `rc_default` = `E:/Games/Lien Minh Huyen Thoai/Riot Client/RiotClientServices.exe`; `Metadata\league_of_legends.live\*.product_settings.yaml`
   trỏ `E:/Games/Lien Minh Huyen Thoai/League of Legends`; `Metadata\valorant.live\*.product_settings.yaml` trỏ
   `E:/Games/VALORANT/VALORANT/live`. Không còn đường dẫn `D:/` nào (`findstr /s /i "D:/" *.json *.yaml`).
5. **Máy trạm.** Khởi động lại máy thử. `service.log`: `[riot] đã chép N tệp metadata từ E:\Games\.vnet-riot\...`.
   Bấm lần lượt ô LMHT, ĐTCL, VALORANT: Riot Client lên, không đòi Install/Update/Repair, vào được màn đăng nhập.
   Đặc biệt ô VALORANT: nó chạy Riot Client trong gói VALORANT trong khi `rc_default` là bản trong gói LMHT — chưa ai thử.
   Không được thì bật lại dòng "Riot Games" ở quán (quay lui ngay) và báo lại.
6. **Gói đang cập nhật.** Khi một gói tải bản mới, `E:\Games\.vnet-riot` giữ nguyên tới khi gói đó READY, rồi mới gộp lại.
7. **Nhận thư mục có sẵn** (quán tải qua relay). Ở máy chủ: dời `E:\Games\Riot Games\VALORANT` thành
   `E:\Games\VALORANT\VALORANT` (cùng ổ: đổi tên). Trang Game → Tải game → VALORANT → tích **Dùng dữ liệu có sẵn trong thư mục
   game** → Tải. Game qua bước băm lại (vài phút với 33 GB), tốc độ tải chỉ chạy cho phần thiếu (Riot Client, `_vnet`), rồi READY.
   Không tích thì phải báo "đã có dữ liệu … tích Dùng dữ liệu có sẵn". Một thư mục mà game cục bộ đang dùng thì vẫn bị từ chối.

