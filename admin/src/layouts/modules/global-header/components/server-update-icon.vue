<script setup lang="ts">
import { computed } from 'vue';
import { useI18n } from 'vue-i18n';
import { useServerUpdate } from '@/hooks/business/server-update';
import { useRouterPush } from '@/hooks/common/router';

defineOptions({ name: 'ServerUpdateIcon' });

const { t: $t } = useI18n();
const { status, canView, watchServerUpdate } = useServerUpdate();
const { routerPushByKey } = useRouterPush();

watchServerUpdate();

const version = computed(() => (canView() ? status.value?.available?.version : undefined));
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
