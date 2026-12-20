// Chrome và Cốc Cốc nhân dưới 92 chưa có Array.prototype.at, mà ô chọn dạng cây của Element Plus
// và trang Cài đặt (thêm mốc nạp tặng) cần nó. Cú pháp mới thì đã có build.target trong vite.config.ts lo.
if (!Array.prototype.at) {
  // eslint-disable-next-line no-extend-native -- bù đúng hàm chuẩn, chỉ khi trình duyệt thiếu
  Object.defineProperty(Array.prototype, 'at', {
    configurable: true,
    writable: true,
    value(this: unknown[], index: number) {
      return this[index < 0 ? this.length + index : index];
    }
  });
}
