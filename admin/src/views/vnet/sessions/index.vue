<script setup lang="ts">
import { computed, h, onBeforeUnmount, onMounted, ref } from 'vue';
import { ElMessage, ElMessageBox, ElNotification, ElTag } from 'element-plus';
import dayjs from 'dayjs';
import { useI18n } from 'vue-i18n';
import client from '@/api/client';
import { useUIPaginatedTable } from '@/hooks/common/table';
import { vnetTransform } from '@/hooks/common/vnet-table';
import { useRealtimeRefresh } from '@/hooks/common/realtime';
import { useAuth } from '@/hooks/business/auth';
import { formatPlayed, formatRemainingHMS } from '@/utils/remaining';
import TableHeaderOperation from '@/components/advanced/table-header-operation.vue';

const { t: $t } = useI18n();
const { hasAuth } = useAuth();

// Cột "Còn lại" phải nhúc nhích, nếu không nhân viên tưởng số bị treo.
const now = ref(Date.now());
let tick: ReturnType<typeof setInterval> | null = null;

// Trước đây trang chỉ thấy phiên đang chạy, nên lịch sử của một máy không tra
// được ở đâu. Trạng thái dùng 'all' chứ không để rỗng: ElSelect coi rỗng là
// chưa chọn và hiện chữ "Chọn" thay cho "Tất cả trạng thái".
const filterStatus = ref<'all' | 'active' | 'ended'>('all');
const filterMachine = ref('');
const filterMember = ref('');

function formatDate(date: string | null | undefined) {
  if (!date) return '-';
  return dayjs(date).format('DD/MM/YYYY HH:mm');
}

function formatMoney(v: number | null | undefined) {
  return `${new Intl.NumberFormat('vi-VN').format(v || 0)}₫`;
}

const sessionsTable = useUIPaginatedTable({
  api: ({ page, pageSize, sort, order }) =>
    client.get('/sessions', {
      params: {
        page,
        page_size: pageSize,
        sort,
        order,
        status: filterStatus.value === 'all' ? undefined : filterStatus.value,
        machine: filterMachine.value.trim() || undefined,
        member: filterMember.value.trim() || undefined
      }
    }),
  transform: vnetTransform,
  columns: () => [
    {
      prop: 'machine_code',
      label: $t('vnetPages.sessions.machineCode'),
      width: 120
    },
    {
      prop: 'member_name',
      label: $t('vnetPages.sessions.member'),
      minWidth: 160
    },
    {
      prop: 'started_at',
      label: $t('vnetPages.sessions.startTime'),
      width: 160,
      sortable: 'custom',
      formatter: (row: any) => formatDate(row.started_at)
    },
    {
      prop: 'ended_at',
      label: $t('vnetPages.sessions.endTime'),
      width: 160,
      sortable: 'custom',
      formatter: (row: any) => (row.ended_at ? formatDate(row.ended_at) : '—')
    },
    {
      prop: 'duration_minutes',
      label: $t('vnetPages.sessions.duration'),
      width: 100,
      sortable: 'custom',
      formatter: (row: any) => formatPlayed(row.started_at, row.ended_at, now.value)
    },
    {
      // Nhân viên cần biết máy nào SẮP hết tiền, không chỉ máy nào đã ngồi lâu.
      prop: 'affordable_until',
      label: $t('vnetPages.sessions.remaining'),
      width: 110,
      sortable: 'custom',
      formatter: (row: any) => (row.is_active ? formatRemainingHMS(row.affordable_until, now.value) : '—')
    },
    {
      // Phiên đã kết thúc có total_cost; phiên đang chạy thì là số đã trừ tới giờ.
      prop: 'total_cost',
      label: $t('vnetPages.sessions.cost'),
      width: 110,
      sortable: 'custom',
      formatter: (row: any) => formatMoney(row.total_cost ?? row.charged_amount)
    },
    {
      prop: 'is_active',
      className: 'dt-corner',
      label: $t('vnetPages.sessions.status'),
      width: 110,
      sortable: 'custom',
      formatter: (row: any) =>
        h(ElTag, { type: row.is_active ? 'warning' : 'info', size: 'small' }, () =>
          row.is_active ? $t('vnetPages.sessions.running') : $t('vnetPages.sessions.ended')
        )
    }
  ]
});
const { columns, columnChecks, data, getData, getDataByPage, loading, mobilePagination, onSortChange } = sessionsTable;

function searchData() {
  getDataByPage(1);
}

// --- Mở máy ------------------------------------------------------------------
// Thao tác cốt lõi nhất của tiệm net, trước đây không làm được từ trang quản trị.

const startVisible = ref(false);
const starting = ref(false);
const machines = ref<any[]>([]);
const members = ref<any[]>([]);
const combos = ref<any[]>([]);
const startForm = ref({
  machine_id: '',
  member_id: '',
  combo_purchase_id: '',
  duration: 60
});
const estimate = ref<any>(null);

async function loadPickers() {
  const [m, mem] = await Promise.all([
    (client.get('/machines', { params: { page_size: 100 } }) as Promise<any>).catch(() => null),
    (client.get('/members', { params: { page_size: 100 } }) as Promise<any>).catch(() => null)
  ]);
  const machineList: any[] = Array.isArray(m) ? m : m?.items || [];
  // Chỉ loại máy đang có người dùng. Máy chưa gửi tín hiệu vẫn hiện ra vì
  // backend cho phép mở — lọc theo "available" sẽ chặn cả máy chưa cài agent.
  machines.value = machineList.filter(x => x.status !== 'in_use');
  members.value = Array.isArray(mem) ? mem : mem?.items || [];
}

async function loadCombos(memberId: string) {
  combos.value = [];
  if (!memberId) return;
  const res: any = await client.get(`/members/${memberId}/combos`).catch(() => null);
  const list: any[] = Array.isArray(res) ? res : res?.items || [];
  // Gói đã kích hoạt và còn phút mới dùng để mở máy được.
  combos.value = list.filter(c => c.activated && (c.remaining_minutes ?? 0) > 0);
}

async function openStart() {
  startForm.value = {
    machine_id: '',
    member_id: '',
    combo_purchase_id: '',
    duration: 60
  };
  estimate.value = null;
  combos.value = [];
  await loadPickers();
  startVisible.value = true;
}

// Gói giới hạn nhóm máy chỉ chọn được khi máy đang chọn thuộc nhóm đó; máy chủ
// cũng chặn, đây chỉ để quầy khỏi bấm rồi mới thấy lỗi.
function goiDungDuocTrenMay(c: any) {
  const nhom: string[] = c.machine_group_ids || [];
  if (!nhom.length) return true;
  const m = machines.value.find(x => x.id === startForm.value.machine_id);
  return !m || nhom.includes(m.group_id);
}

function onMemberChange(id: string) {
  startForm.value.combo_purchase_id = '';
  loadCombos(id);
}

// Máy chưa gán nhóm thì không tra ra giá nào: phiên vẫn mở được nhưng tính 0₫/h.
// Quán thêm máy mà quên gán nhóm sẽ mất doanh thu im lặng, nên phải nói ra ngay
// trong hộp Mở máy chứ không đợi bấm "Ước tính".
const mayChuaCoGia = computed(() => {
  const m = machines.value.find(x => x.id === startForm.value.machine_id);
  return Boolean(m && !m.group_id);
});

async function calcEstimate() {
  const { machine_id, member_id, duration } = startForm.value;
  if (!machine_id || !duration) return;
  estimate.value = await client
    .get('/sessions/calculate-cost', {
      params: { machine_id, member_id, duration_minutes: duration }
    })
    .catch(() => null);
}

async function submitStart() {
  if (!startForm.value.machine_id || !startForm.value.member_id) {
    ElMessage.warning($t('vnetPages.sessions.selectMachine'));
    return;
  }
  starting.value = true;
  try {
    await client.post('/sessions/start', {
      machine_id: startForm.value.machine_id,
      member_id: startForm.value.member_id,
      combo_purchase_id: startForm.value.combo_purchase_id || undefined
    });
    ElNotification({
      type: 'success',
      title: $t('vnetPages.common.success'),
      message: $t('vnetPages.sessions.startSuccess')
    });
    startVisible.value = false;
    getData();
  } catch (e: any) {
    ElMessage.error(e.message || $t('vnetPages.common.error'));
  } finally {
    starting.value = false;
  }
}

// --- Đổi máy -----------------------------------------------------------------

const switchVisible = ref(false);
const switching = ref(false);
const switchingSession = ref<any>(null);
const switchTarget = ref('');

async function openSwitch(row: any) {
  switchingSession.value = row;
  switchTarget.value = '';
  await loadPickers();
  switchVisible.value = true;
}

async function submitSwitch() {
  if (!switchTarget.value) {
    ElMessage.warning($t('vnetPages.sessions.newMachine'));
    return;
  }
  switching.value = true;
  try {
    await client.post(`/sessions/${switchingSession.value.id}/switch-machine`, {
      new_machine_id: switchTarget.value
    });
    ElNotification({
      type: 'success',
      title: $t('vnetPages.common.success'),
      message: $t('vnetPages.sessions.switchSuccess')
    });
    switchVisible.value = false;
    getData();
  } catch (e: any) {
    ElMessage.error(e.message || $t('vnetPages.common.error'));
  } finally {
    switching.value = false;
  }
}

// --- Trả máy -----------------------------------------------------------------

async function handleEnd(row: any) {
  try {
    await ElMessageBox.confirm(
      $t('vnetPages.sessions.messages.endConfirm', {
        member: row.member_name,
        code: row.machine_code
      }),
      $t('vnetPages.common.confirm'),
      { type: 'warning' }
    );
  } catch {
    return;
  }

  try {
    const res: any = await client.post(`/sessions/${row.id}/end`);
    // Trả máy luôn thành công kể cả khi hội viên không đủ tiền; phần thiếu
    // được ghi nợ nên nhân viên cần thấy con số đó ngay.
    const unpaid = res?.amount_unpaid || 0;
    ElNotification({
      type: unpaid > 0 ? 'warning' : 'success',
      title: $t('vnetPages.common.success'),
      message:
        unpaid > 0
          ? `${$t('vnetPages.sessions.messages.endSuccess')} — ${$t('vnetPages.members.debt')}: ${formatMoney(unpaid)}`
          : $t('vnetPages.sessions.messages.endSuccess')
    });
    getData();
  } catch (e: any) {
    ElMessage.error(e.message || $t('vnetPages.common.error'));
  }
}
// --- Xoá phiên --------------------------------------------------------------
// Chỉ phiên đã kết thúc; máy chủ cũng chặn phiên đang chạy.

async function handleDelete(row: any) {
  try {
    await ElMessageBox.confirm(
      $t('vnetPages.sessions.messages.deleteConfirm', {
        member: row.member_name || '—',
        code: row.machine_code
      }),
      $t('vnetPages.common.confirm'),
      { type: 'warning' }
    );
  } catch {
    return;
  }

  try {
    await client.delete(`/sessions/${row.id}`);
    ElMessage.success($t('vnetPages.sessions.messages.deleteSuccess'));
    getData();
  } catch (e: any) {
    ElMessage.error(e.message || $t('vnetPages.common.error'));
  }
}

// Nhịp setInterval bên dưới chỉ đếm lại số phút đã chơi trên các dòng SẴN CÓ —
// nó không gọi lại danh sách. Máy mở hay trả ở quầy bên cạnh, ở máy trạm, do
// tác vụ nền (hết tiền, giới nghiêm, máy mất tín hiệu, tắt máy từ xa) hay số đã
// trừ mỗi phút thì "sessions" báo; hội viên đổi tên thì "members".
useRealtimeRefresh(['sessions', 'members'], getData, {
  events: ['session:started', 'session:ended']
});

onMounted(() => {
  tick = setInterval(() => {
    now.value = Date.now();
  }, 1000);
});

onBeforeUnmount(() => {
  if (tick) clearInterval(tick);
});
</script>

<template>
  <div class="page-fill">
    <ElCard class="fill-card">
      <template #header>
        <div class="flex items-center justify-between">
          <div class="flex flex-wrap items-center gap-8px">
            <ElSelect v-model="filterStatus" style="width: 170px" @change="searchData">
              <ElOption :label="$t('vnetPages.sessions.allStatus')" value="all" />
              <ElOption :label="$t('vnetPages.sessions.running')" value="active" />
              <ElOption :label="$t('vnetPages.sessions.ended')" value="ended" />
            </ElSelect>
            <ElInput
              v-model="filterMachine"
              :placeholder="$t('vnetPages.sessions.filterMachine')"
              clearable
              style="width: 160px"
              @keyup.enter="searchData"
              @clear="searchData"
            />
            <ElInput
              v-model="filterMember"
              :placeholder="$t('vnetPages.sessions.filterMember')"
              clearable
              style="width: 200px"
              @keyup.enter="searchData"
              @clear="searchData"
            />
            <ElButton type="primary" @click="searchData">{{ $t('vnetPages.common.search') }}</ElButton>
          </div>
          <div style="display: flex; gap: 8px; align-items: center">
            <ElButton v-if="hasAuth('sessions.start')" type="primary" @click="openStart">
              {{ $t('vnetPages.sessions.start') }}
            </ElButton>
            <TableHeaderOperation
              v-model:columns="columnChecks"
              :loading="loading"
              :show-add="false"
              :show-delete="false"
              @refresh="getData"
            />
          </div>
        </div>
      </template>

      <ElTable
        v-loading="loading"
        :data="data"
        row-key="id"
        border
        stripe
        class="fill-table"
        height="100%"
        style="width: 100%"
        @sort-change="onSortChange"
      >
        <ElTableColumn v-for="col in columns" :key="col.prop" v-bind="col" />
        <ElTableColumn :label="$t('vnetPages.common.action')" width="200" fixed="right">
          <template #default="{ row }">
            <template v-if="row.is_active">
              <ElButton v-if="hasAuth('sessions.switch')" size="small" @click="openSwitch(row)">
                {{ $t('vnetPages.sessions.switchMachine') }}
              </ElButton>
              <ElButton v-if="hasAuth('sessions.end')" size="small" type="danger" @click="handleEnd(row)">
                {{ $t('vnetPages.sessions.end') }}
              </ElButton>
            </template>
            <ElButton
              v-else-if="hasAuth('sessions.delete')"
              size="small"
              type="danger"
              plain
              @click="handleDelete(row)"
            >
              {{ $t('vnetPages.common.delete') }}
            </ElButton>
          </template>
        </ElTableColumn>
      </ElTable>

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

    <ElDialog v-model="startVisible" :title="$t('vnetPages.sessions.start')" width="480px">
      <ElForm label-width="150px">
        <ElFormItem :label="$t('vnetPages.sessions.selectMachine')">
          <ElSelect v-model="startForm.machine_id" filterable style="width: 100%" @change="calcEstimate">
            <ElOption
              v-for="m in machines"
              :key="m.id"
              :label="m.status === 'offline' ? `${m.machine_code} (offline)` : m.machine_code"
              :value="m.id"
            />
          </ElSelect>
          <div v-if="mayChuaCoGia" style="color: #e6a23c; font-size: 12px; line-height: 1.5; margin-top: 4px">
            {{ $t('vnetPages.sessions.noPricingWarning') }}
          </div>
        </ElFormItem>
        <ElFormItem :label="$t('vnetPages.sessions.selectMember')">
          <ElSelect v-model="startForm.member_id" filterable style="width: 100%" @change="onMemberChange">
            <ElOption
              v-for="m in members"
              :key="m.id"
              :label="`${m.full_name || m.username} — ${formatMoney(m.balance)}`"
              :value="m.id"
            />
          </ElSelect>
        </ElFormItem>
        <ElFormItem :label="$t('vnetPages.sessions.selectCombo')">
          <ElSelect
            v-model="startForm.combo_purchase_id"
            clearable
            :placeholder="$t('vnetPages.sessions.noCombo')"
            style="width: 100%"
          >
            <ElOption
              v-for="c in combos"
              :key="c.id"
              :label="`${c.combo_name} — ${c.remaining_minutes}p`"
              :value="c.id"
              :disabled="!goiDungDuocTrenMay(c)"
            />
          </ElSelect>
        </ElFormItem>
        <ElFormItem :label="$t('vnetPages.sessions.durationMinutes')">
          <div style="display: flex; gap: 8px; width: 100%">
            <ElInputNumber v-model="startForm.duration" :min="1" :max="1440" style="flex: 1" />
            <ElButton @click="calcEstimate">{{ $t('vnetPages.sessions.estimate') }}</ElButton>
          </div>
        </ElFormItem>
        <ElFormItem v-if="estimate" :label="$t('vnetPages.sessions.costPreview')">
          <div>
            <div v-if="estimate.no_pricing" style="color: #e6a23c">
              {{ $t('vnetPages.sessions.noPricingWarning') }}
            </div>
            <div>
              {{ formatMoney(estimate.price_per_hour) }}/h ·
              {{ estimate.machine_group_name }}
            </div>
            <div v-if="estimate.discount_amount > 0" style="color: #67c23a">
              -{{ estimate.discount_percent }}% = -{{ formatMoney(estimate.discount_amount) }}
            </div>
            <strong>{{ formatMoney(estimate.final_cost) }}</strong>
          </div>
        </ElFormItem>
      </ElForm>
      <template #footer>
        <ElButton @click="startVisible = false">{{ $t('vnetPages.common.cancel') }}</ElButton>
        <ElButton type="primary" :loading="starting" @click="submitStart">
          {{ $t('vnetPages.sessions.start') }}
        </ElButton>
      </template>
    </ElDialog>

    <ElDialog v-model="switchVisible" :title="$t('vnetPages.sessions.switchMachine')" width="420px">
      <ElForm label-width="130px">
        <ElFormItem :label="$t('vnetPages.sessions.machineCode')">
          <strong>{{ switchingSession?.machine_code }}</strong>
        </ElFormItem>
        <ElFormItem :label="$t('vnetPages.sessions.newMachine')">
          <ElSelect v-model="switchTarget" filterable style="width: 100%">
            <ElOption v-for="m in machines" :key="m.id" :label="m.machine_code" :value="m.id" />
          </ElSelect>
        </ElFormItem>
      </ElForm>
      <template #footer>
        <ElButton @click="switchVisible = false">{{ $t('vnetPages.common.cancel') }}</ElButton>
        <ElButton type="primary" :loading="switching" @click="submitSwitch">
          {{ $t('vnetPages.sessions.switchMachine') }}
        </ElButton>
      </template>
    </ElDialog>
  </div>
</template>
