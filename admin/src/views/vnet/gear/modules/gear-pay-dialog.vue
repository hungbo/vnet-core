<script setup lang="ts">
// Thu tiền các đơn gear còn chờ của một lượt thuê. Cùng API với nút Thanh toán ở trang Đơn hàng.
import { computed, ref, watch } from 'vue';
import { ElMessage } from 'element-plus';
import { useI18n } from 'vue-i18n';
import client from '@/api/client';
import { usePaymentMethods } from '@/hooks/business/payment-methods';
import { formatPrice } from '@/utils/money';
import { unpaidOrders } from './gear-shared';

defineOptions({ name: 'GearPayDialog' });

const props = defineProps<{ rental: any }>();
const emit = defineEmits<{ paid: [] }>();
const visible = defineModel<boolean>('visible', { default: false });

const { t: $t } = useI18n();
const { enabledMethods } = usePaymentMethods();

const method = ref('cash');
const reference = ref('');
const paying = ref(false);

const orders = computed(() => (props.rental ? unpaidOrders(props.rental) : []));
const total = computed(() => orders.value.reduce((sum, o) => sum + o.amount, 0));

watch(visible, v => {
  if (!v) return;
  method.value = 'cash';
  reference.value = '';
});

async function submit() {
  paying.value = true;
  try {
    // Lần lượt từng đơn: đơn đầu trừ số dư xong thì đơn sau mới biết còn đủ hay không.
    for (const o of orders.value) {
      // eslint-disable-next-line no-await-in-loop
      await client.post(`/orders/${o.id}/pay`, {
        payment_method: method.value,
        amount: o.amount,
        reference_code: reference.value
      });
    }
    ElMessage.success($t('vnetPages.orders.messages.paymentSuccess'));
    visible.value = false;
  } catch (e: any) {
    ElMessage.error(e?.message || $t('vnetPages.common.error'));
  } finally {
    paying.value = false;
    emit('paid');
  }
}
</script>

<template>
  <ElDialog v-model="visible" :title="$t('vnetPages.gear.payTitle')" width="440px" append-to-body>
    <ElForm label-width="130px">
      <ElFormItem :label="$t('vnetPages.gear.member')">
        <span>
          {{ rental?.member_name }}
          <template v-if="rental?.machine_code">· {{ rental.machine_code }}</template>
        </span>
      </ElFormItem>
      <ElFormItem :label="$t('vnetPages.gear.item')">{{ rental?.item_code }} · {{ rental?.type_name }}</ElFormItem>
      <ElFormItem :label="$t('vnetPages.orders.payAmount')">
        <div>
          <strong class="text-18px">{{ formatPrice(total) }}</strong>
          <div v-if="orders.length > 1" class="text-12px text-[var(--el-text-color-secondary)]">
            {{ orders.map(o => `${o.code}: ${formatPrice(o.amount)}`).join(', ') }}
          </div>
        </div>
      </ElFormItem>
      <ElFormItem :label="$t('vnetPages.orders.payMethod')">
        <ElSelect v-model="method" style="width: 100%">
          <ElOption v-for="m in enabledMethods" :key="m.code" :label="m.name" :value="m.code" />
          <ElOption :label="$t('vnetPages.orders.payBalance')" value="balance" />
        </ElSelect>
      </ElFormItem>
      <ElFormItem v-if="method !== 'cash' && method !== 'balance'" :label="$t('vnetPages.orders.payReference')">
        <ElInput v-model="reference" />
      </ElFormItem>
    </ElForm>
    <template #footer>
      <ElButton @click="visible = false">{{ $t('vnetPages.gear.payLater') }}</ElButton>
      <ElButton type="primary" :loading="paying" :disabled="!orders.length" @click="submit">
        {{ $t('vnetPages.orders.pay') }}
      </ElButton>
    </template>
  </ElDialog>
</template>
