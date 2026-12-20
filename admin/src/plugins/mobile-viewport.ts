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

  // Hộp thoại vừa co lại thì ô đang gõ có thể nằm khuất dưới chân hộp thoại: cuộn nó lên, chỉ trong thân hộp thoại.
  const showFocused = () => {
    const el = document.activeElement;
    const body = el?.closest('.el-dialog__body, .el-drawer__body');
    if (!el || !body) return;

    const field = el.getBoundingClientRect();
    const box = body.getBoundingClientRect();
    if (field.top < box.top || field.bottom > box.bottom) body.scrollTop += field.top - box.top - 40;
  };

  vv.addEventListener('resize', () => {
    update();
    showFocused();
  });
  vv.addEventListener('scroll', update);
  update();
}
