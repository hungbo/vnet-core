<script setup lang="ts">
// Giao một món cho một hội viên. Ô khách hiện sẵn người đang ngồi máy; gõ thì tìm thêm trong hội viên.
import { computed, ref, watch } from 'vue';
import { ElMessage } from 'element-plus';
import { useI18n } from 'vue-i18n';
import client from '@/api/client';
import { newIdempotencyKey } from '@/utils/idempotency';
import { formatPrice } from '@/utils/money';
import { useGearText } from './gear-shared';

defineOptions({ name: 'GearHandoverDialog' });

const emit = defineEmits<{ done: [rental: any] }>();
const visible = defineModel<boolean>('visible', { default: false });

const { t: $t } = useI18n();
const { itemStatusText, itemStatusTag, priceText } = useGearText();

const form = ref({ member_id: '', item_id: '', note: '' });
const saving = ref(false);
const items = ref<any[]>([]);
const sessions = ref<any[]>([]);
const found = ref<any[]>([]);
const query = ref('');
const searching = ref(false);
let key = '';

const available = computed(() => items.value.filter(i => i.available));
const item = computed(() => items.value.find(i => i.id === form.value.item_id));

const khongDau = (s: string) =>
  s
    .normalize('NFD')
    .replace(/[\u0300-\u036F]/g, '')
    .replace(/đ/g, 'd')
    .replace(/Đ/g, 'D')
    .toLowerCase();

const playing = computed(() => {
  const q = khongDau(query.value.trim());
  return sessions.value
    .filter(s => s.member_id && (!q || khongDau(`${s.machine_code} ${s.member_name}`).includes(q)))
    .sort((a, b) => String(a.machine_code).localeCompare(String(b.machine_code)));
});
const others = computed(() => found.value.filter(m => !sessions.value.some(s => s.member_id === m.id)));

async function searchMembers(q: string) {
  query.value = q;
  if (!q.trim()) {
    found.value = [];
    return;
  }
  searching.value = true;
  try {
    const res: any = await client.get('/members', { params: { page: 1, page_size: 20, search: q } });
    // Gõ tiếp trong lúc chờ thì bỏ kết quả của chữ cũ.
    if (q === query.value) found.value = res?.items || [];
  } catch {
    found.value = [];
  } finally {
    searching.value = false;
  }
}

watch(visible, async v => {
  if (!v) return;
  form.value = { member_id: '', item_id: '', note: '' };
  query.value = '';
  found.value = [];
  key = newIdempotencyKey();
  const [i, s]: any[] = await Promise.all([
    client.get('/gear/items').catch((e: any) => {
      ElMessage.error(e?.message || $t('vnetPages.common.error'));
      return [];
    }),
    // Thiếu quyền xem phiên thì vẫn giao được bằng cách tìm hội viên.
    client.get('/sessions/active').catch(() => [])
  ]);
  items.value = i || [];
  sessions.value = Array.isArray(s) ? s : s?.items || [];
});

async function submit() {
  if (!form.value.member_id || !form.value.item_id) {
    ElMessage.warning($t('vnetPages.gear.pickBoth'));
    return;
  }
  saving.value = true;
  try {
    const res: any = await client.post('/gear/rentals', { ...form.value, idempotency_key: key });
    ElMessage.success($t('vnetPages.gear.handedOver', { code: res.item_code, name: res.member_name }));
    visible.value = false;
    emit('done', res);
  } catch (e: any) {
    ElMessage.error(e?.message || $t('vnetPages.common.error'));
  } finally {
    saving.value = false;
  }
}
</script>

<template>
  <ElDialog v-model="visible" :title="$t('vnetPages.gear.handover')" width="500px">
    <ElForm label-width="110px">
      <ElFormItem :label="$t('vnetPages.gear.member')">
        <ElSelect
          v-model="form.member_id"
          filterable
          remote
          :remote-method="searchMembers"
          :loading="searching"
          :placeholder="$t('vnetPages.gear.memberPlaceholder')"
          style="width: 100%"
        >
          <ElOptionGroup v-if="playing.length" :label="$t('vnetPages.gear.playing')">
            <ElOption
              v-for="s in playing"
              :key="s.member_id"
              :label="`${s.machine_code} · ${s.member_name}`"
              :value="s.member_id"
            />
          </ElOptionGroup>
          <ElOptionGroup v-if="others.length" :label="$t('vnetPages.gear.notPlaying')">
            <ElOption
              v-for="m in others"
              :key="m.id"
              :label="[m.full_name || m.username, m.phone].filter(Boolean).join(' · ')"
              :value="m.id"
            />
          </ElOptionGroup>
        </ElSelect>
      </ElFormItem>
      <ElFormItem :label="$t('vnetPages.gear.item')">
        <ElSelect
          v-model="form.item_id"
          filterable
          :placeholder="$t('vnetPages.gear.itemPlaceholder')"
          :no-data-text="$t('vnetPages.gear.noneAvailable')"
          style="width: 100%"
        >
          <ElOption v-for="i in available" :key="i.id" :label="`${i.code} · ${i.type_name}`" :value="i.id" />
        </ElSelect>
      </ElFormItem>
      <ElFormItem v-if="item" :label="$t('vnetPages.gear.price')">
        <div class="lh-22px">
          <strong>{{ priceText(item.price_mode, item.price) }}</strong>
          <ElTag :type="itemStatusTag(item.status)" size="small" class="ml-8px">
            {{ itemStatusText(item.status) }}
          </ElTag>
          <div class="text-13px text-[var(--el-text-color-secondary)]">
            {{ $t('vnetPages.gear.replacementValue') }}: {{ formatPrice(item.replacement_value) }}
          </div>
          <div v-if="item.notes" class="text-13px text-[var(--el-color-warning)]">{{ item.notes }}</div>
        </div>
      </ElFormItem>
      <ElFormItem :label="$t('vnetPages.gear.note')">
        <ElInput v-model="form.note" type="textarea" :rows="2" />
      </ElFormItem>
    </ElForm>
    <template #footer>
      <ElButton @click="visible = false">{{ $t('vnetPages.common.cancel') }}</ElButton>
      <ElButton type="primary" :loading="saving" @click="submit">{{ $t('vnetPages.gear.handoverConfirm') }}</ElButton>
    </template>
  </ElDialog>
</template>
