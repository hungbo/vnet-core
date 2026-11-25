<script setup lang="ts">
// Nút điều khiển một máy trạm: menu Khác (bật máy qua Wake-on-LAN, điều khiển
// từ xa, chụp màn hình, tiến trình, nhắn tin với hội viên, thông báo lên màn hình,
// khởi động lại, tắt máy). Chặn ứng dụng
// không nằm ở đây: nó là cài đặt chung cho mọi máy (Cài đặt > Máy trạm),
// kèm các hộp thoại của chúng. Dùng chung cho trang Máy và bảng "Máy đang hoạt
// động" ở Bảng điều khiển — hai bản chép là hai chỗ để lệch nhau.
//
// Danh sách lệnh phải khớp remoteActions bên backend
// (internal/service/machine.go). Backend trả 409 khi máy chưa kết nối, nên
// "đã gửi lệnh" ở đây nghĩa là máy thật sự đã nhận.
import { computed, onBeforeUnmount, onMounted, ref } from 'vue';
import { ElMessage, ElMessageBox, ElNotification } from 'element-plus';
import dayjs from 'dayjs';
import { useI18n } from 'vue-i18n';
import client from '@/api/client';
import { useWebSocketStore } from '@/store/modules/ws';
import { openChatWithMember } from '@/hooks/chat/chatState';
import { useAuth } from '@/hooks/business/auth';
import RemoteDesktopModal from './remote-desktop-modal.vue';

defineOptions({ name: 'MachineRemoteActions' });

// memberId: hội viên đang ngồi máy (từ phiên đang mở). Không có thì không nhắn tin được.
// extraItems: mục riêng của trang đặt lên đầu menu (trang Máy thêm "Phần cứng");
// chọn chúng thì component chỉ phát sự kiện command, trang tự xử lý.
const props = defineProps<{
  machine: { id: string; machine_code: string };
  memberId?: string | null;
  extraItems?: { command: string; label: string }[];
}>();
const emit = defineEmits<{ command: [command: string] }>();

const { t: $t } = useI18n();
const { hasAuth } = useAuth();

// Mỗi mục ứng với một API và một quyền của backend; thiếu quyền thì ẩn mục chứ
// không để nhân viên bấm rồi nhận 403. Mục cùng nhóm đứng liền nhau, giữa các
// nhóm có vạch ngăn — tính trên các mục CÒN HIỆN, để không có vạch thừa.
//   machines.remote          POST /machines/:id/wake, /machines/:id/remote/:action
//   machines.remote_desktop  GET  /machines/:id/remote-desktop
//   (nhắn tin)               /chat/rooms — mọi nhân viên
const menuItems = computed(() => {
  const remote = hasAuth('machines.remote');
  const items = [
    ...(props.extraItems || []).map(x => ({ ...x, group: 'page', show: true })),
    { command: 'wake', label: $t('vnetPages.machines.remote.wake'), group: 'power-on', show: remote },
    {
      command: 'remote-desktop',
      label: $t('vnetPages.machines.remote.remoteDesktop'),
      group: 'view',
      show: hasAuth('machines.remote_desktop')
    },
    { command: 'screenshot', label: $t('vnetPages.machines.remote.screenshot'), group: 'view', show: remote },
    { command: 'processes', label: $t('vnetPages.machines.remote.processes'), group: 'view', show: remote },
    { command: 'chat', label: $t('vnetPages.machines.remote.chat'), group: 'talk', show: true },
    { command: 'message', label: $t('vnetPages.machines.remote.message'), group: 'talk', show: remote },
    { command: 'restart', label: $t('vnetPages.machines.remote.restart'), group: 'power', show: remote },
    { command: 'shutdown', label: $t('vnetPages.machines.remote.shutdown'), group: 'power', show: remote }
  ].filter(x => x.show);
  return items.map((x, i) => ({ ...x, divided: i > 0 && items[i - 1].group !== x.group }));
});
const wsStore = useWebSocketStore();

async function sendRemote(action: string, payload?: Record<string, unknown>) {
  const row = props.machine;
  try {
    await client.post(`/machines/${row.id}/remote/${action}`, payload ?? {});
    ElNotification({
      type: 'success',
      title: $t('vnetPages.common.success'),
      message: $t('vnetPages.machines.remote.sent', { code: row.machine_code })
    });
  } catch (e: any) {
    // 409 = máy chưa kết nối. Phân biệt rõ với lỗi thật để nhân viên không đi
    // tìm sự cố trong khi máy chỉ đang tắt.
    const offline = e?.status === 409;
    ElMessage({
      type: offline ? 'warning' : 'error',
      message: offline
        ? $t('vnetPages.machines.remote.offline', { code: row.machine_code })
        : e?.message || $t('vnetPages.common.error')
    });
  }
}

const rdVisible = ref(false);

// Bật máy không đi qua WebSocket như các lệnh khác — máy đang tắt thì không có
// kết nối nào. Máy chủ phát magic packet ra mạng LAN (POST /machines/:id/wake).
async function handleWake() {
  const code = props.machine.machine_code;
  try {
    await ElMessageBox.confirm($t('vnetPages.machines.remote.wakeConfirm', { code }), $t('vnetPages.common.confirm'), {
      type: 'info'
    });
  } catch {
    return;
  }
  try {
    await client.post(`/machines/${props.machine.id}/wake`);
    ElNotification({
      type: 'success',
      title: $t('vnetPages.common.success'),
      message: $t('vnetPages.machines.remote.wakeSent', { code })
    });
  } catch (e: any) {
    ElMessage({ type: e?.status === 409 ? 'warning' : 'error', message: e?.message || $t('vnetPages.common.error') });
  }
}

function handleRemoteCommand(cmd: string) {
  if (props.extraItems?.some(x => x.command === cmd)) {
    emit('command', cmd);
    return undefined;
  }
  if (cmd === 'wake') return handleWake();
  if (cmd === 'remote-desktop') {
    rdVisible.value = true;
    return undefined;
  }
  if (cmd === 'screenshot') return handleScreenshot();
  if (cmd === 'processes') return handleProcesses();
  if (cmd === 'chat') return handleChat();
  if (cmd === 'message') return handleMessage();
  return handlePower(cmd as 'shutdown' | 'restart');
}

async function handlePower(action: 'shutdown' | 'restart') {
  try {
    // confirmAction đã có sẵn trong locale từ trước: 'Thực hiện "{action}" trên máy {code}?'
    await ElMessageBox.confirm(
      $t('vnetPages.machines.remote.confirmAction', {
        action: $t(`vnetPages.machines.remote.${action}`),
        code: props.machine.machine_code
      }),
      $t('vnetPages.common.confirm'),
      { type: 'warning' }
    );
  } catch {
    return;
  }
  await sendRemote(action);
}

// Nhắn tin: cuộc trò chuyện hai chiều với hội viên trong khung chat của trang quản
// trị (khách trả lời từ máy trạm). Khác "Thông báo" ngay dưới.
async function handleChat() {
  if (!props.memberId) {
    ElMessage.warning($t('vnetPages.machines.remote.chatNoMember', { code: props.machine.machine_code }));
    return;
  }
  try {
    await openChatWithMember(props.memberId);
  } catch (e: any) {
    ElMessage.error(e?.message || $t('vnetPages.common.error'));
  }
}

// Thông báo: lệnh remote "message" hiện một hộp thông báo trên màn hình máy trạm,
// một chiều — khách không trả lời được.
async function handleMessage() {
  try {
    const { value } = await ElMessageBox.prompt(
      $t('vnetPages.machines.remote.messagePrompt'),
      $t('vnetPages.machines.remote.message'),
      {
        inputPattern: /\S/,
        inputErrorMessage: $t('vnetPages.machines.remote.messageRequired')
      }
    );
    await sendRemote('message', { title: 'VNET', message: value });
  } catch {
    // người dùng bấm huỷ
  }
}

// --- Giám sát: chụp màn hình + tiến trình -------------------------------------
// Lệnh đi xuống máy trạm, dữ liệu bay NGƯỢC về qua WebSocket. Khớp bằng
// request_id để mở nhiều máy cùng lúc không bị lẫn ảnh của nhau.

const shotVisible = ref(false);
const shotImage = ref('');
const shotReqId = ref('');

const procVisible = ref(false);
const procReqId = ref('');
const procList = ref<any[]>([]);
const procLoading = ref(false);
const procSearch = ref('');
// Tên ứng dụng vừa bấm Tắt, chờ máy trạm báo kết quả.
const procKilling = ref('');
// Lọc tại chỗ theo tên: máy trạm gửi cả trăm tiến trình, cuộn tìm từng dòng rất mất công.
const procFiltered = computed(() => {
  const q = procSearch.value.trim().toLowerCase();
  return q ? procList.value.filter(p => String(p.name).toLowerCase().includes(q)) : procList.value;
});

// sendRemoteForResult như sendRemote nhưng TRẢ VỀ data để lấy request_id. Tách
// riêng vì sendRemote nuốt kết quả và chỉ hiện toast.
async function sendRemoteForResult(action: string): Promise<any | null> {
  const row = props.machine;
  try {
    return await client.post(`/machines/${row.id}/remote/${action}`, {});
  } catch (e: any) {
    const offline = e?.status === 409;
    ElMessage({
      type: offline ? 'warning' : 'error',
      message: offline
        ? $t('vnetPages.machines.remote.offline', { code: row.machine_code })
        : e?.message || $t('vnetPages.common.error')
    });
    return null;
  }
}

async function handleScreenshot() {
  const res = await sendRemoteForResult('screenshot');
  if (!res) return;
  shotImage.value = '';
  shotReqId.value = res.request_id || '';
  shotVisible.value = true;
}

async function handleProcesses() {
  const res = await sendRemoteForResult('process-list');
  if (!res) return;
  procList.value = [];
  procSearch.value = '';
  procKilling.value = '';
  procReqId.value = res.request_id || '';
  procLoading.value = true;
  procVisible.value = true;
}

async function handleKill(name: string) {
  try {
    await ElMessageBox.confirm(
      $t('vnetPages.machines.remote.killConfirm', { name }),
      $t('vnetPages.machines.remote.processKill'),
      { type: 'warning' }
    );
  } catch {
    return;
  }
  procLoading.value = true;
  try {
    const res: any = await client.post(`/machines/${props.machine.id}/remote/process-kill`, { process: name });
    // Lệnh tắt có request_id MỚI; máy trạm gửi danh sách sau khi tắt kèm đúng id này. Không đổi theo thì onProcesses
    // bỏ qua kết quả, bảng quay mãi và nhân viên tưởng tắt không được.
    procReqId.value = res?.request_id || '';
    procKilling.value = name;
  } catch (e: any) {
    ElMessage.error(e?.message || $t('vnetPages.common.error'));
    procLoading.value = false;
  }
}

// Chỉ nhận ảnh JPEG/PNG dạng data URI. Ảnh tới từ đường không xác thực của máy
// trạm rồi được dùng làm src và href của nút "Tải ảnh": một chuỗi javascript:…
// lọt qua là chạy mã trong phiên của nhân viên. Máy chủ đã chặn; đây là lớp hai.
const ANH_CHUP_HOP_LE = /^data:image\/(jpeg|png);base64,[A-Za-z0-9+/]+={0,2}$/;

function downloadShot() {
  if (!ANH_CHUP_HOP_LE.test(shotImage.value)) return;
  const a = document.createElement('a');
  a.href = shotImage.value;
  a.download = `${props.machine.machine_code}-${dayjs().format('YYYYMMDD-HHmmss')}.jpg`;
  a.click();
}

function onScreenshot(payload: any) {
  if (!shotReqId.value || payload?.request_id !== shotReqId.value) return;
  const img = typeof payload.image === 'string' ? payload.image : '';
  shotImage.value = ANH_CHUP_HOP_LE.test(img) ? img : '';
}

function onProcesses(payload: any) {
  if (!procReqId.value || payload?.request_id !== procReqId.value) return;
  procList.value = payload.processes || [];
  procLoading.value = false;
  const name = procKilling.value;
  if (!name) return;
  procKilling.value = '';
  // Xét theo danh sách mới chứ không theo số đếm: máy trạm đếm lệch được khi dịch vụ nền tắt trước giao diện.
  const key = name.toLowerCase();
  if (payload.killed === -1) {
    ElMessage.warning($t('vnetPages.machines.remote.killNotAllowed', { name }));
  } else if (procList.value.some(p => String(p.name).toLowerCase() === key)) {
    ElMessage.warning($t('vnetPages.machines.remote.killFailed', { name }));
  } else {
    ElMessage.success($t('vnetPages.machines.remote.killed', { name }));
  }
}

onMounted(() => {
  wsStore.on('machine:screenshot', onScreenshot);
  wsStore.on('machine:processes', onProcesses);
});

onBeforeUnmount(() => {
  wsStore.off('machine:screenshot', onScreenshot);
  wsStore.off('machine:processes', onProcesses);
});
</script>

<template>
  <span class="remote-actions">
    <ElDropdown @command="handleRemoteCommand">
      <ElButton size="small">{{ $t('vnetPages.machines.remote.more') }}</ElButton>
      <template #dropdown>
        <ElDropdownMenu>
          <ElDropdownItem
            v-for="item in menuItems"
            :key="item.command"
            :command="item.command"
            :divided="item.divided"
            :disabled="item.command === 'chat' && !memberId"
          >
            {{ item.label }}
          </ElDropdownItem>
        </ElDropdownMenu>
      </template>
    </ElDropdown>

    <ElDialog
      v-model="shotVisible"
      :title="$t('vnetPages.machines.remote.screenshotTitle', { code: machine.machine_code })"
      width="80%"
      top="4vh"
      append-to-body
    >
      <div v-if="!shotImage" class="shot-waiting">
        {{ $t('vnetPages.machines.remote.waiting') }}
      </div>
      <template v-else>
        <!--
          Bấm vào ảnh mở trình xem toàn màn hình: lăn chuột để phóng to/thu nhỏ,
          kéo để di chuyển, nút 1:1 để xem đúng điểm ảnh — đọc được chữ trên
          màn hình khách.
        -->
        <ElImage
          :src="shotImage"
          :preview-src-list="[shotImage]"
          :zoom-rate="1.25"
          :max-scale="8"
          fit="contain"
          preview-teleported
          hide-on-click-modal
          class="shot-image"
        />
        <div class="shot-hint">{{ $t('vnetPages.machines.remote.screenshotHint') }}</div>
      </template>
      <template #footer>
        <ElButton :disabled="!shotImage" @click="downloadShot">
          {{ $t('vnetPages.machines.remote.screenshotDownload') }}
        </ElButton>
        <ElButton type="primary" @click="handleScreenshot">
          {{ $t('vnetPages.machines.remote.screenshotRetake') }}
        </ElButton>
      </template>
    </ElDialog>

    <ElDialog
      v-model="procVisible"
      :title="$t('vnetPages.machines.remote.processesTitle', { code: machine.machine_code })"
      width="600px"
      top="6vh"
      append-to-body
    >
      <ElInput v-model="procSearch" :placeholder="$t('vnetPages.machines.remote.procSearch')" clearable class="mb-3" />
      <ElTable v-loading="procLoading" :data="procFiltered" border stripe max-height="60vh">
        <ElTableColumn :label="$t('vnetPages.machines.remote.procName')" prop="name" />
        <ElTableColumn :label="$t('vnetPages.machines.remote.procCount')" prop="count" width="90" align="center" />
        <ElTableColumn :label="$t('vnetPages.machines.remote.procRam')" width="110" align="right">
          <template #default="{ row }">{{ row.ram_mb }} MB</template>
        </ElTableColumn>
        <ElTableColumn :label="$t('vnetPages.common.action')" width="90" align="center">
          <template #default="{ row }">
            <ElButton size="small" type="danger" @click="handleKill(row.name)">
              {{ $t('vnetPages.machines.remote.kill') }}
            </ElButton>
          </template>
        </ElTableColumn>
      </ElTable>
    </ElDialog>

    <RemoteDesktopModal v-model:visible="rdVisible" :machine="machine" append-to-body />
  </span>
</template>

<style scoped>
.remote-actions {
  display: inline-flex;
  align-items: center;
  flex-wrap: wrap;
}

.shot-waiting {
  text-align: center;
  padding: 60px;
  color: var(--el-text-color-secondary);
}

.shot-image {
  display: block;
  width: 100%;
  max-height: 72vh;
  border-radius: 4px;
  cursor: zoom-in;
}

.shot-hint {
  margin-top: 8px;
  font-size: 12px;
  color: var(--el-text-color-secondary);
  text-align: center;
}
</style>
