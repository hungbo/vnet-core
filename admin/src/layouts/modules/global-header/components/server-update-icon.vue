<script setup lang="ts">
import { computed, onBeforeUnmount, onMounted } from 'vue';
import { ElNotification } from 'element-plus';
import { useI18n } from 'vue-i18n';
import { useWebSocketStore } from '@/store/modules/ws';
import { useServerUpdate } from '@/hooks/business/server-update';
import { useRouterPush } from '@/hooks/common/router';

defineOptions({ name: 'ServerUpdateIcon' });

const { t: $t } = useI18n();
const { status, canView, watchServerUpdate } = useServerUpdate();
const { routerPushByKey } = useRouterPush();
const wsStore = useWebSocketStore();

watchServerUpdate();

const version = computed(() => (canView() ? status.value?.available?.version : undefined));

// Mọi quầy đều nhận, kể cả nhân viên không thấy nút cập nhật: vài giây tới mọi thao tác của họ sẽ báo lỗi mạng.
function onRestarting() {
  ElNotification({
    type: 'warning',
    title: $t('vnetPages.serverUpdate.restartingTitle'),
    message: $t('vnetPages.serverUpdate.restartingBody'),
    duration: 20000
  });
}

onMounted(() => wsStore.on('server:restarting', onRestarting));
onBeforeUnmount(() => wsStore.off('server:restarting', onRestarting));
</script>

<template>
  <ElBadge v-if="version" is-dot class="flex-center">
    <ButtonIcon
      icon="carbon:upgrade"
      :tooltip-content="$t('vnetPages.serverUpdate.newVersion', { version })"
      @click="routerPushByKey('vnet_app-updates')"
    />
  </ElBadge>
</template>
