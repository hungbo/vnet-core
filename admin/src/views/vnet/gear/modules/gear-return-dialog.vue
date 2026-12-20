<script setup lang="ts">
// Nhận lại một món: tình trạng, tiền giờ, tiền đền. Máy chủ tính lại mọi con số; ở đây chỉ hiện trước.
import { computed, ref, watch } from 'vue';
import { ElMessage } from 'element-plus';
import { useI18n } from 'vue-i18n';
import client from '@/api/client';
import { useAuth } from '@/hooks/business/auth';
import { newIdempotencyKey } from '@/utils/idempotency';
import { formatPrice, moneyInput } from '@/utils/money';
import GearPhotos from './gear-photos.vue';
import { useGearText } from './gear-shared';

defineOptions({ name: 'GearReturnDialog' });

const props = defineProps<{ rentalId: string }>();
const emit = defineEmits<{ done: [rental: any] }>();
const visible = defineModel<boolean>('visible', { default: false });

const { t: $t } = useI18n();
const { hasAuth } = useAuth();
const { itemStatusText, priceText, minutesText, timeText } = useGearText();

const CONDITIONS = ['good', 'worn', 'broken', 'lost'];

const rental = ref<any>(null);
const loading = ref(false);
const saving = ref(false);
const form = ref({ condition: 'good', use_left_at: false, photos: [] as string[], note: '' });
// null: theo số máy tính ra. Có số: người có quyền đã sửa.
const rentalFee = ref<number | null>(null);
const damageFee = ref<number | null>(null);
let key = '';

const canWaive = computed(() => hasAuth('gear.waive'));
const hourly = computed(() => rental.value?.price_mode === 'per_hour');
const damaged = computed(() => ['broken', 'lost'].includes(form.value.condition));
const computedRental = computed(() => {
  if (!hourly.value) return 0;
  return form.value.use_left_at ? rental.value.fee_left : rental.value.fee_now;
});
const computedDamage = computed(() => (damaged.value ? rental.value?.replacement_value || 0 : 0));
const finalRental = computed(() => rentalFee.value ?? computedRental.value);
const finalDamage = computed(() => damageFee.value ?? computedDamage.value);
const reduced = computed(() => finalRental.value < computedRental.value || finalDamage.value < computedDamage.value);
const total = computed(() => finalRental.value + finalDamage.value + (rental.value?.unpaid || 0));

watch(visible, async v => {
  if (!v) return;
  rental.value = null;
  form.value = { condition: 'good', use_left_at: false, photos: [], note: '' };
  rentalFee.value = null;
  damageFee.value = null;
  key = newIdempotencyKey();
  loading.value = true;
  try {
    rental.value = await client.get(`/gear/rentals/${props.rentalId}`);
    // Khách đã rời máy mà quầy mới nhận đồ: mặc định không tính tiền quãng chờ.
    form.value.use_left_at = hourly.value && Boolean(rental.value.left_at);
  } catch (e: any) {
    ElMessage.error(e?.message || $t('vnetPages.common.error'));
    visible.value = false;
  } finally {
    loading.value = false;
  }
});

// Đổi cách tính hay tình trạng thì bỏ số đã sửa tay: giữ lại là giữ một số của lựa chọn cũ.
watch(
  () => form.value.use_left_at,
  () => {
    rentalFee.value = null;
  }
);
watch(
  () => form.value.condition,
  () => {
    damageFee.value = null;
  }
);

async function submit() {
  if (reduced.value && !form.value.note.trim()) {
    ElMessage.warning($t('vnetPages.gear.reasonRequired'));
    return;
  }
  saving.value = true;
  try {
    const body: any = { ...form.value, idempotency_key: key };
    // Chỉ gửi số tiền khi có sửa: nhân viên không có quyền giảm thì máy chủ từ chối mọi số khác.
    if (rentalFee.value !== null && rentalFee.value !== computedRental.value) body.rental_fee = rentalFee.value;
    if (damageFee.value !== null && damageFee.value !== computedDamage.value) body.damage_fee = damageFee.value;
    const res: any = await client.post(`/gear/rentals/${props.rentalId}/return`, body);
    ElMessage.success($t('vnetPages.gear.returned', { code: res.item_code }));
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
  <ElDialog v-model="visible" :title="$t('vnetPages.gear.returnTitle')" width="520px">
    <div v-loading="loading" class="min-h-160px">
      <ElForm v-if="rental" label-width="130px">
        <ElFormItem :label="$t('vnetPages.gear.item')">
          <div class="lh-22px">
            <strong>{{ rental.item_code }}</strong>
            · {{ rental.type_name }}
            <div class="text-13px text-[var(--el-text-color-secondary)]">
              {{ rental.member_name }}
              <template v-if="rental.machine_code">· {{ rental.machine_code }}</template>
              · {{ $t('vnetPages.gear.since') }} {{ timeText(rental.started_at) }}
            </div>
          </div>
        </ElFormItem>
        <ElFormItem :label="$t('vnetPages.gear.condition')">
          <ElRadioGroup v-model="form.condition">
            <ElRadioButton v-for="c in CONDITIONS" :key="c" :value="c">{{ itemStatusText(c) }}</ElRadioButton>
          </ElRadioGroup>
        </ElFormItem>
        <ElFormItem v-if="hourly && rental.left_at" :label="$t('vnetPages.gear.countUntil')">
          <ElRadioGroup v-model="form.use_left_at" class="!flex-col !items-start">
            <ElRadio :value="true">
              {{ $t('vnetPages.gear.untilLeft', { time: timeText(rental.left_at) }) }}
              ({{ minutesText(rental.left_minutes) }})
            </ElRadio>
            <ElRadio :value="false">{{ $t('vnetPages.gear.untilNow') }} ({{ minutesText(rental.minutes) }})</ElRadio>
          </ElRadioGroup>
        </ElFormItem>
        <ElFormItem :label="$t('vnetPages.gear.rentalFee')">
          <div v-if="hourly" class="w-full lh-22px">
            <ElInputNumber
              v-if="canWaive"
              v-bind="moneyInput"
              :model-value="finalRental"
              :min="0"
              :step="5000"
              :controls="false"
              style="width: 160px"
              @update:model-value="(v: any) => (rentalFee = v ?? null)"
            />
            <strong v-else>{{ formatPrice(finalRental) }}</strong>
            <div class="text-13px text-[var(--el-text-color-secondary)]">
              {{ priceText(rental.price_mode, rental.price) }} ·
              {{ minutesText(form.use_left_at ? rental.left_minutes : rental.minutes) }}
            </div>
          </div>
          <span v-else>
            {{ formatPrice(rental.rental_fee) }}
            <span class="text-13px text-[var(--el-text-color-secondary)]">
              {{ rental.unpaid ? $t('vnetPages.gear.notPaidYet') : $t('vnetPages.gear.settledAtHandover') }}
            </span>
          </span>
        </ElFormItem>
        <ElFormItem v-if="damaged || canWaive" :label="$t('vnetPages.gear.damageFee')">
          <ElInputNumber
            v-if="canWaive"
            v-bind="moneyInput"
            :model-value="finalDamage"
            :min="0"
            :step="10000"
            :controls="false"
            style="width: 160px"
            @update:model-value="(v: any) => (damageFee = v ?? null)"
          />
          <strong v-else>{{ formatPrice(finalDamage) }}</strong>
        </ElFormItem>
        <ElFormItem :label="$t('vnetPages.gear.photos')">
          <GearPhotos v-model="form.photos" />
        </ElFormItem>
        <ElFormItem :label="$t('vnetPages.gear.note')">
          <ElInput
            v-model="form.note"
            type="textarea"
            :rows="2"
            :placeholder="reduced ? $t('vnetPages.gear.reasonRequired') : ''"
          />
        </ElFormItem>
        <ElFormItem :label="$t('vnetPages.gear.toPay')">
          <strong class="text-18px" :class="{ 'text-[var(--el-color-danger)]': total > 0 }">
            {{ formatPrice(total) }}
          </strong>
        </ElFormItem>
      </ElForm>
    </div>
    <template #footer>
      <ElButton @click="visible = false">{{ $t('vnetPages.common.cancel') }}</ElButton>
      <ElButton type="primary" :loading="saving" :disabled="!rental" @click="submit">
        {{ $t('vnetPages.gear.returnConfirm') }}
      </ElButton>
    </template>
  </ElDialog>
</template>
