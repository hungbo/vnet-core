<script setup lang="ts">
import { computed, onBeforeUnmount, onMounted, watch } from 'vue';
import { ElNotification } from 'element-plus';
import type { NotificationHandle } from 'element-plus';
import { useI18n } from 'vue-i18n';
import { useWebSocketStore } from '@/store/modules/ws';
import { useAppStore } from '@/store/modules/app';
import { useServerUpdate } from '@/hooks/business/server-update';
import { useRouterPush } from '@/hooks/common/router';

defineOptions({ name: 'ServerUpdateIcon' });

const { t: $t } = useI18n();
const { status, canView, watchServerUpdate } = useServerUpdate();
const { routerPushByKey } = useRouterPush();
const wsStore = useWebSocketStore();
const appStore = useAppStore();

watchServerUpdate();

const version = computed(() => (canView() ? status.value?.available?.version : undefined));

let notice: NotificationHandle | null = null;

// Mọi quầy đều nhận, kể cả nhân viên không thấy nút cập nhật: vài giây tới mọi thao tác của họ sẽ báo lỗi mạng.
function onRestarting() {
  notice?.close();
  notice = ElNotification({
    type: 'warning',
    // Điện thoại: ở trên thì che mất khung tiến độ của chính trang cập nhật.
    position: appStore.isMobile ? 'bottom-right' : 'top-right',
    title: $t('vnetPages.serverUpdate.restartingTitle'),
    message: $t('vnetPages.serverUpdate.restartingBody'),
    // Lượt xấu nhất khoảng 95 giây. Bình thường nó đóng ngay khi nối lại được, ở dưới.
    duration: 120000
  });
}

watch(
  () => wsStore.connected,
  connected => {
    if (connected) notice?.close();
  }
);

onMounted(() => wsStore.on('server:restarting', onRestarting));
onBeforeUnmount(() => wsStore.off('server:restarting', onRestarting));
</script>

<template>
  <ElBadge v-if="version" is-dot :offset="[-12, 8]" class="flex-center">
    <ButtonIcon
      icon="carbon:upgrade"
      :tooltip-content="$t('vnetPages.serverUpdate.newVersion', { version })"
      @click="routerPushByKey('vnet_app-updates')"
    />
  </ElBadge>
</template>
