<script setup lang="ts">
// Thuê gear: Đang thuê · Lịch sử · Từng món · Loại và giá. Mở thẳng một tab bằng ?tab=..., kèm
// ?machine_id=... để xem lịch sử của một máy (menu Khác ở trang Máy trạm).
import { nextTick, ref, watch } from 'vue';
import { useRoute } from 'vue-router';
import GearActive from './modules/gear-active.vue';
import GearHistory from './modules/gear-history.vue';
import GearItems from './modules/gear-items.vue';
import GearTypes from './modules/gear-types.vue';

const TABS = ['active', 'history', 'items', 'types'];

const route = useRoute();
const tab = ref('active');
const machineId = ref('');
const item = ref({ id: '', code: '' });
const typesRef = ref<InstanceType<typeof GearTypes> | null>(null);

watch(
  () => [route.query.tab, route.query.machine_id],
  ([t, m]) => {
    if (route.name !== 'vnet_gear') return;
    if (TABS.includes(String(t))) tab.value = String(t);
    machineId.value = m ? String(m) : '';
  },
  { immediate: true }
);

function showHistory(i: { id: string; code: string }) {
  item.value = i;
  machineId.value = '';
  tab.value = 'history';
}

async function addType() {
  tab.value = 'types';
  await nextTick();
  typesRef.value?.openAdd();
}
</script>

<template>
  <div class="page-fill">
    <ElCard class="fill-card">
      <ElTabs v-model="tab">
        <ElTabPane name="active" :label="$t('vnetPages.gear.tabActive')" />
        <ElTabPane name="history" :label="$t('vnetPages.gear.tabHistory')" />
        <ElTabPane name="items" :label="$t('vnetPages.gear.tabItems')" />
        <ElTabPane name="types" :label="$t('vnetPages.gear.tabTypes')" />
      </ElTabs>
      <GearActive v-if="tab === 'active'" />
      <GearHistory
        v-else-if="tab === 'history'"
        :machine-id="machineId"
        :item-id="item.id"
        :item-code="item.code"
        @clear-item="item = { id: '', code: '' }"
      />
      <GearItems v-else-if="tab === 'items'" @history="showHistory" @add-type="addType" />
      <GearTypes v-else ref="typesRef" />
    </ElCard>
  </div>
</template>

<style scoped>
/* Mỗi tab chiếm hết phần còn lại của thẻ để bảng cuộn bên trong (xem page-fill.css). */
@media (min-width: 640px) {
  :deep(.gear-tab) {
    display: flex;
    flex: 1;
    flex-direction: column;
    min-height: 0;
  }
}

/* Bốn tab vừa một hàng trên màn 375px, không phải bấm mũi tên mới thấy tab cuối. */
@media (max-width: 639.98px) {
  :deep(.el-tabs__item) {
    padding: 0 8px;
    font-size: 13px;
  }

  /* Ô lọc có bề rộng cố định cho màn lớn; ở đây cho co giãn để hai ô chọn nằm chung một hàng. */
  :deep(.gear-filters .el-select) {
    flex: 1 1 130px;
    width: auto !important;
  }

  :deep(.gear-filters > .el-input) {
    flex: 1 1 200px;
    width: auto !important;
  }
}
</style>
