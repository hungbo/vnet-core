import { Comment, getCurrentInstance, onBeforeMount, unref } from 'vue';
import type { SetupContext } from 'vue';
import { ElOption } from 'element-plus/es';
import { $t } from '@/locales';

/** global table column align */
ElTable.TableColumn.props.align = {
  type: String,
  default: 'center'
};

/** Đo chữ tiêu đề cột: đậm 600, 14px, cùng font với trang (một canvas dùng chung). */
let thuocDo: CanvasRenderingContext2D | null = null;
function rongChu(text: string) {
  thuocDo ??= document.createElement('canvas').getContext('2d');
  if (!thuocDo) return 0;
  thuocDo.font = `600 14px ${getComputedStyle(document.body).fontFamily}`;
  return Math.ceil(thuocDo.measureText(text).width);
}

/** Cột nút bấm (nhận theo tên cột hoặc prop): thành hàng nút ở cuối thẻ trên điện thoại. */
const COT_THAO_TAC = ['vnetPages.common.action', 'vnetPages.dashboard.actions', 'common.operate'] as const;
const PROP_THAO_TAC = ['actions', 'operate'];

/** Cột chữ dài (rộng từ mức này, hay bị cắt bằng dấu ba chấm) chiếm cả hàng của thẻ; còn lại hai cột một hàng. */
const RONG_CA_HANG = 170;

/** Chữ trong một nút Vue; gặp component (thẻ, nút bấm, ảnh…) thì trả null vì không biết nó vẽ ra gì. */
function chuTrong(node: any): string | null {
  if (node === null || node === undefined || typeof node === 'boolean' || node.type === Comment) return '';
  if (typeof node === 'string' || typeof node === 'number') return String(node);
  if (Array.isArray(node)) {
    const parts = node.map(chuTrong);
    return parts.includes(null) ? null : parts.join('');
  }
  if (typeof node.type === 'object' || typeof node.type === 'function' || ['img', 'input'].includes(node.type))
    return null;
  return chuTrong(node.children);
}

function danhDauO(col: any, props: any) {
  const lop = [col.className];
  if (col.type === 'index') {
    lop.push('dt-index');
  } else if (col.type === 'default') {
    const thaoTac = PROP_THAO_TAC.includes(props.prop) || COT_THAO_TAC.some(key => $t(key) === col.label);
    const dai = !props.width && (props.showOverflowTooltip || Number(props.minWidth) >= RONG_CA_HANG);
    if (thaoTac) lop.push('dt-actions');
    else if (dai) lop.push('dt-wide');

    const veO = col.renderCell;
    col.renderCell = (data: any) => {
      const cell = veO(data);
      if (cell?.props && !thaoTac) {
        cell.props['data-label'] = col.label;
        // Ô không có gì ('' hoặc gạch ngang): thẻ trên điện thoại bỏ hẳn cho ngắn.
        if (['', '-', '—', '–'].includes(chuTrong(cell.children)?.trim() ?? 'có')) cell.props['data-trong'] = '';
      }
      return cell;
    };
  }
  col.className = lop.filter(Boolean).join(' ') || undefined;
}

/**
 * Tiêu đề cột không xuống dòng: cột hẹp hơn chữ tiêu đề (cộng mũi tên sắp xếp, nút lọc) thì nới ra vừa một dòng —
 * cột cố định nới `width`, cột co giãn nới `min-width`. Element Plus để cấu hình cột ở `instance.columnConfig`, dựng
 * trong onBeforeMount của nó; hàm dưới đây đăng ký sau nên chạy sau, trước khi cột vào bảng ở onMounted.
 *
 * Cùng chỗ này chuẩn bị cho điện thoại: mỗi dòng bảng vẽ thành một thẻ (styles/css/mobile-table.css), không còn hàng
 * tiêu đề, nên từng ô tự mang tên cột ở `data-label` và lớp cho biết nó là ô gì. Máy tính không có CSS nào dùng tới.
 */
const TableColumn = ElTable.TableColumn as unknown as { setup: (props: any, ctx: SetupContext<any>) => any };
const setupColumn = TableColumn.setup;
TableColumn.setup = (props, ctx) => {
  const render = setupColumn(props, ctx);
  const instance: any = getCurrentInstance();
  onBeforeMount(() => {
    const col = instance?.columnConfig?.value;
    if (!col) return;
    danhDauO(col, props);
    if (col.type !== 'default' || typeof col.label !== 'string' || !col.label) return;
    // 1px viền ô + 16px chừa hai bên; ô tiêu đề không có lề ngang.
    const can = rongChu(col.label) + (col.sortable ? 24 : 0) + (col.filterable ? 16 : 0) + 17;
    if (col.width !== undefined) {
      if (Number(col.width) < can) {
        col.width = can;
        col.realWidth = can;
      }
    } else if (Number(col.minWidth) < can) {
      col.minWidth = can;
      col.realWidth = can;
    }
  });
  return render;
};

/** global ElCard shadow */
ElCard.props.shadow = {
  type: String,
  default: 'never'
};

/** global ElForm require asterisk position */
ElForm.props.requireAsteriskPosition = {
  type: String,
  default: 'right'
};

/** Chữ thường, bỏ dấu tiếng Việt: "Vàng Đỏ" → "vang do". */
function khongDau(s: string) {
  return s.normalize('NFD').replace(/[̀-ͯ]/g, '').replace(/đ/g, 'd').replace(/Đ/g, 'D').toLowerCase();
}

/**
 * Ô select có tìm kiếm (filterable) lọc không dấu: gõ "vang" ra "Vàng". Element Plus gọi updateOption(query) của
 * từng ElOption để ẩn/hiện nó, mặc định so bằng RegExp phân biệt dấu; thay hàm đó ở một chỗ cho mọi select. Select
 * có filter-method hoặc remote-method riêng thì Element Plus không gọi hàm này.
 */
const setupOption = ElOption.setup!;
ElOption.setup = (props: any, ctx: SetupContext<any>) => {
  const bindings: any = setupOption(props, ctx);
  if (typeof bindings?.updateOption === 'function' && bindings.states) {
    bindings.updateOption = (query: string) => {
      bindings.states.visible =
        khongDau(String(unref(bindings.currentLabel))).includes(khongDau(query)) || props.created;
    };
  }
  return bindings;
};
