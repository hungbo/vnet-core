<script setup lang="ts">
// Lịch sử thuê. Dùng ở tab Lịch sử của trang Thuê gear, và ở chi tiết hội viên (truyền memberId: chỉ của
// người đó, bỏ bộ lọc và không giãn đầy trang).
import { onMounted, ref, watch } from 'vue';
import { ElMessage } from 'element-plus';
import { useI18n } from 'vue-i18n';
import client from '@/api/client';
import { useAppStore } from '@/store/modules/app';
import { useAuth } from '@/hooks/business/auth';
import { useRealtimeRefresh } from '@/hooks/common/realtime';
import { formatPrice } from '@/utils/money';
import { fetchAllMachines } from '../../machines/modules/all-machines';
import GearPayDialog from './gear-pay-dialog.vue';
import { RENTAL_STATUSES, useGearText } from './gear-shared';

defineOptions({ name: 'GearHistory' });

const props = defineProps<{ memberId?: string; machineId?: string; itemId?: string; itemCode?: string }>();
const emit = defineEmits<{ clearItem: [] }>();

const { t: $t } = useI18n();
const { hasAuth } = useAuth();
const appStore = useAppStore();
const { itemStatusText, rentalStatusText, rentalStatusTag, priceText, minutesText, timeText } = useGearText();

const rows = ref<any[]>([]);
const totals = ref<any>(null);
const loading = ref(false);
const page = ref(1);
const pageSize = ref(props.memberId ? 10 : 20);
const total = ref(0);
const sort = ref<{ sort?: string; order?: string }>({});

const search = ref('');
const status = ref('');
const machine = ref(props.machineId || '');
const type = ref('');
const range = ref<any>(null);
const machines = ref<any[]>([]);
const types = ref<any[]>([]);

async function load() {
  loading.value = true;
  try {
    const res: any = await client.get('/gear/rentals', {
      params: {
        page: page.value,
        page_size: pageSize.value,
        ...sort.value,
        member_id: props.memberId || undefined,
        item_id: props.itemId || undefined,
        machine_id: machine.value || undefined,
        type_id: type.value || undefined,
        status: status.value || undefined,
        search: search.value || undefined,
        date_from: range.value?.[0] || undefined,
        date_to: range.value?.[1] || undefined
      }
    });
    rows.value = res?.items || [];
    total.value = res?.total || 0;
    totals.value = res?.totals || null;
  } catch (e: any) {
    ElMessage.error(e?.message || $t('vnetPages.common.error'));
  } finally {
    loading.value = false;
  }
}

function reset() {
  if (page.value === 1) load();
  else page.value = 1;
}

let typing: ReturnType<typeof setTimeout> | null = null;
function onSearch() {
  if (typing) clearTimeout(typing);
  typing = setTimeout(reset, 300);
}

function onSort({ prop, order }: { prop: string | null; order: string | null }) {
  sort.value = prop && order ? { sort: prop, order: order === 'ascending' ? 'asc' : 'desc' } : {};
  reset();
}

watch([page, pageSize], load);
watch(() => [props.memberId, props.itemId], reset);
watch(
  () => props.machineId,
  v => {
    machine.value = v || '';
    reset();
  }
);

onMounted(async () => {
  load();
  if (props.memberId) return;
  const [m, ty]: any[] = await Promise.all([fetchAllMachines(), client.get('/gear/types').catch(() => [])]);
  machines.value = m?.items || [];
  types.value = ty || [];
});

useRealtimeRefresh(['gear', 'orders', 'members', 'machines'], load, { events: ['order:updated'] });

const payVisible = ref(false);
const payRental = ref<any>(null);

function openPay(row: any) {
  payRental.value = row;
  payVisible.value = true;
}

// Mã các đơn tiền của lượt thuê, kèm đơn nào đã huỷ (được miễn).
const orders = (row: any) =>
  [
    { code: row.handover_order_code, status: row.handover_order_status },
    { code: row.return_order_code, status: row.return_order_status }
  ].filter(o => o.code);
</script>

<template>
  <div :class="{ 'gear-tab': !memberId }">
    <div v-if="!memberId" class="gear-filters mb-12px flex flex-wrap items-center gap-8px">
      <ElInput
        v-model="search"
        clearable
        :placeholder="$t('vnetPages.gear.searchHistory')"
        style="width: 280px"
        @input="onSearch"
      />
      <ElSelect
        v-model="status"
        clearable
        :placeholder="$t('vnetPages.common.status')"
        style="width: 140px"
        @change="reset"
      >
        <ElOption v-for="s in RENTAL_STATUSES" :key="s" :label="rentalStatusText(s)" :value="s" />
      </ElSelect>
      <ElSelect
        v-model="type"
        clearable
        filterable
        :placeholder="$t('vnetPages.gear.allTypes')"
        style="width: 180px"
        @change="reset"
      >
        <ElOption v-for="t in types" :key="t.id" :label="t.name" :value="t.id" />
      </ElSelect>
      <ElSelect
        v-model="machine"
        clearable
        filterable
        :placeholder="$t('vnetPages.gear.allMachines')"
        style="width: 140px"
        @change="reset"
      >
        <ElOption v-for="m in machines" :key="m.id" :label="m.machine_code" :value="m.id" />
      </ElSelect>
      <ElDatePicker
        v-model="range"
        type="daterange"
        range-separator="→"
        :start-placeholder="$t('vnetPages.reports.from')"
        :end-placeholder="$t('vnetPages.reports.to')"
        value-format="YYYY-MM-DD"
        style="width: 260px"
        @change="reset"
      />
      <ElTag v-if="itemId" closable type="primary" @close="emit('clearItem')">{{ itemCode }}</ElTag>
    </div>
    <div v-if="totals" class="mb-12px flex flex-wrap gap-x-16px gap-y-4px text-13px">
      <span>
        {{ $t('vnetPages.gear.totalCount') }}:
        <strong>{{ totals.count }}</strong>
      </span>
      <span>
        {{ $t('vnetPages.gear.rentalFee') }}:
        <strong>{{ formatPrice(totals.rental_fee) }}</strong>
      </span>
      <span>
        {{ $t('vnetPages.gear.damageFee') }}:
        <strong>{{ formatPrice(totals.damage_fee) }}</strong>
      </span>
      <span v-if="totals.discount">
        {{ $t('vnetPages.gear.discount') }}:
        <strong>{{ formatPrice(totals.discount) }}</strong>
      </span>
    </div>

    <ElTable
      v-if="!appStore.isMobile"
      v-loading="loading"
      :data="rows"
      border
      :class="{ 'fill-table': !memberId }"
      :height="memberId ? undefined : '100%'"
      style="width: 100%"
      @sort-change="onSort"
    >
      <ElTableColumn prop="item_code" :label="$t('vnetPages.gear.item')" min-width="160" sortable="custom">
        <template #default="{ row }">
          <strong>{{ row.item_code }}</strong>
          <div class="text-13px">{{ row.type_name }}</div>
        </template>
      </ElTableColumn>
      <ElTableColumn
        v-if="!memberId"
        prop="member_name"
        :label="$t('vnetPages.gear.member')"
        min-width="140"
        sortable="custom"
      >
        <template #default="{ row }">
          {{ row.member_name }}
          <div class="text-12px text-[var(--el-text-color-secondary)]">{{ row.machine_code }}</div>
        </template>
      </ElTableColumn>
      <ElTableColumn v-else prop="machine_code" :label="$t('vnetPages.gear.machine')" width="90" sortable="custom">
        <template #default="{ row }">{{ row.machine_code || '-' }}</template>
      </ElTableColumn>
      <ElTableColumn prop="started_at" :label="$t('vnetPages.gear.startedAt')" width="120" sortable="custom">
        <template #default="{ row }">
          {{ timeText(row.started_at) }}
          <div class="text-12px text-[var(--el-text-color-secondary)]">{{ row.created_by_name }}</div>
        </template>
      </ElTableColumn>
      <ElTableColumn prop="returned_at" :label="$t('vnetPages.gear.returnedAt')" width="125" sortable="custom">
        <template #default="{ row }">
          {{ timeText(row.returned_at) }}
          <div class="text-12px text-[var(--el-text-color-secondary)]">{{ row.returned_by_name }}</div>
        </template>
      </ElTableColumn>
      <ElTableColumn prop="rental_fee" :label="$t('vnetPages.gear.rentalFee')" width="120" sortable="custom">
        <template #default="{ row }">
          <ElTooltip :content="priceText(row.price_mode, row.price)">
            <span>{{ formatPrice(row.status === 'active' ? row.fee_now : row.rental_fee) }}</span>
          </ElTooltip>
          <div v-if="row.status !== 'cancelled'" class="text-12px text-[var(--el-text-color-secondary)]">
            {{ minutesText(row.minutes) }}
          </div>
        </template>
      </ElTableColumn>
      <ElTableColumn prop="damage_fee" :label="$t('vnetPages.gear.damageFee')" width="110" sortable="custom">
        <template #default="{ row }">{{ row.damage_fee ? formatPrice(row.damage_fee) : '-' }}</template>
      </ElTableColumn>
      <ElTableColumn prop="status" :label="$t('vnetPages.common.status')" width="110" sortable="custom">
        <template #default="{ row }">
          <ElTag :type="rentalStatusTag(row.status)" size="small">{{ rentalStatusText(row.status) }}</ElTag>
          <div v-if="row.return_condition === 'broken'">
            <ElTag type="danger" size="small">{{ itemStatusText(row.return_condition) }}</ElTag>
          </div>
        </template>
      </ElTableColumn>
      <ElTableColumn :label="$t('vnetPages.gear.orders')" width="140">
        <template #default="{ row }">
          <div v-for="o in orders(row)" :key="o.code" :class="{ 'line-through': o.status === 'cancelled' }">
            {{ o.code }}
          </div>
          <ElButton v-if="row.unpaid && hasAuth('orders.pay')" size="small" type="success" link @click="openPay(row)">
            {{ $t('vnetPages.gear.collect') }} {{ formatPrice(row.unpaid) }}
          </ElButton>
          <span v-else-if="row.unpaid" class="text-[var(--el-color-danger)]">{{ formatPrice(row.unpaid) }}</span>
        </template>
      </ElTableColumn>
      <ElTableColumn :label="$t('vnetPages.gear.note')" min-width="120">
        <template #default="{ row }">
          <div class="whitespace-pre-line">{{ row.cancel_reason || row.note || '-' }}</div>
          <ElImage
            v-if="row.return_photos?.length"
            :src="row.return_photos[0]"
            :preview-src-list="row.return_photos"
            preview-teleported
            fit="cover"
            class="h-32px w-32px rounded-4px"
          />
        </template>
      </ElTableColumn>
    </ElTable>

    <div v-else v-loading="loading" class="mobile-list">
      <ElEmpty v-if="!rows.length" :image-size="60" />
      <div v-for="row in rows" :key="row.id" class="mobile-item">
        <div class="mobile-item__head">
          <strong>{{ row.item_code }} · {{ row.type_name }}</strong>
          <ElTag :type="rentalStatusTag(row.status)" size="small">{{ rentalStatusText(row.status) }}</ElTag>
        </div>
        <div v-if="!memberId">
          {{ row.member_name }}
          <template v-if="row.machine_code">· {{ row.machine_code }}</template>
        </div>
        <div class="mobile-item__meta">
          <span>{{ timeText(row.started_at) }} → {{ timeText(row.returned_at) }}</span>
          <span v-if="row.status !== 'cancelled'">{{ minutesText(row.minutes) }}</span>
          <span>{{ formatPrice(row.status === 'active' ? row.fee_now : row.rental_fee) }}</span>
          <span v-if="row.damage_fee" class="text-[var(--el-color-danger)]">
            {{ $t('vnetPages.gear.damageFee') }} {{ formatPrice(row.damage_fee) }}
          </span>
          <span v-for="o in orders(row)" :key="o.code" :class="{ 'line-through': o.status === 'cancelled' }">
            {{ o.code }}
          </span>
        </div>
        <div v-if="row.cancel_reason || row.note" class="text-13px">{{ row.cancel_reason || row.note }}</div>
        <ElButton
          v-if="row.unpaid && hasAuth('orders.pay')"
          size="small"
          type="success"
          class="self-start"
          @click="openPay(row)"
        >
          {{ $t('vnetPages.gear.collect') }} {{ formatPrice(row.unpaid) }}
        </ElButton>
      </div>
    </div>

    <div class="mt-16px flex justify-end">
      <ElPagination
        v-if="total"
        v-model:current-page="page"
        v-model:page-size="pageSize"
        :total="total"
        :page-sizes="[10, 20, 50, 100]"
        :pager-count="appStore.isMobile ? 5 : 7"
        :layout="memberId ? 'total, prev, pager, next' : 'total, sizes, prev, pager, next'"
      />
    </div>
    <GearPayDialog v-model:visible="payVisible" :rental="payRental" @paid="load" />
  </div>
</template>
