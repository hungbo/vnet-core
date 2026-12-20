<script setup lang="ts">
import { onMounted, ref } from 'vue';
import { createReusableTemplate } from '@vueuse/core';
import { ElMessage, ElNotification } from 'element-plus';
import dayjs from 'dayjs';
import { useI18n } from 'vue-i18n';
import client from '@/api/client';
import { useAppStore } from '@/store/modules/app';
import { useTodayRange } from '@/hooks/common/today-filter';

defineOptions({ name: 'WebHistory' });

const props = defineProps<{
  /** Nhóm máy của quán, cho ô chọn phạm vi trong hộp Thêm chặn. */
  groups: any[];
  canAdd: boolean;
}>();

const { t: $t } = useI18n();
const appStore = useAppStore();
const [DefineBlock, ReuseBlock] = createReusableTemplate<{ row: any }>();

// "top": trang vào nhiều nhất trong khoảng lọc; "list": từng máy, từng giờ.
const view = ref<'top' | 'list'>('list');
const loading = ref(false);
const rows = ref<any[]>([]);
const total = ref(0);
const page = ref(1);
const pageSize = 20;
const sort = ref<string>();
const order = ref<'asc' | 'desc'>();

const domain = ref('');
const machine = ref('');
const member = ref('');
const { range, follow } = useTodayRange();

async function load() {
  follow();
  loading.value = true;
  try {
    const res: any = await client.get(view.value === 'top' ? '/web-history/top' : '/web-history', {
      params: {
        page: page.value,
        page_size: pageSize,
        sort: sort.value,
        order: order.value,
        domain: domain.value || undefined,
        machine: machine.value || undefined,
        member: member.value || undefined,
        date_from: range.value?.[0] || undefined,
        date_to: range.value?.[1] || undefined
      }
    });
    rows.value = res?.items || [];
    total.value = res?.total || 0;
  } catch (e: any) {
    ElMessage.error(e?.message || $t('vnetPages.common.error'));
    rows.value = [];
    total.value = 0;
  } finally {
    loading.value = false;
  }
}

function search() {
  page.value = 1;
  load();
}

function switchView(v: any) {
  view.value = v;
  rows.value = [];
  sort.value = undefined;
  order.value = undefined;
  search();
}

// Bấm một trang trong bảng "vào nhiều nhất" thì xem máy nào đã vào nó.
function openDomain(d: string) {
  domain.value = d;
  switchView('list');
}

function onSort({ prop, order: o }: { prop: string | null; order: 'ascending' | 'descending' | null }) {
  sort.value = o && prop ? prop : undefined;
  order.value = o ? ({ ascending: 'asc', descending: 'desc' } as const)[o] : undefined;
  search();
}

const at = (v: string) => dayjs(v).format('DD/MM/YYYY HH:mm');

// Một dòng gộp các lượt trong cùng một giờ: vào nhiều lần thì hiện từ lượt đầu tới lượt cuối.
function timeText(row: any) {
  const last = dayjs(row.last_at).format('HH:mm');
  return dayjs(row.first_at).format('HH:mm') === last ? at(row.first_at) : `${at(row.first_at)} – ${last}`;
}

function memberText(row: any) {
  return [row.member_username, row.member_name].filter(Boolean).join(' · ') || $t('vnetPages.webblock.noMember');
}

function blockText(b: any) {
  const scope =
    b.scope === 'all'
      ? $t('vnetPages.webblock.blocked')
      : $t('vnetPages.webblock.blockedGroups', { groups: b.groups.join(', ') });
  return b.scheduled ? `${scope} (${$t('vnetPages.webblock.blockedScheduled')})` : scope;
}

// --- Thêm chặn ----------------------------------------------------------------

const dialogVisible = ref(false);
const saving = ref(false);
const target = ref<any>({});
const form = ref<{ pattern: string; scope: 'all' | 'groups'; groupIds: string[] }>({
  pattern: '',
  scope: 'all',
  groupIds: []
});

function openBlock(row: any) {
  target.value = row;
  // Mặc định đúng tên miền của dòng này. Chọn sẵn cả trang thì lỡ bấm Chặn ở mail.google.com là cả quán mất Google.
  form.value = { pattern: row.domain, scope: 'all', groupIds: [] };
  dialogVisible.value = true;
}

async function submitBlock() {
  if (form.value.scope === 'groups' && !form.value.groupIds.length) {
    ElMessage.warning($t('vnetPages.webblock.pickGroup'));
    return;
  }
  saving.value = true;
  try {
    const rule: any = await client.post('/website-rules', { pattern: form.value.pattern, rule_type: 'block' });
    if (form.value.scope === 'groups') {
      await client.put(`/website-rules/${rule.id}/groups`, { machine_group_ids: form.value.groupIds });
    }
    ElNotification({
      type: 'success',
      title: $t('vnetPages.webblock.blockDone', { domain: form.value.pattern }),
      message: $t('vnetPages.webblock.blockDoneHint')
    });
    dialogVisible.value = false;
    load();
  } catch (e: any) {
    ElMessage.error(e?.message || $t('vnetPages.common.error'));
  } finally {
    saving.value = false;
  }
}

onMounted(load);
</script>

<template>
  <div class="web-history">
    <DefineBlock v-slot="{ row }">
      <div class="flex flex-wrap items-center gap-8px" :class="{ 'justify-center': !appStore.isMobile }">
        <ElTag v-if="row.block" type="danger" size="small" disable-transitions class="web-history__tag">
          {{ blockText(row.block) }}
        </ElTag>
        <!-- Đã chặn mọi máy, cả ngày thì không còn gì để thêm. -->
        <ElButton
          v-if="props.canAdd && !(row.block?.scope === 'all' && !row.block.scheduled)"
          size="small"
          type="danger"
          plain
          @click="openBlock(row)"
        >
          {{ $t('vnetPages.webblock.addBlock') }}
        </ElButton>
      </div>
    </DefineBlock>

    <div class="flex flex-wrap items-center gap-8px">
      <ElRadioGroup :model-value="view" @change="switchView">
        <ElRadioButton value="list">{{ $t('vnetPages.webblock.viewList') }}</ElRadioButton>
        <ElRadioButton value="top">{{ $t('vnetPages.webblock.viewTop') }}</ElRadioButton>
      </ElRadioGroup>
      <ElDatePicker
        v-model="range"
        type="daterange"
        range-separator="→"
        :start-placeholder="$t('vnetPages.audit.from')"
        :end-placeholder="$t('vnetPages.audit.to')"
        value-format="YYYY-MM-DD"
        class="web-history__range"
        @change="search"
      />
      <ElInput
        v-model="domain"
        :placeholder="$t('vnetPages.webblock.searchDomain')"
        clearable
        class="web-history__input"
        @keyup.enter="search"
        @clear="search"
      />
      <ElInput
        v-model="machine"
        :placeholder="$t('vnetPages.webblock.searchMachine')"
        clearable
        class="web-history__input web-history__input--half"
        @keyup.enter="search"
        @clear="search"
      />
      <ElInput
        v-model="member"
        :placeholder="$t('vnetPages.webblock.searchMember')"
        clearable
        class="web-history__input web-history__input--half"
        @keyup.enter="search"
        @clear="search"
      />
      <ElButton type="primary" :loading="loading" @click="search">{{ $t('vnetPages.common.search') }}</ElButton>
    </div>

    <div v-if="appStore.isMobile" v-loading="loading" class="mobile-list">
      <ElEmpty v-if="!rows.length" :image-size="60" :description="$t('vnetPages.webblock.historyEmpty')" />
      <template v-if="view === 'list'">
        <div v-for="row in rows" :key="row.id" class="mobile-item">
          <div class="mobile-item__head">
            <strong class="break-all">{{ row.domain }}</strong>
            <span>{{ $t('vnetPages.webblock.visitCount', { n: row.visits }) }}</span>
          </div>
          <div class="mobile-item__meta">
            <span>{{ row.machine_code }}</span>
            <span>{{ memberText(row) }}</span>
            <span>{{ timeText(row) }}</span>
          </div>
          <ReuseBlock :row="row" />
        </div>
      </template>
      <template v-else>
        <div v-for="row in rows" :key="row.domain" class="mobile-item">
          <div class="mobile-item__head">
            <ElLink type="primary" :underline="false" class="break-all" @click="openDomain(row.domain)">
              <strong>{{ row.domain }}</strong>
            </ElLink>
            <span>{{ $t('vnetPages.webblock.visitCount', { n: row.visits }) }}</span>
          </div>
          <div class="mobile-item__meta">
            <span>{{ $t('vnetPages.webblock.machineCount', { n: row.machines }) }}</span>
            <span>{{ $t('vnetPages.webblock.memberCount', { n: row.members }) }}</span>
            <span>{{ at(row.last_at) }}</span>
          </div>
          <ReuseBlock :row="row" />
        </div>
      </template>
    </div>

    <ElTable
      v-else
      :key="view"
      v-loading="loading"
      :data="rows"
      border
      stripe
      class="fill-table w-full"
      height="100%"
      :empty-text="$t('vnetPages.webblock.historyEmpty')"
      @sort-change="onSort"
    >
      <ElTableColumn prop="domain" :label="$t('vnetPages.webblock.domain')" min-width="220" sortable="custom">
        <template #default="{ row }">
          <ElLink v-if="view === 'top'" type="primary" :underline="false" @click="openDomain(row.domain)">
            {{ row.domain }}
          </ElLink>
          <span v-else>{{ row.domain }}</span>
        </template>
      </ElTableColumn>
      <ElTableColumn prop="visits" :label="$t('vnetPages.webblock.visits')" width="110" sortable="custom" />
      <template v-if="view === 'list'">
        <ElTableColumn prop="machine_code" :label="$t('vnetPages.webblock.machine')" width="120" sortable="custom" />
        <ElTableColumn
          prop="member_username"
          :label="$t('vnetPages.webblock.member')"
          min-width="180"
          sortable="custom"
          show-overflow-tooltip
        >
          <template #default="{ row }">{{ memberText(row) }}</template>
        </ElTableColumn>
        <ElTableColumn prop="first_at" :label="$t('vnetPages.webblock.visitedAt')" width="190" sortable="custom">
          <template #default="{ row }">{{ timeText(row) }}</template>
        </ElTableColumn>
      </template>
      <template v-else>
        <ElTableColumn prop="machines" :label="$t('vnetPages.webblock.machines')" width="110" sortable="custom" />
        <ElTableColumn prop="members" :label="$t('vnetPages.webblock.members')" width="130" sortable="custom" />
        <ElTableColumn prop="last_at" :label="$t('vnetPages.webblock.lastAt')" width="170" sortable="custom">
          <template #default="{ row }">{{ at(row.last_at) }}</template>
        </ElTableColumn>
      </template>
      <ElTableColumn :label="$t('vnetPages.webblock.blocking')" min-width="230">
        <template #default="{ row }"><ReuseBlock :row="row" /></template>
      </ElTableColumn>
    </ElTable>

    <div class="flex flex-wrap items-center justify-between gap-8px">
      <span class="web-history__note">{{ $t('vnetPages.webblock.historyNote') }}</span>
      <ElPagination
        v-if="total"
        v-model:current-page="page"
        :layout="appStore.isMobile ? 'total, prev, pager, next' : 'total, prev, pager, next, jumper'"
        :pager-count="5"
        :page-size="pageSize"
        :total="total"
        @current-change="load"
      />
    </div>

    <ElDialog v-model="dialogVisible" :title="$t('vnetPages.webblock.addBlock')" width="460px">
      <ElForm label-position="top">
        <ElFormItem :label="$t('vnetPages.webblock.blockWhat')">
          <ElRadioGroup v-model="form.pattern" class="web-history__choices">
            <ElRadio v-if="target.domain !== target.site" :value="target.domain">
              {{ $t('vnetPages.webblock.blockHost', { domain: target.domain }) }}
            </ElRadio>
            <ElRadio :value="target.site">{{ $t('vnetPages.webblock.blockSite', { domain: target.site }) }}</ElRadio>
          </ElRadioGroup>
        </ElFormItem>
        <ElFormItem :label="$t('vnetPages.webblock.scope')">
          <ElRadioGroup v-model="form.scope" class="web-history__choices">
            <ElRadio value="all">{{ $t('vnetPages.webblock.allMachines') }}</ElRadio>
            <ElRadio value="groups" :disabled="!props.groups.length">{{ $t('vnetPages.webblock.someGroups') }}</ElRadio>
          </ElRadioGroup>
          <ElSelect
            v-if="form.scope === 'groups'"
            v-model="form.groupIds"
            multiple
            class="w-full"
            :placeholder="$t('vnetPages.webblock.pickGroup')"
          >
            <ElOption v-for="g in props.groups" :key="g.id" :label="g.name" :value="g.id" />
          </ElSelect>
        </ElFormItem>
      </ElForm>
      <template #footer>
        <ElButton @click="dialogVisible = false">{{ $t('vnetPages.common.cancel') }}</ElButton>
        <ElButton type="danger" :loading="saving" @click="submitBlock">
          {{ $t('vnetPages.webblock.blockNow') }}
        </ElButton>
      </template>
    </ElDialog>
  </div>
</template>

<style scoped>
/* Chiếm hết thân thẻ để bảng cao vừa khung như các trang khác (fill-table). */
.web-history {
  display: flex;
  flex-direction: column;
  gap: 12px;
  flex: 1;
  min-height: 0;
}

.web-history__input {
  width: 150px;
}

.web-history :deep(.web-history__range) {
  flex: none;
  width: 250px;
}

/* Tên nhóm dài hay nhiều nhóm thì xuống dòng trong thẻ, không đẩy rộng cột. */
.web-history__tag {
  height: auto;
  min-height: 20px;
  white-space: normal;
  line-height: 1.4;
}

.web-history__note {
  flex: 1 1 260px;
  font-size: 12px;
  line-height: 1.5;
  color: var(--el-text-color-secondary);
}

.web-history__choices {
  display: flex;
  flex-direction: column;
  align-items: flex-start;
}

.web-history__choices :deep(.el-radio) {
  height: auto;
  margin-right: 0;
  padding: 4px 0;
  white-space: normal;
}

@media (max-width: 639.98px) {
  .web-history__input,
  .web-history :deep(.web-history__range) {
    width: 100%;
  }

  .web-history__input--half {
    width: calc(50% - 4px);
  }
}
</style>
