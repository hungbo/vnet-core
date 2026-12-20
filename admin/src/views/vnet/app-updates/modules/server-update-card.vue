<script setup lang="ts">
import { computed, ref, watch } from 'vue';
import { ElMessage } from 'element-plus';
import dayjs from 'dayjs';
import { useI18n } from 'vue-i18n';
import { useAuth } from '@/hooks/business/auth';
import { useServerUpdate } from '@/hooks/business/server-update';

const { t: $t } = useI18n();
const { hasAuth } = useAuth();
const { status, restartTimedOut, check, install, waitForRestart } = useServerUpdate();

const checking = ref(false);
const confirming = ref(false);
const starting = ref(false);

const available = computed(() => status.value?.available ?? null);
const job = computed(() => status.value?.job ?? null);
const running = computed(() => Boolean(job.value) && job.value?.phase !== 'failed');
const last = computed(() => status.value?.last ?? null);
const canInstall = computed(
  () => Boolean(status.value?.can_install) && !available.value?.needs_installer && hasAuth('server_update.install')
);

const megabytes = (bytes: number) => `${Math.round(bytes / 1024 / 1024)} MB`;
const percent = computed(() => {
  const j = job.value;
  return j?.phase === 'downloading' && j.total > 0 ? Math.min(100, Math.floor((j.done / j.total) * 100)) : 0;
});

// Kết quả lượt trước chỉ là cảnh báo khi bản đó vẫn chưa vào được. Cài lại thành công rồi thì thôi nhắc.
const lastFailed = computed(() => last.value !== null && last.value.result !== 'done' && !running.value);

watch(
  () => job.value?.phase,
  phase => {
    if (phase === 'restarting' && job.value) waitForRestart(job.value.version);
  },
  { immediate: true }
);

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

async function handleInstall() {
  if (!available.value) return;
  starting.value = true;
  try {
    await install(available.value.version);
    confirming.value = false;
  } catch (e: any) {
    ElMessage.error(e?.message || $t('vnetPages.common.error'));
  } finally {
    starting.value = false;
  }
}
</script>

<template>
  <ElCard v-if="status" class="server-update">
    <div class="flex flex-wrap items-center gap-x-16px gap-y-8px">
      <div class="min-w-220px flex-1">
        <div class="text-16px font-medium">
          {{ $t('vnetPages.serverUpdate.title') }} {{ status.current }}
          <template v-if="available">→ {{ available.version }}</template>
        </div>
        <div class="mt-4px text-13px text-gray-500">
          <template v-if="status.blocked">{{ $t(`vnetPages.serverUpdate.${status.blocked}`) }}</template>
          <template v-else-if="available">
            {{ $t('vnetPages.serverUpdate.size', { size: megabytes(available.size) }) }} ·
            {{
              $t('vnetPages.serverUpdate.publishedAt', { time: dayjs(available.signed_at).format('DD/MM/YYYY HH:mm') })
            }}
          </template>
          <template v-else-if="status.checked_at && !status.check_error">
            {{ $t('vnetPages.serverUpdate.upToDate') }} ·
            {{ $t('vnetPages.serverUpdate.checkedAt', { time: dayjs(status.checked_at).format('DD/MM HH:mm') }) }}
          </template>
        </div>
        <div v-if="last?.result === 'done'" class="mt-4px text-13px text-gray-500">
          {{
            $t('vnetPages.serverUpdate.lastDone', {
              from: last.from,
              to: last.to,
              time: dayjs(last.finished_at).format('DD/MM/YYYY HH:mm')
            })
          }}
        </div>
      </div>
      <ElButton v-if="!status.blocked && !running" :loading="checking" @click="handleCheck">
        {{ $t('vnetPages.serverUpdate.check') }}
      </ElButton>
      <ElButton v-if="available && canInstall && !running" type="primary" @click="confirming = true">
        {{ $t('vnetPages.serverUpdate.install') }}
      </ElButton>
    </div>

    <ElAlert
      v-if="restartTimedOut"
      class="mt-12px"
      type="error"
      show-icon
      :closable="false"
      :title="$t('vnetPages.serverUpdate.timedOut')"
      :description="$t('vnetPages.serverUpdate.timedOutHint')"
    />
    <div v-else-if="running && job" class="mt-12px">
      <div class="text-14px">
        {{ $t(`vnetPages.serverUpdate.phase_${job.phase}`, { version: job.version }) }}
      </div>
      <ElProgress
        class="mt-8px"
        :percentage="job.phase === 'downloading' ? percent : 100"
        :indeterminate="job.phase !== 'downloading'"
        :show-text="job.phase === 'downloading'"
        :duration="3"
      />
      <div class="mt-8px text-13px text-gray-500">{{ $t('vnetPages.serverUpdate.keepOpen') }}</div>
    </div>
    <ElAlert
      v-else-if="job?.phase === 'failed'"
      class="mt-12px"
      type="error"
      show-icon
      :closable="false"
      :title="$t('vnetPages.serverUpdate.failedUntouched', { version: job.version })"
      :description="job.error"
    />
    <ElAlert
      v-else-if="lastFailed && last"
      class="mt-12px"
      type="error"
      show-icon
      :closable="false"
      :title="
        $t(`vnetPages.serverUpdate.result_${last.result}`, {
          from: last.from,
          to: last.to,
          time: dayjs(last.finished_at).format('DD/MM/YYYY HH:mm')
        })
      "
      :description="last.error"
    />
    <ElAlert
      v-if="status.check_error && !running"
      class="mt-12px"
      type="warning"
      show-icon
      :closable="false"
      :title="$t('vnetPages.serverUpdate.checkFailed')"
      :description="status.check_error"
    />

    <template v-if="available && !running">
      <div class="mt-12px text-13px font-medium">{{ $t('vnetPages.serverUpdate.whatsNew') }}</div>
      <div class="notes mt-4px text-13px">{{ available.notes || $t('vnetPages.serverUpdate.noNotes') }}</div>
      <ElAlert
        v-if="!canInstall"
        class="mt-12px"
        type="warning"
        show-icon
        :closable="false"
        :title="
          available.needs_installer || !status.can_install
            ? $t('vnetPages.serverUpdate.needsInstaller')
            : $t('vnetPages.serverUpdate.noPermission')
        "
      />
      <div class="mt-12px">
        <ElLink type="primary" :href="available.page_url" target="_blank" rel="noopener noreferrer">
          {{ $t('vnetPages.serverUpdate.releasePage') }}
        </ElLink>
      </div>
    </template>

    <ElDialog
      v-if="available"
      v-model="confirming"
      :title="$t('vnetPages.serverUpdate.confirmTitle', { version: available.version })"
      width="520px"
      append-to-body
    >
      <p class="m-0">{{ $t('vnetPages.serverUpdate.confirmBody') }}</p>
      <p v-if="status.impact?.active_sessions" class="mb-0 mt-12px">
        {{ $t('vnetPages.serverUpdate.confirmSessions', { count: status.impact.active_sessions }) }}
      </p>
      <p v-if="status.impact?.downloading_games.length" class="mb-0 mt-12px">
        {{ $t('vnetPages.serverUpdate.confirmGames', { games: status.impact.downloading_games.join(', ') }) }}
      </p>
      <template #footer>
        <ElButton @click="confirming = false">{{ $t('vnetPages.common.cancel') }}</ElButton>
        <ElButton type="primary" :loading="starting" @click="handleInstall">
          {{ $t('vnetPages.serverUpdate.install') }}
        </ElButton>
      </template>
    </ElDialog>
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
