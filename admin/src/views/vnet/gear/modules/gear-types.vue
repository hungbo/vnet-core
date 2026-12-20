<script setup lang="ts">
// Tab Loại và giá: giá thuê, giá đền và cách tính tiền đặt theo loại, dùng chung cho mọi món cùng loại.
import { onMounted, ref } from 'vue';
import { createReusableTemplate } from '@vueuse/core';
import { ElMessage, ElMessageBox } from 'element-plus';
import { useI18n } from 'vue-i18n';
import client from '@/api/client';
import { useAppStore } from '@/store/modules/app';
import { useAuth } from '@/hooks/business/auth';
import { useRealtimeRefresh } from '@/hooks/common/realtime';
import { formatPrice, moneyInput } from '@/utils/money';
import ImageUpload from '@/components/common/ImageUpload.vue';
import { GEAR_CATEGORIES, useGearText } from './gear-shared';

defineOptions({ name: 'GearTypes' });

const { t: $t } = useI18n();
const { hasAuth } = useAuth();
const appStore = useAppStore();
const { categoryText, priceText } = useGearText();
const [DefineActions, ReuseActions] = createReusableTemplate<{ row: any }>();

const rows = ref<any[]>([]);
const loading = ref(false);

async function load() {
  loading.value = true;
  try {
    rows.value = ((await client.get('/gear/types')) as any) || [];
  } catch (e: any) {
    ElMessage.error(e?.message || $t('vnetPages.common.error'));
  } finally {
    loading.value = false;
  }
}

onMounted(load);
useRealtimeRefresh(['gear'], load);

const visible = ref(false);
const saving = ref(false);
const editingId = ref('');
const empty = () => ({
  name: '',
  category: 'headset',
  image_url: '',
  price_mode: 'per_use',
  price: 0,
  replacement_value: 0,
  is_active: true
});
const form = ref(empty());

function openAdd() {
  editingId.value = '';
  form.value = empty();
  visible.value = true;
}

function openEdit(row: any) {
  editingId.value = row.id;
  form.value = {
    name: row.name,
    category: row.category,
    image_url: row.image_url || '',
    price_mode: row.price_mode,
    price: row.price,
    replacement_value: row.replacement_value,
    is_active: row.is_active
  };
  visible.value = true;
}

async function submit() {
  if (!form.value.name.trim()) {
    ElMessage.warning($t('vnetPages.gear.nameRequired'));
    return;
  }
  // Ô tiền bỏ trống thì ElInputNumber trả undefined; hiểu là 0.
  const body = { ...form.value, price: form.value.price || 0, replacement_value: form.value.replacement_value || 0 };
  saving.value = true;
  try {
    if (editingId.value) await client.put(`/gear/types/${editingId.value}`, body);
    else await client.post('/gear/types', body);
    ElMessage.success($t('vnetPages.common.saved'));
    visible.value = false;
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
      $t('vnetPages.gear.deleteTypeConfirm', { name: row.name }),
      $t('vnetPages.common.confirm'),
      { type: 'warning' }
    );
  } catch {
    return;
  }
  try {
    await client.delete(`/gear/types/${row.id}`);
    ElMessage.success($t('vnetPages.common.deleted'));
    load();
  } catch (e: any) {
    ElMessage.error(e?.message || $t('vnetPages.common.error'));
  }
}

defineExpose({ openAdd });
</script>

<template>
  <div class="gear-tab">
    <DefineActions v-slot="{ row }">
      <div v-if="hasAuth('gear.manage')" class="flex flex-wrap gap-4px sm:justify-center">
        <ElButton size="small" class="!ml-0" @click="openEdit(row)">{{ $t('vnetPages.common.edit') }}</ElButton>
        <ElButton size="small" type="danger" plain class="!ml-0" @click="handleDelete(row)">
          {{ $t('vnetPages.common.delete') }}
        </ElButton>
      </div>
    </DefineActions>

    <div v-if="hasAuth('gear.manage')" class="mb-12px">
      <ElButton type="primary" @click="openAdd">{{ $t('vnetPages.gear.addType') }}</ElButton>
    </div>

    <ElTable
      v-if="!appStore.isMobile"
      v-loading="loading && !rows.length"
      :data="rows"
      border
      class="fill-table"
      height="100%"
      style="width: 100%"
    >
      <template #empty><ElEmpty :image-size="60" :description="$t('vnetPages.gear.noTypesYet')" /></template>
      <ElTableColumn :label="$t('vnetPages.gear.photos')" width="80">
        <template #default="{ row }">
          <ElImage
            v-if="row.image_url"
            :src="row.image_url"
            :preview-src-list="[row.image_url]"
            preview-teleported
            fit="cover"
            class="h-36px w-36px rounded-4px"
          />
          <span v-else>-</span>
        </template>
      </ElTableColumn>
      <ElTableColumn prop="name" :label="$t('vnetPages.gear.typeName')" min-width="180" sortable />
      <ElTableColumn prop="category" :label="$t('vnetPages.gear.category')" width="110" sortable>
        <template #default="{ row }">{{ categoryText(row.category) }}</template>
      </ElTableColumn>
      <ElTableColumn prop="price" :label="$t('vnetPages.gear.price')" width="170" sortable>
        <template #default="{ row }">{{ priceText(row.price_mode, row.price) }}</template>
      </ElTableColumn>
      <ElTableColumn prop="replacement_value" :label="$t('vnetPages.gear.replacementValue')" width="140" sortable>
        <template #default="{ row }">{{ formatPrice(row.replacement_value) }}</template>
      </ElTableColumn>
      <ElTableColumn prop="item_count" :label="$t('vnetPages.gear.itemCount')" width="200" sortable>
        <template #default="{ row }">
          {{
            $t('vnetPages.gear.stock', {
              available: row.available_count,
              rented: row.rented_count,
              total: row.item_count
            })
          }}
        </template>
      </ElTableColumn>
      <ElTableColumn prop="is_active" :label="$t('vnetPages.common.status')" width="130" sortable>
        <template #default="{ row }">
          <ElTag :type="row.is_active ? 'success' : 'info'" size="small">
            {{ row.is_active ? $t('vnetPages.gear.typeOn') : $t('vnetPages.gear.typeOff') }}
          </ElTag>
        </template>
      </ElTableColumn>
      <ElTableColumn v-if="hasAuth('gear.manage')" :label="$t('vnetPages.common.action')" width="140">
        <template #default="{ row }"><ReuseActions :row="row" /></template>
      </ElTableColumn>
    </ElTable>

    <div v-else v-loading="loading && !rows.length" class="mobile-list">
      <ElEmpty v-if="!rows.length" :image-size="60" :description="$t('vnetPages.gear.noTypesYet')" />
      <div v-for="row in rows" :key="row.id" class="mobile-item">
        <div class="mobile-item__head">
          <strong>{{ row.name }}</strong>
          <ElTag :type="row.is_active ? 'success' : 'info'" size="small">
            {{ row.is_active ? $t('vnetPages.gear.typeOn') : $t('vnetPages.gear.typeOff') }}
          </ElTag>
        </div>
        <div>
          <strong>{{ priceText(row.price_mode, row.price) }}</strong>
        </div>
        <div class="mobile-item__meta">
          <span>{{ categoryText(row.category) }}</span>
          <span>{{ $t('vnetPages.gear.replacementValue') }} {{ formatPrice(row.replacement_value) }}</span>
          <span>
            {{
              $t('vnetPages.gear.stock', {
                available: row.available_count,
                rented: row.rented_count,
                total: row.item_count
              })
            }}
          </span>
        </div>
        <ReuseActions :row="row" />
      </div>
    </div>

    <ElDialog
      v-model="visible"
      :title="editingId ? $t('vnetPages.gear.editType') : $t('vnetPages.gear.addType')"
      width="500px"
    >
      <ElForm label-width="130px">
        <ElFormItem :label="$t('vnetPages.gear.typeName')">
          <ElInput v-model="form.name" maxlength="100" :placeholder="$t('vnetPages.gear.typeNamePlaceholder')" />
        </ElFormItem>
        <ElFormItem :label="$t('vnetPages.gear.category')">
          <ElSelect v-model="form.category" style="width: 100%">
            <ElOption v-for="c in GEAR_CATEGORIES" :key="c" :label="categoryText(c)" :value="c" />
          </ElSelect>
        </ElFormItem>
        <ElFormItem :label="$t('vnetPages.gear.priceMode')">
          <div>
            <ElRadioGroup v-model="form.price_mode">
              <ElRadioButton value="per_use">{{ $t('vnetPages.gear.perUse') }}</ElRadioButton>
              <ElRadioButton value="per_hour">{{ $t('vnetPages.gear.perHour') }}</ElRadioButton>
            </ElRadioGroup>
            <div class="mt-4px text-12px text-[var(--el-text-color-secondary)] lh-18px">
              {{ form.price_mode === 'per_hour' ? $t('vnetPages.gear.perHourHint') : $t('vnetPages.gear.perUseHint') }}
            </div>
          </div>
        </ElFormItem>
        <ElFormItem :label="$t('vnetPages.gear.price')">
          <ElInputNumber
            v-bind="moneyInput"
            v-model="form.price"
            :min="0"
            :step="1000"
            :controls="false"
            style="width: 100%"
          />
        </ElFormItem>
        <ElFormItem :label="$t('vnetPages.gear.replacementValue')">
          <div class="w-full">
            <ElInputNumber
              v-bind="moneyInput"
              v-model="form.replacement_value"
              :min="0"
              :step="10000"
              :controls="false"
              style="width: 100%"
            />
            <div class="mt-4px text-12px text-[var(--el-text-color-secondary)] lh-18px">
              {{ $t('vnetPages.gear.replacementHint') }}
            </div>
          </div>
        </ElFormItem>
        <ElFormItem v-if="hasAuth('upload.file')" :label="$t('vnetPages.gear.photos')">
          <ImageUpload v-model="form.image_url" />
        </ElFormItem>
        <ElFormItem v-if="editingId" :label="$t('vnetPages.gear.typeOn')">
          <ElSwitch v-model="form.is_active" />
        </ElFormItem>
      </ElForm>
      <template #footer>
        <ElButton @click="visible = false">{{ $t('vnetPages.common.cancel') }}</ElButton>
        <ElButton type="primary" :loading="saving" @click="submit">{{ $t('vnetPages.common.save') }}</ElButton>
      </template>
    </ElDialog>
  </div>
</template>
