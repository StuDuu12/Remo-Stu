Bản Remo-Stu đầu tiên, dựa trên [StatHop](https://github.com/qthanhfc/StatHop) v1.0.4 (giấy phép MIT).

## Điểm mới

- App Windows nhận kết nối qua Wi-Fi và Tailscale cùng lúc, nên điện thoại dùng được cả ở nhà lẫn trên 4G/5G.
- Khi quét mã QR ở nhà, trang tự chuyển sang địa chỉ Tailscale nếu điện thoại đang bật Tailscale.

## Cài đặt (Windows 10/11, 64-bit)

1. Tải file `Remo-Stu-v1.0.4-windows-x64.zip` bên dưới và giải nén toàn bộ.
2. Mở `Remo-Stu.exe`. App chưa có chữ ký số nên Windows có thể cảnh báo. Nếu bạn tải từ trang này, chọn **More info → Run anyway**.
3. Khi Windows hỏi quyền mạng, cho phép **Private networks**.
4. Quét mã QR bằng điện thoại.

Để dùng qua 4G/5G, cài [Tailscale](https://tailscale.com) trên cả máy tính và điện thoại, rồi đăng nhập cùng một tài khoản. Không cần mở cổng trên router.
