/**
 * Phần màn hình còn thấy khi bàn phím điện thoại hiện lên, để hộp thoại đứng trên bàn phím thay vì bị che nút Lưu
 * (styles/css/mobile.css). Safari trên iPhone không thu nhỏ trang khi mở bàn phím, chỉ báo qua visualViewport.
 */
export function setupMobileViewport() {
  const vv = window.visualViewport;
  if (!vv) return;

  const root = document.documentElement.style;

  const update = () => {
    // Người dùng đang chụm hai ngón phóng to thì để yên, không thì hộp thoại co lại theo.
    if (vv.scale > 1.01) return;

    root.setProperty('--vvh', `${vv.height}px`);
    root.setProperty('--vvt', `${vv.offsetTop}px`);
  };

  vv.addEventListener('resize', update);
  vv.addEventListener('scroll', update);
  update();
}
