// Hàm chuẩn mà Chrome, Cốc Cốc cũ còn thiếu. Cú pháp mới thì đã có build.target trong vite.config.ts lo.

// Nhân dưới 92: ô chọn dạng cây của Element Plus, trang Cài đặt (mốc nạp tặng) và noVNC (mảng byte) cần `at`.
for (const proto of [Array.prototype, Object.getPrototypeOf(Uint8Array.prototype)]) {
  if (!proto.at) {
    Object.defineProperty(proto, 'at', {
      configurable: true,
      writable: true,
      value(this: ArrayLike<unknown>, index: number) {
        return this[index < 0 ? this.length + index : index];
      }
    });
  }
}

// Nhân dưới 85: khung chat và clipboard của noVNC cần `replaceAll`.
if (!String.prototype.replaceAll) {
  // eslint-disable-next-line no-extend-native -- bù đúng hàm chuẩn, chỉ khi trình duyệt thiếu
  Object.defineProperty(String.prototype, 'replaceAll', {
    configurable: true,
    writable: true,
    value(this: string, search: string | RegExp, replacement: string) {
      const pattern =
        search instanceof RegExp ? search : new RegExp(search.replace(/[$()*+.?[\\\]^{|}]/g, '\\$&'), 'g');
      return this.replace(pattern, replacement);
    }
  });
}
