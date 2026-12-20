import type { Plugin } from 'vite';

const AWAIT_LINE = 'supportsWebCodecsH264Decode = await _checkWebCodecsH264DecodeSupport();';
const THEN_LINE =
  '_checkWebCodecsH264DecodeSupport().then(ok => { supportsWebCodecsH264Decode = ok; }, () => {});';

/**
 * noVNC có đúng một `await` ngoài cùng (dò xem trình duyệt giải mã được H.264 không). Chrome dưới 89 không đọc được
 * nên cửa sổ Điều khiển màn hình báo "Unexpected reserved word", mà build.target không hạ được cú pháp này.
 * Đổi sang dò ngầm: chưa dò xong thì coi như không có H.264, TightVNC trên máy trạm vốn không gửi H.264.
 */
export function setupNovncPlugin(): Plugin {
  return {
    name: 'vnet:novnc-no-top-level-await',
    apply: 'build',
    transform(code, id) {
      if (!id.includes('@novnc/novnc/core/util/browser.js')) return null;
      if (!code.includes(AWAIT_LINE)) {
        this.error('noVNC đổi mã, không còn dòng await cần thay: xem lại build/plugins/novnc.ts');
      }
      return { code: code.replace(AWAIT_LINE, THEN_LINE), map: null };
    }
  };
}
