<script setup lang="ts">
import { computed, ref } from 'vue';
import { ElMessage } from 'element-plus';
import dayjs from 'dayjs';
import { useI18n } from 'vue-i18n';
import { useServerUpdate } from '@/hooks/business/server-update';

const { t: $t } = useI18n();
const { status, check } = useServerUpdate();

const checking = ref(false);
const available = computed(() => status.value?.available ?? null);
const sizeText = computed(() => (available.value ? `${Math.round(available.value.size / 1024 / 1024)} MB` : ''));

async function handleCheck() {
  checking.value = true;
  try {
    await check();
    if (!available.value) ElMessage.success($t('vnetPages.serverUpdate.upToDate'));
  } catch (e: any) {
    ElMessage.error(e?.message || $t('vnetPages.common.error'));
  } finally {
    checking.value = false;
  }
}
</script>

<template>
  <ElCard v-if="status" class="server-update">
    <div class="flex flex-wrap items-center gap-x-16px gap-y-8px">
      <div class="min-w-0 flex-1">
        <div class="text-16px font-medium">
          {{ $t('vnetPages.serverUpdate.title') }} {{ status.current }}
          <template v-if="available">→ {{ available.version }}</template>
        </div>
        <div class="mt-4px text-13px text-gray-500">
          <template v-if="status.blocked">{{ $t(`vnetPages.serverUpdate.${status.blocked}`) }}</template>
          <template v-else-if="available">
            {{ $t('vnetPages.serverUpdate.size', { size: sizeText }) }} ·
            {{
              $t('vnetPages.serverUpdate.publishedAt', {
                time: dayjs(available.published_at).format('DD/MM/YYYY HH:mm')
              })
            }}
          </template>
          <template v-else-if="status.checked_at && !status.check_error">
            {{ $t('vnetPages.serverUpdate.upToDate') }} ·
            {{ $t('vnetPages.serverUpdate.checkedAt', { time: dayjs(status.checked_at).format('DD/MM HH:mm') }) }}
          </template>
        </div>
      </div>
      <ElButton v-if="!status.blocked" :loading="checking" @click="handleCheck">
        {{ $t('vnetPages.serverUpdate.check') }}
      </ElButton>
    </div>

    <ElAlert
      v-if="status.check_error"
      class="mt-12px"
      type="warning"
      show-icon
      :closable="false"
      :title="$t('vnetPages.serverUpdate.checkFailed')"
      :description="status.check_error"
    />

    <template v-if="available">
      <div class="mt-12px text-13px font-medium">{{ $t('vnetPages.serverUpdate.whatsNew') }}</div>
      <div class="notes mt-4px text-13px">{{ available.notes || $t('vnetPages.serverUpdate.noNotes') }}</div>
      <ElAlert
        v-if="available.needs_installer"
        class="mt-12px"
        type="warning"
        show-icon
        :closable="false"
        :title="$t('vnetPages.serverUpdate.needsInstaller')"
      />
      <div class="mt-12px flex flex-wrap gap-8px">
        <a v-if="available.setup_url" :href="available.setup_url" target="_blank" rel="noopener noreferrer">
          <ElButton type="primary">{{ $t('vnetPages.serverUpdate.downloadSetup') }}</ElButton>
        </a>
        <a :href="available.page_url" target="_blank" rel="noopener noreferrer">
          <ElButton>{{ $t('vnetPages.serverUpdate.releasePage') }}</ElButton>
        </a>
      </div>
    </template>
  </ElCard>
</template>

<style scoped>
/* Khung này đứng trên bảng trong .page-fill (cột flex): không được co lại khi màn hình thấp. */
.server-update {
  flex-shrink: 0;
}

/* Lời nhắn của bản phát hành là chữ trơn nhiều dòng: giữ xuống dòng, không dựng thành HTML. */
.notes {
  max-height: 180px;
  overflow: auto;
  white-space: pre-wrap;
  overflow-wrap: anywhere;
}
</style>
