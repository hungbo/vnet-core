<script setup lang="ts">
// Tab Từng món: mỗi món thật nhận ra bằng mã dán trên món.
import { computed, onMounted, ref } from 'vue';
import { createReusableTemplate } from '@vueuse/core';
import { ElMessage, ElMessageBox } from 'element-plus';
import { useI18n } from 'vue-i18n';
import client from '@/api/client';
import { useAppStore } from '@/store/modules/app';
import { useAuth } from '@/hooks/business/auth';
import { useRealtimeRefresh } from '@/hooks/common/realtime';
import GearPhotos from './gear-photos.vue';
import { ITEM_STATUSES, useGearText } from './gear-shared';

defineOptions({ name: 'GearItems' });

const emit = defineEmits<{ history: [item: { id: string; code: string }]; addType: [] }>();

const { t: $t } = useI18n();
const { hasAuth } = useAuth();
const appStore = useAppStore();
const { categoryText, itemStatusText, itemStatusTag, priceText, timeText } = useGearText();
const [DefineActions, ReuseActions] = createReusableTemplate<{ row: any }>();

const rows = ref<any[]>([]);
const types = ref<any[]>([]);
const loading = ref(false);
const search = ref('');
const typeFilter = ref('');
const stateFilter = ref('');

async function load() {
  loading.value = true;
  try {
    const [i, t]: any[] = await Promise.all([client.get('/gear/items'), client.get('/gear/types')]);
    rows.value = i || [];
    types.value = t || [];
  } catch (e: any) {
    ElMessage.error(e?.message || $t('vnetPages.common.error'));
  } finally {
    loading.value = false;
  }
}

const shown = computed(() => {
  const q = search.value.trim().toLowerCase();
  return rows.value.filter(r => {
    if (typeFilter.value && r.type_id !== typeFilter.value) return false;
    if (stateFilter.value === 'available' && !r.available) return false;
    if (stateFilter.value === 'rented' && !r.rental_id) return false;
    if (ITEM_STATUSES.includes(stateFilter.value as any) && r.status !== stateFilter.value) return false;
    return (
      !q ||
      [r.code, r.type_name, r.serial, r.notes, r.member_name].some(x =>
        String(x || '')
          .toLowerCase()
          .includes(q)
      )
    );
  });
});

onMounted(load);
useRealtimeRefresh(['gear', 'sessions', 'members', 'machines'], load);

// --- thêm: mỗi dòng một mã ---
const addVisible = ref(false);
const addForm = ref({ type_id: '', codes: '', notes: '' });
const saving = ref(false);
const codes = computed(() =>
  addForm.value.codes
    .split(/[\n,;]+/)
    .map(c => c.trim())
    .filter(Boolean)
);

function openAdd() {
  addForm.value = { type_id: typeFilter.value || types.value[0]?.id || '', codes: '', notes: '' };
  addVisible.value = true;
}

async function submitAdd() {
  if (!addForm.value.type_id || !codes.value.length) {
    ElMessage.warning($t('vnetPages.gear.pickTypeAndCode'));
    return;
  }
  saving.value = true;
  try {
    await client.post('/gear/items', {
      type_id: addForm.value.type_id,
      codes: codes.value,
      notes: addForm.value.notes
    });
    ElMessage.success($t('vnetPages.gear.itemsAdded', { count: codes.value.length }));
    addVisible.value = false;
    load();
  } catch (e: any) {
    ElMessage.error(e?.message || $t('vnetPages.common.error'));
  } finally {
    saving.value = false;
  }
}

// --- sửa ---
const editVisible = ref(false);
const editRow = ref<any>(null);
const editForm = ref({ type_id: '', code: '', serial: '', status: 'good', photos: [] as string[], notes: '' });

function openEdit(row: any) {
  editRow.value = row;
  editForm.value = {
    type_id: row.type_id,
    code: row.code,
    serial: row.serial || '',
    status: row.status,
    photos: [...(row.photos || [])],
    notes: row.notes || ''
  };
  editVisible.value = true;
}

async function submitEdit() {
  saving.value = true;
  try {
    await client.put(`/gear/items/${editRow.value.id}`, editForm.value);
    ElMessage.success($t('vnetPages.common.saved'));
    editVisible.value = false;
    load();
  } catch (e: any) {
    ElMessage.error(e?.message || $t('vnetPages.common.error'));
  } finally {
    saving.value = false;
  }
}

async function handleDelete(row: any) {
  try {
    await ElMessageBox.confirm(
      $t('vnetPages.gear.deleteItemConfirm', { code: row.code }),
      $t('vnetPages.common.confirm'),
      {
        type: 'warning'
      }
    );
  } catch {
    return;
  }
  try {
    await client.delete(`/gear/items/${row.id}`);
    ElMessage.success($t('vnetPages.common.deleted'));
    load();
  } catch (e: any) {
    ElMessage.error(e?.message || $t('vnetPages.common.error'));
  }
}
</script>

<template>
  <div class="gear-tab">
    <DefineActions v-slot="{ row }">
      <div class="flex flex-wrap gap-4px sm:justify-center">
        <ElButton v-if="hasAuth('gear.manage')" size="small" class="!ml-0" @click="openEdit(row)">
          {{ $t('vnetPages.common.edit') }}
        </ElButton>
        <ElButton size="small" class="!ml-0" @click="emit('history', { id: row.id, code: row.code })">
          {{ $t('vnetPages.gear.tabHistory') }}
        </ElButton>
        <ElButton
          v-if="hasAuth('gear.manage')"
          size="small"
          type="danger"
          plain
          class="!ml-0"
          @click="handleDelete(row)"
        >
          {{ $t('vnetPages.common.delete') }}
        </ElButton>
      </div>
    </DefineActions>

    <div class="gear-filters mb-12px flex flex-wrap items-center gap-8px">
      <ElButton v-if="hasAuth('gear.manage') && types.length" type="primary" @click="openAdd">
        {{ $t('vnetPages.gear.addItems') }}
      </ElButton>
      <ElInput v-model="search" clearable :placeholder="$t('vnetPages.gear.searchItems')" style="width: 240px" />
      <ElSelect
        v-model="typeFilter"
        clearable
        filterable
        :placeholder="$t('vnetPages.gear.allTypes')"
        style="width: 180px"
      >
        <ElOption v-for="t in types" :key="t.id" :label="t.name" :value="t.id" />
      </ElSelect>
      <ElSelect v-model="stateFilter" clearable :placeholder="$t('vnetPages.gear.allStates')" style="width: 150px">
        <ElOption :label="$t('vnetPages.gear.available')" value="available" />
        <ElOption :label="$t('vnetPages.gear.rentalStatus.active')" value="rented" />
        <ElOption v-for="s in ITEM_STATUSES" :key="s" :label="itemStatusText(s)" :value="s" />
      </ElSelect>
    </div>

    <ElEmpty v-if="!loading && !types.length" :description="$t('vnetPages.gear.noTypesYet')">
      <ElButton v-if="hasAuth('gear.manage')" type="primary" @click="emit('addType')">
        {{ $t('vnetPages.gear.addType') }}
      </ElButton>
    </ElEmpty>
    <ElTable
      v-else-if="!appStore.isMobile"
      v-loading="loading && !rows.length"
      :data="shown"
      border
      class="fill-table"
      height="100%"
      style="width: 100%"
    >
      <ElTableColumn prop="code" :label="$t('vnetPages.gear.code')" width="130" sortable>
        <template #default="{ row }">
          <strong>{{ row.code }}</strong>
          <div v-if="row.serial" class="text-12px text-[var(--el-text-color-secondary)]">{{ row.serial }}</div>
        </template>
      </ElTableColumn>
      <ElTableColumn prop="type_name" :label="$t('vnetPages.gear.type')" min-width="170" sortable>
        <template #default="{ row }">
          {{ row.type_name }}
          <div class="text-12px text-[var(--el-text-color-secondary)]">{{ categoryText(row.category) }}</div>
        </template>
      </ElTableColumn>
      <ElTableColumn prop="status" :label="$t('vnetPages.gear.condition')" width="120" sortable>
        <template #default="{ row }">
          <ElTag :type="itemStatusTag(row.status)" size="small">{{ itemStatusText(row.status) }}</ElTag>
        </template>
      </ElTableColumn>
      <ElTableColumn :label="$t('vnetPages.gear.where')" min-width="180">
        <template #default="{ row }">
          <template v-if="row.rental_id">
            {{ row.member_name }}
            <template v-if="row.machine_code">· {{ row.machine_code }}</template>
            <span class="text-12px text-[var(--el-text-color-secondary)]">({{ timeText(row.rented_since) }})</span>
          </template>
          <span v-else-if="row.available">{{ $t('vnetPages.gear.atCounter') }}</span>
          <span v-else>-</span>
        </template>
      </ElTableColumn>
      <ElTableColumn prop="price" :label="$t('vnetPages.gear.price')" width="140" sortable>
        <template #default="{ row }">{{ priceText(row.price_mode, row.price) }}</template>
      </ElTableColumn>
      <ElTableColumn :label="$t('vnetPages.gear.photos')" width="90">
        <template #default="{ row }">
          <ElImage
            v-if="row.photos?.length"
            :src="row.photos[0]"
            :preview-src-list="row.photos"
            preview-teleported
            fit="cover"
            class="h-32px w-32px rounded-4px"
          />
          <span v-else>-</span>
        </template>
      </ElTableColumn>
      <ElTableColumn prop="notes" :label="$t('vnetPages.gear.note')" min-width="120" show-overflow-tooltip>
        <template #default="{ row }">{{ row.notes || '-' }}</template>
      </ElTableColumn>
      <ElTableColumn :label="$t('vnetPages.common.action')" width="200">
        <template #default="{ row }"><ReuseActions :row="row" /></template>
      </ElTableColumn>
    </ElTable>

    <div v-else v-loading="loading && !rows.length" class="mobile-list">
      <ElEmpty v-if="!shown.length" :image-size="60" />
      <div v-for="row in shown" :key="row.id" class="mobile-item">
        <div class="mobile-item__head">
          <strong>{{ row.code }} · {{ row.type_name }}</strong>
          <ElTag :type="itemStatusTag(row.status)" size="small">{{ itemStatusText(row.status) }}</ElTag>
        </div>
        <div v-if="row.rental_id">
          {{ $t('vnetPages.gear.rentalStatus.active') }}: {{ row.member_name }}
          <template v-if="row.machine_code">· {{ row.machine_code }}</template>
        </div>
        <div class="mobile-item__meta">
          <span>{{ priceText(row.price_mode, row.price) }}</span>
          <span v-if="row.serial">{{ row.serial }}</span>
          <span v-if="row.notes">{{ row.notes }}</span>
        </div>
        <ReuseActions :row="row" />
      </div>
    </div>

    <ElDialog v-model="addVisible" :title="$t('vnetPages.gear.addItems')" width="460px">
      <ElForm label-width="110px">
        <ElFormItem :label="$t('vnetPages.gear.type')">
          <ElSelect v-model="addForm.type_id" filterable style="width: 100%">
            <ElOption v-for="t in types" :key="t.id" :label="t.name" :value="t.id" />
          </ElSelect>
        </ElFormItem>
        <ElFormItem :label="$t('vnetPages.gear.codes')">
          <div class="w-full">
            <ElInput v-model="addForm.codes" type="textarea" :rows="5" placeholder="TN-01&#10;TN-02&#10;TN-03" />
            <div class="mt-4px text-12px text-[var(--el-text-color-secondary)] lh-18px">
              {{ $t('vnetPages.gear.codesHint') }}
            </div>
          </div>
        </ElFormItem>
        <ElFormItem :label="$t('vnetPages.gear.note')">
          <ElInput v-model="addForm.notes" />
        </ElFormItem>
      </ElForm>
      <template #footer>
        <ElButton @click="addVisible = false">{{ $t('vnetPages.common.cancel') }}</ElButton>
        <ElButton type="primary" :loading="saving" @click="submitAdd">
          {{ $t('vnetPages.gear.addCount', { count: codes.length }) }}
        </ElButton>
      </template>
    </ElDialog>

    <ElDialog v-model="editVisible" :title="`${$t('vnetPages.common.edit')} ${editRow?.code ?? ''}`" width="480px">
      <ElAlert v-if="editRow?.rental_id" type="warning" :closable="false" show-icon class="!mb-12px">
        {{ $t('vnetPages.gear.rentedCannotChange') }}
      </ElAlert>
      <ElForm label-width="110px">
        <ElFormItem :label="$t('vnetPages.gear.code')"><ElInput v-model="editForm.code" /></ElFormItem>
        <ElFormItem :label="$t('vnetPages.gear.type')">
          <ElSelect v-model="editForm.type_id" filterable :disabled="!!editRow?.rental_id" style="width: 100%">
            <ElOption v-for="t in types" :key="t.id" :label="t.name" :value="t.id" />
          </ElSelect>
        </ElFormItem>
        <ElFormItem :label="$t('vnetPages.gear.condition')">
          <ElSelect v-model="editForm.status" :disabled="!!editRow?.rental_id" style="width: 100%">
            <ElOption v-for="s in ITEM_STATUSES" :key="s" :label="itemStatusText(s)" :value="s" />
          </ElSelect>
        </ElFormItem>
        <ElFormItem :label="$t('vnetPages.gear.serial')"><ElInput v-model="editForm.serial" /></ElFormItem>
        <ElFormItem :label="$t('vnetPages.gear.photos')"><GearPhotos v-model="editForm.photos" /></ElFormItem>
        <ElFormItem :label="$t('vnetPages.gear.note')">
          <ElInput v-model="editForm.notes" type="textarea" :rows="2" />
        </ElFormItem>
      </ElForm>
      <template #footer>
        <ElButton @click="editVisible = false">{{ $t('vnetPages.common.cancel') }}</ElButton>
        <ElButton type="primary" :loading="saving" @click="submitEdit">{{ $t('vnetPages.common.save') }}</ElButton>
      </template>
    </ElDialog>
  </div>
</template>
