<script setup lang="ts">
// Thanh toán QR đang dùng được không, và hỏng ở khâu nào: cài đặt của quán, đường tới
// Hub, hay ThueAPI. Dùng ở Cài đặt, Tiền vào và Bảng điều khiển.
import type { QRStatus } from '@/hooks/business/qr-status';

defineOptions({ name: 'QrStatusAlert' });

// brokenOnly: chỉ hiện khi quán đang bật QR mà không tạo mã được.
defineProps<{ status: QRStatus | null; brokenOnly?: boolean }>();
</script>

<template>
  <ElAlert
    v-if="status?.enabled && status.reason"
    type="error"
    :closable="false"
    show-icon
    :title="$t('vnetPages.qrPay.statusBroken')"
    :description="$t(`vnetPages.qrPay.reasons.${status.reason}`)"
  />
  <ElAlert
    v-else-if="status && !brokenOnly"
    :type="status.ready ? 'success' : 'info'"
    :closable="false"
    show-icon
    :title="$t(status.ready ? 'vnetPages.qrPay.statusReady' : 'vnetPages.qrPay.reasons.off')"
    :description="status.ready && !status.bank_checked ? $t('vnetPages.qrPay.statusHubOnly') : ''"
  />
</template>
