<script setup lang="ts">
import { computed, h, onBeforeUnmount, onMounted, ref } from 'vue';
import type { VNodeChild } from 'vue';
import { useRouter } from 'vue-router';
import { createReusableTemplate } from '@vueuse/core';
import { ElMessage, ElMessageBox, ElNotification } from 'element-plus';
import type { FormInstance, FormRules } from 'element-plus';
import dayjs from 'dayjs';
import { useI18n } from 'vue-i18n';
import client from '@/api/client';
import { useWebSocketStore } from '@/store/modules/ws';
import { useAppStore } from '@/store/modules/app';
import { useUIPaginatedTable } from '@/hooks/common/table';
import { vnetTransform } from '@/hooks/common/vnet-table';
import { useRealtimeRefresh } from '@/hooks/common/realtime';
import { useAuth } from '@/hooks/business/auth';
import { formatPlayed, formatRemainingHMS } from '@/utils/remaining';
import TableHeaderOperation from '@/components/advanced/table-header-operation.vue';
import MachineRemoteActions from './modules/machine-remote-actions.vue';
import MachineNoteCell from './modules/machine-note-cell.vue';
import MachineOpenOrdersTag from './modules/machine-open-orders-tag.vue';
import { OPEN_ORDERS_ROW_CLASS, fetchOpenOrders } from './modules/machine-open-orders';
import MachineBatchActions from './modules/machine-batch-actions.vue';
import { fetchAllMachines } from './modules/all-machines';

const { t: $t } = useI18n();
const { hasAuth } = useAuth();
// "Phần cứng" và "Lịch sử gear" nằm trong menu Khác của dòng, cùng các lệnh điều khiển máy.
const pageItems = computed(() => [
  { command: 'hardware', label: $t('vnetPages.machines.hardware') },
  ...(hasAuth('gear.view') ? [{ command: 'gear', label: $t('vnetPages.machines.gearHistory') }] : [])
]);
const router = useRouter();
const wsStore = useWebSocketStore();

const search = ref('');
// Chỉ hiện máy đang có cảnh báo (tài khoản Windows quản trị, card mạng lạ).
const onlyWarnings = ref(false);

// Cột Phiên chạy từng giây theo đồng hồ của trang, không đợi tải lại danh sách.
const now = ref(Date.now());
let tick: ReturnType<typeof setInterval> | null = null;

// --- Nhật ký phần cứng --------------------------------------------------------
// GET /machines/:id/hardware trả về chuỗi số đo mà máy trạm gửi kèm mỗi
// heartbeat. Không có màn hình nào đọc nó, nên nhiệt độ và mức tải máy — thứ
// quán cần để biết máy nào sắp hỏng — không xem được ở đâu cả.

const hwVisible = ref(false);
const hwLoading = ref(false);
const hwMachine = ref<any>(null);
const hwRows = ref<any[]>([]);

function onPageCommand(cmd: string, row: any) {
  if (cmd === 'hardware') openHardware(row);
  else if (cmd === 'gear') router.push({ name: 'vnet_gear', query: { tab: 'history', machine_id: row.id } });
}

async function openHardware(row: any) {
  hwMachine.value = row;
  hwRows.value = [];
  hwVisible.value = true;
  hwLoading.value = true;
  try {
    const res: any = await client.get(`/machines/${row.id}/hardware`, {
      params: { page: 1, page_size: 50 }
    });
    hwRows.value = Array.isArray(res) ? res : res?.items || [];
  } catch (e: any) {
    ElMessage.error(e?.message || $t('vnetPages.machines.messages.loadError'));
  } finally {
    hwLoading.value = false;
  }
}

function pct(v: number | null | undefined) {
  return v == null ? '-' : `${Number(v).toFixed(0)}%`;
}

// Máy trạm gửi uptime theo giây. Hiện nguyên số giây thì không ai đọc được —
// điều người vận hành muốn biết là "máy này bật liên tục mấy ngày rồi".
function uptime(v: number | null | undefined) {
  if (!v) return '-';
  const d = Math.floor(v / 86400);
  const h = Math.floor((v % 86400) / 3600);
  const m = Math.floor((v % 3600) / 60);
  if (d > 0) return `${d}n ${h}g`;
  if (h > 0) return `${h}g ${m}p`;
  return `${m}p`;
}

function temp(v: number | null | undefined) {
  return v ? `${Number(v).toFixed(1)}°C` : '-';
}

const dialogVisible = ref(false);
const isEdit = ref(false);
const submitting = ref(false);
const editingId = ref<number | null>(null);
const formRef = ref<FormInstance>();

const groups = ref<any[]>([]);

const form = ref({
  machine_code: '',
  group_id: null as number | null,
  is_active: true
});
// Cấu hình máy do máy trạm tự gửi ở nhịp tim đầu tiên — chỉ để xem, không sửa
// tay: gõ vào cũng bị nhịp tim kế tiếp ghi đè.
const hw = ref<any>({});

const rules: FormRules = {
  machine_code: [
    {
      required: true,
      message: $t('vnetPages.machines.form.codeRequired'),
      trigger: 'blur'
    }
  ],
  group_id: [
    {
      required: true,
      message: $t('vnetPages.machines.form.groupRequired'),
      trigger: 'change'
    }
  ]
};

function statusType(status: string): any {
  const map: Record<string, string> = {
    offline: 'danger',
    available: 'success',
    in_use: 'warning'
  };
  return map[status] || 'info';
}

function statusLabel(status: string) {
  const map: Record<string, string> = {
    offline: $t('vnetPages.machines.statusLabels.offline'),
    available: $t('vnetPages.machines.statusLabels.available'),
    in_use: $t('vnetPages.machines.statusLabels.inUse')
  };
  return map[status] || status;
}

function formatDate(date: string | null | undefined) {
  if (!date) return '-';
  return dayjs(date).format('DD/MM/YYYY HH:mm');
}

async function fetchGroups() {
  try {
    const res: any = await client.get('/machine-groups', {
      params: { page_size: 200 }
    });
    groups.value = Array.isArray(res) ? res : res?.items || [];
  } catch {
    groups.value = [];
  }
}

const { columns, columnChecks, data, getData, loading, mobilePagination, onSortChange } = useUIPaginatedTable({
  // Danh sách máy không kèm phiên, nên lấy song song các phiên đang chạy rồi
  // ghép theo machine_id: máy đang dùng thì nhân viên thấy ngay ai ngồi, đã
  // chơi bao lâu và còn bao lâu. Đơn chưa thu tiền cũng ghép như vậy.
  api: async ({ page, pageSize, sort, order }) => {
    const [res, active, donMo]: any[] = await Promise.all([
      client.get('/machines', {
        params: {
          page,
          page_size: pageSize,
          sort,
          order,
          search: search.value || undefined,
          warning: onlyWarnings.value ? 1 : undefined
        }
      }),
      client.get('/sessions/active').catch(() => []),
      fetchOpenOrders()
    ]);
    const phien = new Map((Array.isArray(active) ? active : []).map((p: any) => [p.machine_id, p]));
    for (const m of res?.items || []) {
      m.session = phien.get(m.id);
      m.open_orders = donMo.get(m.id);
    }
    return res;
  },
  transform: vnetTransform,
  columns: () => [
    // Tích nhiều máy cho lệnh hàng loạt và gán nhóm. reserve-selection giữ ô đã
    // tích khi bảng tải lại theo thời gian thực hay sang trang khác (khoá theo id).
    ...(hasAuth('machines.remote') || hasAuth('machines.update')
      ? [{ prop: 'selection', type: 'selection', width: 48, reserveSelection: true }]
      : []),
    {
      prop: 'machine_code',
      label: $t('vnetPages.machines.code'),
      width: 130,
      sortable: 'custom'
    },
    {
      prop: 'group',
      label: $t('vnetPages.machines.group'),
      width: 150,
      // API danh sách máy trả `group_id` chứ KHÔNG kèm object `group`, nên công
      // thức cũ (`row.group?.name`) rỗng với mọi máy — cột này chưa bao giờ hiện
      // tên nhóm. Tra tên từ danh sách nhóm mà trang đã nạp sẵn.
      //
      // Máy không có nhóm thì không tra ra giá nào: phiên mở trên nó tính 0₫/giờ,
      // nên đánh dấu hẳn bằng nhãn vàng thay vì một dấu gạch ngang.
      formatter: (row: any) => {
        const g = groups.value.find((x: any) => x.id === row.group_id);
        if (g) return g.name;
        return h(ElTag, { type: 'warning', size: 'small' }, () => $t('vnetPages.machines.noGroupTag'));
      }
    },
    {
      prop: 'ip_address',
      label: $t('vnetPages.machines.ip'),
      width: 130,
      sortable: 'custom',
      formatter: (row: any) => row.ip_address || '—'
    },
    {
      prop: 'status',
      label: $t('vnetPages.common.status'),
      width: 170,
      sortable: 'custom',
      // Máy tạm ngừng vẫn nằm trong danh sách (List không lọc is_active) nên
      // phải nhìn ra được, nếu không nhân viên tưởng máy hỏng. Máy còn đơn chưa
      // thu tiền có thêm nhãn đỏ ngay dưới, cùng màu nền dòng.
      formatter: (row: any) =>
        h('div', { class: 'machine-status' }, [
          row.is_active === false
            ? h(ElTag, { type: 'info', size: 'small' }, () => $t('vnetPages.machines.suspended'))
            : h(ElTag, { type: statusType(row.status), size: 'small' }, () => statusLabel(row.status)),
          h(MachineOpenOrdersTag, { orders: row.open_orders })
        ])
    },
    {
      prop: 'note',
      label: $t('vnetPages.machines.noteCol'),
      minWidth: 200,
      sortable: 'custom',
      // Đặt ngay sau trạng thái để thấy mà không phải cuộn ngang. Nhấn để sửa tại
      // chỗ; onSaved cập nhật dòng ngay, không đợi tải lại bảng.
      formatter: (row: any) =>
        h(MachineNoteCell, {
          machineId: row.id,
          note: row.note,
          // Lưu ghi chú là PUT /machines/:id — cần quyền sửa máy.
          readonly: !hasAuth('machines.update'),
          onSaved: (note: string) => {
            row.note = note;
          }
        })
    },
    {
      prop: 'warnings',
      label: $t('vnetPages.machines.warnings'),
      minWidth: 190,
      // Hai dấu hiệu máy trạm tự báo. Tài khoản quản trị là ĐỎ: người ngồi máy
      // gỡ được mọi lớp bảo vệ. Card mạng lạ là VÀNG: chỉ để chủ quán biết.
      formatter: (row: any) => {
        const tags = [];
        if (row.user_is_admin) {
          tags.push(
            h(ElTooltip, { content: $t('vnetPages.machines.warnAdminHint'), placement: 'top' }, () =>
              h(ElTag, { type: 'danger', size: 'small' }, () => $t('vnetPages.machines.warnAdmin'))
            )
          );
        }
        if (row.extra_network) {
          tags.push(
            h(ElTooltip, { content: row.extra_network, placement: 'top' }, () =>
              h(ElTag, { type: 'warning', size: 'small' }, () => $t('vnetPages.machines.warnNetwork'))
            )
          );
        }
        return tags.length ? h('div', { style: 'display:flex;gap:4px;flex-wrap:wrap' }, tags) : '—';
      }
    },
    {
      prop: 'session',
      label: $t('vnetPages.machines.sessionCol'),
      minWidth: 190,
      formatter: (row: any) => {
        const p = row.session;
        if (!p) return '—';
        return h('div', { style: 'line-height:1.4' }, [
          h('div', { style: 'font-weight:600' }, p.member_name || '—'),
          h(
            'div',
            { style: 'font-size:12px;color:var(--el-text-color-secondary)' },
            `${$t('vnetPages.machines.played')} ${formatPlayed(p.started_at, null, now.value)} · ${$t('vnetPages.machines.left')} ${formatRemainingHMS(p.affordable_until, now.value)}`
          )
        ]);
      }
    },
    {
      prop: 'last_heartbeat',
      label: $t('vnetPages.machines.lastHeartbeat'),
      width: 160,
      sortable: 'custom',
      formatter: (row: any) => formatDate(row.last_heartbeat)
    }
  ]
});

function searchData() {
  getData();
}

// --- Lệnh và gán nhóm cho nhiều máy -------------------------------------------
const tableRef = ref<any>(null);
const selectedRows = ref<any[]>([]);
const selectedMachines = computed(() =>
  selectedRows.value.map((r: any) => ({ id: r.id, machine_code: r.machine_code, status: r.status }))
);

function clearSelection() {
  tableRef.value?.clearSelection();
  selectedRows.value = [];
}

// --- Điện thoại: thẻ thay cho bảng --------------------------------------------
// Bảng 9 cột rộng ~1600px, nút điều khiển nằm tận cuối. Ô trên thẻ vẽ bằng đúng
// formatter của cột bảng, nên sửa cột là thẻ theo. Cột bị tắt ở "Cài đặt cột" thì
// thẻ cũng không hiện ô đó.
const appStore = useAppStore();
const [DefineActions, ReuseActions] = createReusableTemplate<{ row: any }>();
const formatters = computed(() => new Map<string, any>(columns.value.map((c: any) => [c.prop, c.formatter])));
const CellNode = (props: { node: VNodeChild }) => props.node;

function cell(prop: string, row: any) {
  return formatters.value.get(prop)?.(row);
}

function isSelected(row: any) {
  return selectedRows.value.some((r: any) => r.id === row.id);
}

function toggleSelected(row: any, on: boolean) {
  selectedRows.value = on ? [...selectedRows.value, row] : selectedRows.value.filter((r: any) => r.id !== row.id);
}

// Bảng chỉ giữ một trang, nên "mọi máy đang bật" phải tải đủ danh sách lúc bấm.
async function loadOnlineMachines() {
  const all = await fetchAllMachines();
  return (all?.items || [])
    .filter((m: any) => m.status && m.status !== 'offline')
    .map((m: any) => ({ id: m.id, machine_code: m.machine_code, status: m.status }));
}

// Máy mới cài chưa có nhóm thì khách không đăng nhập được và phiên tính 0₫/giờ;
// quán vài chục máy mà mở Sửa từng máy để chọn nhóm thì rất lâu. Mỗi máy đi qua
// PUT /machines/:id như hộp Sửa, chỉ gửi group_id.
const groupVisible = ref(false);
const groupSaving = ref(false);
const groupTarget = ref<string | null>(null);

function openBatchGroup() {
  groupTarget.value = null;
  groupVisible.value = true;
}

async function submitBatchGroup() {
  if (!groupTarget.value) return;
  const list = selectedMachines.value;
  groupSaving.value = true;
  const kq = await Promise.allSettled(list.map(m => client.put(`/machines/${m.id}`, { group_id: groupTarget.value })));
  groupSaving.value = false;
  const loi = kq
    .map((r, i) => (r.status === 'rejected' ? `${list[i].machine_code}: ${(r.reason as any)?.message || ''}` : ''))
    .filter(Boolean);
  const tom = $t('vnetPages.machines.bulk.groupDone', { ok: list.length - loi.length, total: list.length });
  if (loi.length) {
    ElMessageBox.alert(loi.join('\n'), tom, { type: 'warning', customStyle: { whiteSpace: 'pre-line' } });
  } else {
    ElNotification({ type: 'success', title: $t('vnetPages.common.success'), message: tom });
  }
  groupVisible.value = false;
  clearSelection();
  getData();
}

// --- Tạo máy hàng loạt ------------------------------------------------------
// Quán 50 máy mà tạo lẻ là 50 lần gõ tay, và mã máy phải khớp TỪNG KÝ TỰ với mã
// ghi trong cấu hình máy trạm — lệch một ký tự thì máy đó vĩnh viễn hiện ngoại
// tuyến, mà triệu chứng lại xuất hiện muộn.
//
// Máy chủ tạo cả lô trong một giao dịch: vướng một mã thì không tạo máy nào. Ở
// đây gọi trước bằng dry_run để báo trước tạo được hay không, thay vì để người
// dùng bấm rồi mới biết.

const batchVisible = ref(false);
const batchSubmitting = ref(false);
const batchChecking = ref(false);
const batchForm = ref({
  prefix: 'PC-',
  from: 1,
  to: 20,
  digits: 2,
  group_id: null as string | null
});
const batchResult = ref<any>(null);
let batchTimer: ReturnType<typeof setTimeout> | null = null;

function openBatch() {
  batchResult.value = null;
  batchVisible.value = true;
  checkBatchSoon();
}

/** Mã sẽ sinh ra, tính ở client để xem trước mà không cần hỏi máy chủ. */
function batchCodes(): string[] {
  const { prefix, from, to, digits } = batchForm.value;
  if (!prefix?.trim() || to < from) return [];
  const out: string[] = [];
  for (let n = from; n <= to && out.length <= 500; n += 1) {
    out.push(`${prefix.trim()}${String(n).padStart(digits || 0, '0')}`);
  }
  return out;
}

function checkBatchSoon() {
  batchResult.value = null;
  if (batchTimer) clearTimeout(batchTimer);
  batchTimer = setTimeout(checkBatch, 400);
}

async function checkBatch() {
  if (!batchCodes().length) return;
  batchChecking.value = true;
  try {
    batchResult.value = await client.post('/machines/batch', { ...batchForm.value, dry_run: true });
  } catch (e: any) {
    // Lỗi khoảng số hoặc mã quá dài: máy chủ nói rõ vì sao, hiện thẳng lên.
    batchResult.value = { error: e?.message || $t('vnetPages.machines.messages.loadError') };
  } finally {
    batchChecking.value = false;
  }
}

/** Lô này tạo được hay không — nguồn cho cả biểu ngữ lẫn trạng thái nút Tạo. */
function batchOK() {
  const r = batchResult.value;
  return Boolean(r) && !r.error && !r.conflicts?.length && !r.deleted?.length;
}

async function submitBatch() {
  batchSubmitting.value = true;
  try {
    const res: any = await client.post('/machines/batch', { ...batchForm.value, dry_run: false });
    ElMessage.success($t('vnetPages.machines.batch.created', { n: res?.created ?? 0 }));
    batchVisible.value = false;
    getData();
  } catch (e: any) {
    // Máy chủ trả 409 kèm danh sách mã vướng. Kiểm lại để biểu ngữ hiện đúng
    // hiện trạng — có thể người khác vừa tạo trùng trong lúc hộp thoại đang mở.
    ElMessage.error(e?.message || $t('vnetPages.machines.batch.failed'));
    checkBatch();
  } finally {
    batchSubmitting.value = false;
  }
}

function openCreate() {
  isEdit.value = false;
  editingId.value = null;
  form.value = {
    machine_code: '',
    group_id: null,
    is_active: true
  };
  hw.value = {};
  dialogVisible.value = true;
}

function openEdit(row: any) {
  isEdit.value = true;
  editingId.value = row.id;
  form.value = {
    machine_code: row.machine_code || '',
    group_id: row.group?.id ?? row.group_id ?? null,
    // Máy cũ tạo trước khi có cột này thì backend trả true; !== false để một
    // giá trị thiếu không vô tình hiện thành "đang tạm ngừng".
    is_active: row.is_active !== false
  };
  hw.value = row;
  dialogVisible.value = true;
}

async function handleSubmit() {
  const valid = await formRef.value?.validate().catch(() => false);
  if (!valid) return;
  submitting.value = true;
  // Chỉ gửi mã, nhóm, trạng thái: cấu hình máy do máy trạm báo, máy chủ giữ
  // nguyên trường nào không được gửi.
  const payload = { ...form.value };
  try {
    if (isEdit.value && editingId.value) {
      await client.put(`/machines/${editingId.value}`, payload);
      ElNotification({
        type: 'success',
        title: $t('vnetPages.common.success'),
        message: $t('vnetPages.machines.messages.editSuccess')
      });
    } else {
      const created: any = await client.post('/machines', payload);
      ElNotification({
        type: 'success',
        title: $t('vnetPages.common.success'),
        message: $t('vnetPages.machines.messages.addSuccess')
      });
    }
    dialogVisible.value = false;
    getData();
  } catch (e: any) {
    ElMessage.error(e?.message || $t('vnetPages.machines.messages.saveError'));
  } finally {
    submitting.value = false;
  }
}

async function handleDelete(row: any) {
  try {
    await ElMessageBox.confirm(
      $t('vnetPages.machines.messages.deleteConfirm', {
        code: row.machine_code
      }),
      $t('vnetPages.common.confirm'),
      { type: 'warning' }
    );
    await client.delete(`/machines/${row.id}`);
    ElMessage.success($t('vnetPages.machines.messages.deleteSuccess'));
    getData();
  } catch (e: any) {
    if (e !== 'cancel') {
      ElMessage.error(e?.message || $t('vnetPages.machines.messages.deleteError'));
    }
  }
}

// Bảng ghép máy với phiên đang chạy, nên đổi theo cả hai: máy thêm/sửa/xoá,
// nhịp tim đổi trạng thái hay cảnh báo ("machines", machine:status), và mở/trả
// máy, trừ tiền mỗi phút làm đổi cột Phiên ("sessions"). Thiếu phiên thì tắt
// máy từ xa xong bảng vẫn hiện "Đang sử dụng" và nhân viên tưởng lệnh hỏng.
// Hội viên đổi tên thì cột Phiên đổi theo ("members"). Khách gọi món, quầy
// duyệt hay thu tiền thì màu máy đổi theo ("orders").
const { schedule: reloadSoon } = useRealtimeRefresh(['machines', 'sessions', 'members', 'orders'], getData, {
  events: ['machine:status', 'session:started', 'session:ended']
});
// Cột Nhóm tra tên trong danh sách nhóm đã nạp, ô chọn nhóm cũng vậy.
useRealtimeRefresh(['machine-groups'], fetchGroups);

// Máy trạm vừa báo một dấu hiệu mới: card mạng lạ, hoặc thay đổi phần cứng (kind =
// hardware_change, xem trang Phần cứng). Hiện thông báo không tự tắt: chủ quán có thể
// không ngồi trước màn hình lúc nó xảy ra.
function onMachineAlert(alert: any) {
  const what =
    alert?.kind === 'hardware_change' ? $t('vnetPages.machines.warnHardware') : $t('vnetPages.machines.warnNetwork');
  ElNotification({
    title: $t('vnetPages.machines.alertTitle', { code: alert?.machine_code || '' }),
    message: `${what}: ${alert?.detail || ''}`,
    type: 'warning',
    duration: 0
  });
  reloadSoon();
}

onMounted(() => {
  // fetchGroups vốn được định nghĩa nhưng không ai gọi, nên ô chọn nhóm luôn
  // rỗng và KHÔNG tạo được máy nào từ giao diện — nhóm là trường bắt buộc.
  fetchGroups();
  tick = setInterval(() => {
    now.value = Date.now();
  }, 1000);
  wsStore.on('machine:alert', onMachineAlert);
});

onBeforeUnmount(() => {
  if (tick) clearInterval(tick);
  wsStore.off('machine:alert', onMachineAlert);
});
</script>

<template>
  <div class="page-fill">
    <DefineActions v-slot="{ row }">
      <div class="machine-actions">
        <MachineRemoteActions
          :machine="row as any"
          :member-id="(row as any).session?.member_id"
          :extra-items="pageItems"
          @command="(cmd: string) => onPageCommand(cmd, row)"
        />
        <ElButton v-if="hasAuth('machines.update')" size="small" @click="openEdit(row)">
          {{ $t('vnetPages.common.edit') }}
        </ElButton>
        <ElButton v-if="hasAuth('machines.delete')" size="small" type="danger" @click="handleDelete(row)">
          {{ $t('vnetPages.common.delete') }}
        </ElButton>
      </div>
    </DefineActions>

    <ElCard class="fill-card">
      <div class="dt-toolbar flex flex-wrap items-center justify-between gap-8px" style="margin-bottom: 16px">
        <div class="flex flex-wrap items-center gap-8px">
          <ElInput
            v-model="search"
            :placeholder="$t('vnetPages.machines.searchPlaceholder')"
            clearable
            style="width: 300px"
            @keyup.enter="searchData"
          />
          <ElButton type="primary" @click="searchData">{{ $t('vnetPages.common.search') }}</ElButton>
          <ElCheckbox v-model="onlyWarnings" style="margin-left: 8px" @change="searchData">
            {{ $t('vnetPages.machines.onlyWarnings') }}
          </ElCheckbox>
          <MachineBatchActions
            :selected="selectedMachines"
            :online="loadOnlineMachines"
            wake
            @clear="clearSelection"
            @done="clearSelection"
          >
            <ElButton v-if="hasAuth('machines.update')" size="small" @click="openBatchGroup">
              {{ $t('vnetPages.machines.bulk.setGroup') }}
            </ElButton>
          </MachineBatchActions>
        </div>
        <div style="display: flex; flex-wrap: wrap; gap: 8px; align-items: center">
          <ElButton v-if="hasAuth('machines.create')" class="dt-last" @click="openBatch">
            {{ $t('vnetPages.machines.batch.open') }}
          </ElButton>
          <TableHeaderOperation
            v-model:columns="columnChecks"
            :loading="loading"
            :show-add="hasAuth('machines.create')"
            :show-delete="false"
            @add="openCreate"
            @refresh="getData"
          />
        </div>
      </div>

      <!-- row-key: bảng tự tải lại theo thời gian thực; khoá theo vị trí thì hộp thoại
           điều khiển từ xa đang mở của một dòng nhảy sang máy khác khi thứ tự đổi. -->
      <ElTable
        v-if="!appStore.isMobile"
        ref="tableRef"
        v-loading="loading"
        :data="data"
        row-key="id"
        :row-class-name="({ row }: any) => (row.open_orders ? OPEN_ORDERS_ROW_CLASS : '')"
        border
        stripe
        class="fill-table"
        height="100%"
        style="width: 100%"
        @sort-change="onSortChange"
        @selection-change="(rows: any[]) => (selectedRows = rows)"
      >
        <ElTableColumn v-for="col in columns" :key="col.prop" v-bind="col" />
        <!--
          Một cột thao tác: Khác (phần cứng + điều khiển máy), Sửa, Xoá. Nút nào
          thiếu quyền của API tương ứng thì không hiện.
        -->
        <ElTableColumn :label="$t('vnetPages.common.action')" width="220" fixed="right">
          <template #default="{ row }">
            <ReuseActions :row="row" />
          </template>
        </ElTableColumn>
      </ElTable>
      <div v-else v-loading="loading" class="mobile-list">
        <ElEmpty v-if="!data.length" :image-size="60" />
        <div
          v-for="row in data"
          :key="row.id"
          class="mobile-item"
          :class="{ 'mobile-item--alert': (row as any).open_orders }"
        >
          <div class="mobile-item__head">
            <span class="flex items-center gap-8px">
              <ElCheckbox
                v-if="hasAuth('machines.remote') || hasAuth('machines.update')"
                :model-value="isSelected(row)"
                @change="(v: any) => toggleSelected(row, Boolean(v))"
              />
              <strong>{{ row.machine_code }}</strong>
            </span>
            <CellNode :node="cell('status', row)" />
          </div>
          <div class="mobile-item__meta">
            <CellNode :node="cell('group', row)" />
            <span v-if="row.ip_address">{{ row.ip_address }}</span>
          </div>
          <CellNode v-if="(row as any).session" :node="cell('session', row)" />
          <CellNode v-if="(row as any).user_is_admin || (row as any).extra_network" :node="cell('warnings', row)" />
          <CellNode :node="cell('note', row)" />
          <ReuseActions :row="row" />
        </div>
      </div>

      <div class="mt-16px flex justify-center">
        <ElPagination
          v-if="mobilePagination.total"
          layout="total, sizes, prev, pager, next"
          v-bind="mobilePagination"
          @current-change="mobilePagination['current-change']"
          @size-change="mobilePagination['size-change']"
        />
      </div>
    </ElCard>

    <!--
      880px chứ không phải 760: bảy cột cố định cộng lại rộng 790px, nên ở 760
      cột cuối bị cắt mất khỏi mép phải mà không có gì báo.
    -->
    <ElDialog
      v-model="hwVisible"
      :title="$t('vnetPages.machines.hardwareTitle', { code: hwMachine?.machine_code })"
      width="880px"
    >
      <ElAlert type="info" :closable="false" show-icon style="margin-bottom: 12px">
        {{ $t('vnetPages.machines.hardwareHint') }}
      </ElAlert>
      <ElTable v-loading="hwLoading" :data="hwRows" border stripe size="small" style="width: 100%" max-height="420">
        <ElTableColumn prop="created_at" :label="$t('vnetPages.machines.recordedAt')" width="160" sortable>
          <template #default="{ row }">
            {{ row.created_at ? dayjs(row.created_at).format('DD/MM/YYYY HH:mm') : '-' }}
          </template>
        </ElTableColumn>
        <ElTableColumn prop="cpu_temp" :label="$t('vnetPages.machines.cpuTemp')" width="110" align="right" sortable>
          <template #default="{ row }">{{ temp(row.cpu_temp) }}</template>
        </ElTableColumn>
        <ElTableColumn prop="gpu_temp" :label="$t('vnetPages.machines.gpuTemp')" width="110" align="right" sortable>
          <template #default="{ row }">{{ temp(row.gpu_temp) }}</template>
        </ElTableColumn>
        <ElTableColumn prop="cpu_usage" :label="$t('vnetPages.machines.cpuUsage')" width="100" align="right" sortable>
          <template #default="{ row }">{{ pct(row.cpu_usage) }}</template>
        </ElTableColumn>
        <ElTableColumn prop="ram_usage" :label="$t('vnetPages.machines.ramUsage')" width="100" align="right" sortable>
          <template #default="{ row }">{{ pct(row.ram_usage) }}</template>
        </ElTableColumn>
        <ElTableColumn prop="disk_usage" :label="$t('vnetPages.machines.diskUsage')" width="100" align="right" sortable>
          <template #default="{ row }">{{ pct(row.disk_usage) }}</template>
        </ElTableColumn>
        <ElTableColumn prop="uptime" :label="$t('vnetPages.machines.uptime')" width="110" align="right" sortable>
          <template #default="{ row }">{{ uptime(row.uptime) }}</template>
        </ElTableColumn>
        <template #empty>
          <span style="color: #909399">{{ $t('vnetPages.machines.noHardware') }}</span>
        </template>
      </ElTable>
      <template #footer>
        <ElButton @click="hwVisible = false">{{ $t('common.close') }}</ElButton>
      </template>
    </ElDialog>

    <ElDialog
      v-model="dialogVisible"
      :title="isEdit ? $t('vnetPages.machines.edit') : $t('vnetPages.machines.add')"
      width="600px"
    >
      <ElForm ref="formRef" :model="form" :rules="rules" :label-width="120">
        <!-- Mã máy là khoá máy trạm dùng khi gửi heartbeat: đổi ở đây thì máy trạm
             vẫn gửi mã cũ và server tự tạo một máy mới. Chỉ đặt lúc thêm máy. -->
        <ElFormItem :label="$t('vnetPages.machines.code')" prop="machine_code">
          <ElInput v-model="form.machine_code" :disabled="isEdit" />
        </ElFormItem>
        <ElFormItem :label="$t('vnetPages.machines.group')" prop="group_id">
          <ElSelect v-model="form.group_id" style="width: 100%" filterable>
            <ElOption v-for="g in groups" :key="g.id" :label="g.name" :value="g.id" />
          </ElSelect>
        </ElFormItem>
        <ElFormItem v-if="isEdit" :label="$t('vnetPages.machines.active')">
          <div>
            <ElSwitch v-model="form.is_active" />
            <div class="text-12px" style="color: var(--el-text-color-secondary); line-height: 1.4">
              {{ $t('vnetPages.machines.activeHint') }}
            </div>
          </div>
        </ElFormItem>
        <ElAlert v-if="!isEdit" type="info" :closable="false" show-icon :title="$t('vnetPages.machines.specsAuto')" />
        <!-- Máy trạm tự báo ở nhịp tim đầu tiên; chỉ xem, không sửa tay. -->
        <template v-if="isEdit">
          <ElFormItem :label="$t('vnetPages.machines.cpu')">{{ hw.cpu_name || '—' }}</ElFormItem>
          <ElFormItem :label="$t('vnetPages.machines.gpu')">{{ hw.gpu_name || '—' }}</ElFormItem>
          <ElFormItem :label="$t('vnetPages.machines.ram')">{{ hw.ram_gb || '—' }}</ElFormItem>
          <ElFormItem :label="$t('vnetPages.machines.disk')">{{ hw.storage_gb || '—' }}</ElFormItem>
          <ElFormItem :label="$t('vnetPages.machines.os')">{{ hw.os_info || '—' }}</ElFormItem>
          <ElFormItem :label="$t('vnetPages.machines.peripherals')">
            <div v-if="hw.peripherals?.length" style="display: flex; flex-wrap: wrap; gap: 4px">
              <ElTag v-for="p in hw.peripherals" :key="p" size="small" type="info">{{ p }}</ElTag>
            </div>
            <span v-else style="color: #909399">{{ $t('vnetPages.machines.noPeripherals') }}</span>
          </ElFormItem>
        </template>
      </ElForm>
      <template #footer>
        <ElButton @click="dialogVisible = false">{{ $t('vnetPages.common.cancel') }}</ElButton>
        <ElButton type="primary" :loading="submitting" @click="handleSubmit">
          {{ $t('vnetPages.common.save') }}
        </ElButton>
      </template>
    </ElDialog>

    <ElDialog v-model="batchVisible" :title="$t('vnetPages.machines.batch.title')" width="620px" top="6vh">
      <ElForm :model="batchForm" :label-width="130">
        <ElFormItem :label="$t('vnetPages.machines.batch.prefix')">
          <ElInput v-model="batchForm.prefix" placeholder="PC-" style="width: 180px" @input="checkBatchSoon" />
          <span class="text-12px" style="margin-left: 12px; color: var(--el-text-color-secondary)">
            {{ $t('vnetPages.machines.batch.prefixHint') }}
          </span>
        </ElFormItem>
        <ElFormItem :label="$t('vnetPages.machines.batch.range')">
          <ElInputNumber v-model="batchForm.from" :min="0" :max="99999" @change="checkBatchSoon" />
          <span style="margin: 0 8px">→</span>
          <ElInputNumber v-model="batchForm.to" :min="0" :max="99999" @change="checkBatchSoon" />
        </ElFormItem>
        <ElFormItem :label="$t('vnetPages.machines.batch.digits')">
          <ElInputNumber v-model="batchForm.digits" :min="0" :max="6" @change="checkBatchSoon" />
          <span class="text-12px" style="margin-left: 12px; color: var(--el-text-color-secondary)">
            {{ $t('vnetPages.machines.batch.digitsHint') }}
          </span>
        </ElFormItem>
        <ElFormItem :label="$t('vnetPages.machines.group')">
          <ElSelect v-model="batchForm.group_id" clearable filterable style="width: 100%">
            <ElOption v-for="g in groups" :key="g.id" :label="g.name" :value="g.id" />
          </ElSelect>
        </ElFormItem>
      </ElForm>
      <ElAlert type="info" :closable="false" show-icon :title="$t('vnetPages.machines.specsAuto')" style="margin-bottom: 12px" />

      <ElAlert v-if="batchChecking" type="info" :closable="false" :title="$t('vnetPages.machines.batch.checking')" />
      <ElAlert v-else-if="batchResult?.error" type="error" :closable="false" show-icon :title="batchResult.error" />
      <ElAlert
        v-else-if="batchResult && batchOK()"
        type="success"
        :closable="false"
        show-icon
        :title="$t('vnetPages.machines.batch.canCreate', { n: batchResult.codes?.length ?? 0 })"
        :description="`${batchCodes()[0]} … ${batchCodes()[batchCodes().length - 1]}`"
      />
      <ElAlert
        v-else-if="batchResult"
        type="error"
        :closable="false"
        show-icon
        :title="$t('vnetPages.machines.batch.cannotCreate')"
      >
        <div v-if="batchResult.conflicts?.length">
          {{ $t('vnetPages.machines.batch.conflicts', { n: batchResult.conflicts.length }) }}:
          {{ batchResult.conflicts.slice(0, 12).join(', ') }}
        </div>
        <div v-if="batchResult.deleted?.length" style="margin-top: 4px">
          {{ $t('vnetPages.machines.batch.deleted', { n: batchResult.deleted.length }) }}:
          {{ batchResult.deleted.slice(0, 12).join(', ') }}
        </div>
      </ElAlert>

      <template #footer>
        <ElButton @click="batchVisible = false">{{ $t('vnetPages.common.cancel') }}</ElButton>
        <ElButton type="primary" :loading="batchSubmitting" :disabled="!batchOK()" @click="submitBatch">
          {{ $t('vnetPages.machines.batch.submit') }}
        </ElButton>
      </template>
    </ElDialog>

    <ElDialog
      v-model="groupVisible"
      :title="$t('vnetPages.machines.bulk.setGroupTitle', { n: selectedMachines.length })"
      width="420px"
    >
      <div class="mb-12px text-13px">{{ selectedMachines.map(m => m.machine_code).join(', ') }}</div>
      <ElSelect v-model="groupTarget" filterable class="w-full" :placeholder="$t('vnetPages.machines.group')">
        <ElOption v-for="g in groups" :key="g.id" :label="g.name" :value="g.id" />
      </ElSelect>
      <template #footer>
        <ElButton @click="groupVisible = false">{{ $t('vnetPages.common.cancel') }}</ElButton>
        <ElButton type="primary" :loading="groupSaving" :disabled="!groupTarget" @click="submitBatchGroup">
          {{ $t('vnetPages.common.save') }}
        </ElButton>
      </template>
    </ElDialog>
  </div>
</template>

<style scoped>
.machine-status {
  display: flex;
  flex-wrap: wrap;
  gap: 4px;
}

/* Máy còn đơn khách đang gọi hoặc chưa thanh toán: cả dòng một màu khác. !important
   vì dòng sọc, dòng đang rê chuột và cột thao tác cố định đều tự tô nền cho ô. */
:deep(.el-table__row.machine-row--open-orders > td.el-table__cell) {
  background-color: var(--el-color-danger-light-8) !important;
}

.machine-actions {
  display: flex;
  align-items: center;
  flex-wrap: wrap;
  gap: 6px;
}

.machine-actions :deep(.el-button + .el-button) {
  margin-left: 0;
}
</style>
