<script setup lang="ts">
// Tab Đang thuê: ai đang giữ món nào, ở máy nào, từ mấy giờ. Khách đã rời máy thì dòng tô đỏ và đứng đầu.
import { computed, onBeforeUnmount, onMounted, ref } from 'vue';
import { createReusableTemplate } from '@vueuse/core';
import { ElMessage, ElMessageBox } from 'element-plus';
import { useI18n } from 'vue-i18n';
import client from '@/api/client';
import { useAppStore } from '@/store/modules/app';
import { useAuth } from '@/hooks/business/auth';
import { useRealtimeRefresh } from '@/hooks/common/realtime';
import { formatPrice } from '@/utils/money';
import GearHandoverDialog from './gear-handover-dialog.vue';
import GearPayDialog from './gear-pay-dialog.vue';
import GearReturnDialog from './gear-return-dialog.vue';
import { unpaidOrders, useGearText } from './gear-shared';

defineOptions({ name: 'GearActive' });

const { t: $t } = useI18n();
const { hasAuth } = useAuth();
const appStore = useAppStore();
const { priceText, minutesText, timeText } = useGearText();
const [DefineActions, ReuseActions] = createReusableTemplate<{ row: any }>();

const rows = ref<any[]>([]);
const loading = ref(false);
const search = ref('');

async function load() {
  loading.value = true;
  try {
    const res: any = await client.get('/gear/rentals', { params: { status: 'active', page_size: 100 } });
    rows.value = res?.items || [];
  } catch (e: any) {
    ElMessage.error(e?.message || $t('vnetPages.common.error'));
  } finally {
    loading.value = false;
  }
}

const shown = computed(() => {
  const q = search.value.trim().toLowerCase();
  return rows.value
    .filter(
      r =>
        !q ||
        [r.item_code, r.type_name, r.member_name, r.member_username, r.machine_code].some(x =>
          String(x || '')
            .toLowerCase()
            .includes(q)
        )
    )
    .sort((a, b) => Number(Boolean(b.left_at)) - Number(Boolean(a.left_at)));
});

// Tiền giờ chạy theo đồng hồ của máy chủ: mỗi phút hỏi lại một lần khi còn người đang thuê.
let timer: ReturnType<typeof setInterval> | null = null;
onMounted(() => {
  load();
  timer = setInterval(() => {
    if (rows.value.length && !document.hidden) load();
  }, 60000);
});
onBeforeUnmount(() => {
  if (timer) clearInterval(timer);
});

// Khách ngồi vào hay rời máy đổi cột Máy; thu tiền ở trang Đơn hàng đổi cột Còn nợ.
useRealtimeRefresh(['gear', 'orders', 'sessions', 'members', 'machines'], load, { events: ['order:updated'] });

const handoverVisible = ref(false);
const returnVisible = ref(false);
const returnId = ref('');
const payVisible = ref(false);
const payRental = ref<any>(null);

function openReturn(row: any) {
  returnId.value = row.id;
  returnVisible.value = true;
}

function openPay(row: any) {
  payRental.value = row;
  payVisible.value = true;
}

// Giao hay nhận xong mà còn tiền chờ thu thì mở luôn hộp thu tiền; bấm Để sau là đơn nằm chờ như mọi đơn nợ.
function onDone(rental: any) {
  load();
  if (hasAuth('orders.pay') && unpaidOrders(rental).length) openPay(rental);
}

async function handleCancel(row: any) {
  let reason = '';
  try {
    const res: any = await ElMessageBox.prompt(
      $t('vnetPages.gear.cancelPrompt', { code: row.item_code }),
      $t('vnetPages.gear.cancelRental'),
      {
        inputValidator: (v: string) => Boolean(v?.trim()) || $t('vnetPages.gear.cancelReasonRequired'),
        confirmButtonText: $t('vnetPages.gear.cancelRental'),
        cancelButtonText: $t('vnetPages.common.back'),
        type: 'warning'
      }
    );
    reason = res.value.trim();
  } catch {
    return;
  }
  try {
    await client.post(`/gear/rentals/${row.id}/cancel`, { reason });
    ElMessage.success($t('vnetPages.gear.cancelled', { code: row.item_code }));
    load();
  } catch (e: any) {
    ElMessage.error(e?.message || $t('vnetPages.common.error'));
  }
}
</script>

<template>
  <div class="gear-tab">
    <DefineActions v-slot="{ row }">
      <div class="row-actions sm:justify-center">
        <ElButton v-if="hasAuth('gear.rent')" size="small" type="primary" @click="openReturn(row)">
          {{ $t('vnetPages.gear.returnAction') }}
        </ElButton>
        <ElButton v-if="row.unpaid && hasAuth('orders.pay')" size="small" type="success" @click="openPay(row)">
          {{ $t('vnetPages.gear.collect') }}
        </ElButton>
        <ElButton v-if="hasAuth('gear.rent')" size="small" type="danger" plain @click="handleCancel(row)">
          {{ $t('vnetPages.gear.cancelRental') }}
        </ElButton>
      </div>
    </DefineActions>

    <div class="gear-filters mb-12px flex flex-wrap items-center gap-8px">
      <ElButton v-if="hasAuth('gear.rent')" type="primary" @click="handoverVisible = true">
        {{ $t('vnetPages.gear.handover') }}
      </ElButton>
      <ElInput v-model="search" clearable :placeholder="$t('vnetPages.gear.searchActive')" style="width: 260px" />
      <span class="text-13px text-[var(--el-text-color-secondary)]">
        {{ $t('vnetPages.gear.activeCount', { count: rows.length }) }}
      </span>
    </div>

    <ElTable
      v-if="!appStore.isMobile"
      v-loading="loading && !rows.length"
      :data="shown"
      :row-class-name="({ row }: any) => (row.left_at ? 'gear-left-row' : '')"
      border
      class="fill-table"
      height="100%"
      style="width: 100%"
    >
      <template #empty><ElEmpty :image-size="60" :description="$t('vnetPages.gear.emptyActive')" /></template>
      <ElTableColumn prop="item_code" :label="$t('vnetPages.gear.item')" min-width="180" sortable>
        <template #default="{ row }">
          <strong>{{ row.item_code }}</strong>
          <div class="text-13px">{{ row.type_name }}</div>
        </template>
      </ElTableColumn>
      <ElTableColumn prop="member_name" :label="$t('vnetPages.gear.member')" min-width="170" sortable>
        <template #default="{ row }">
          {{ row.member_name }}
          <template v-if="row.machine_code">· {{ row.machine_code }}</template>
          <div v-if="row.left_at">
            <ElTag type="danger" size="small" effect="dark">
              {{ $t('vnetPages.gear.leftAt', { time: timeText(row.left_at) }) }}
            </ElTag>
          </div>
        </template>
      </ElTableColumn>
      <ElTableColumn prop="started_at" :label="$t('vnetPages.gear.startedAt')" width="140" sortable>
        <template #default="{ row }">
          {{ timeText(row.started_at) }}
          <div class="text-12px text-[var(--el-text-color-secondary)]">{{ minutesText(row.minutes) }}</div>
        </template>
      </ElTableColumn>
      <ElTableColumn prop="fee_now" :label="$t('vnetPages.gear.feeNow')" width="170" sortable>
        <template #default="{ row }">
          <strong>{{ formatPrice(row.fee_now) }}</strong>
          <div class="text-12px text-[var(--el-text-color-secondary)]">{{ priceText(row.price_mode, row.price) }}</div>
        </template>
      </ElTableColumn>
      <ElTableColumn prop="unpaid" :label="$t('vnetPages.gear.unpaid')" width="120" sortable>
        <template #default="{ row }">
          <span v-if="row.unpaid" class="text-[var(--el-color-danger)]">{{ formatPrice(row.unpaid) }}</span>
          <span v-else>-</span>
        </template>
      </ElTableColumn>
      <ElTableColumn :label="$t('vnetPages.common.action')" width="270">
        <template #default="{ row }"><ReuseActions :row="row" /></template>
      </ElTableColumn>
    </ElTable>

    <div v-else v-loading="loading && !rows.length" class="mobile-list">
      <ElEmpty v-if="!shown.length" :image-size="60" :description="$t('vnetPages.gear.emptyActive')" />
      <div v-for="row in shown" :key="row.id" class="mobile-item" :class="{ 'mobile-item--alert': row.left_at }">
        <div class="mobile-item__head">
          <strong>{{ row.item_code }} · {{ row.type_name }}</strong>
          <ElTag v-if="row.left_at" type="danger" size="small">
            {{ $t('vnetPages.gear.leftAt', { time: timeText(row.left_at) }) }}
          </ElTag>
        </div>
        <div>
          {{ row.member_name }}
          <template v-if="row.machine_code">· {{ row.machine_code }}</template>
        </div>
        <div class="mobile-item__meta">
          <span>{{ timeText(row.started_at) }}</span>
          <span>{{ minutesText(row.minutes) }}</span>
          <span>{{ formatPrice(row.fee_now) }}</span>
          <span v-if="row.unpaid" class="text-[var(--el-color-danger)]">
            {{ $t('vnetPages.gear.unpaid') }} {{ formatPrice(row.unpaid) }}
          </span>
        </div>
        <ReuseActions :row="row" />
      </div>
    </div>

    <GearHandoverDialog v-model:visible="handoverVisible" @done="onDone" />
    <GearReturnDialog v-model:visible="returnVisible" :rental-id="returnId" @done="onDone" />
    <GearPayDialog v-model:visible="payVisible" :rental="payRental" @paid="load" />
  </div>
</template>

<style scoped>
.row-actions {
  display: flex;
  flex-wrap: wrap;
  gap: 4px 8px;
}

.row-actions .el-button + .el-button {
  margin-left: 0;
}

:deep(.gear-left-row) {
  --el-table-tr-bg-color: var(--el-color-danger-light-9);
}
</style>
