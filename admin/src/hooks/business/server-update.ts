import { onMounted, ref } from 'vue';
import client from '@/api/client';
import { useAuth } from '@/hooks/business/auth';
import { useRealtimeRefresh } from '@/hooks/common/realtime';

export interface ServerUpdateAvailable {
  version: string;
  size: number;
  notes: string;
  published_at: string;
  page_url: string;
  setup_url: string;
  /** Bản đang chạy quá cũ để chỉ thay exe: phải chạy bộ cài đầy đủ. */
  needs_installer: boolean;
}

export interface ServerUpdateStatus {
  current: string;
  blocked: '' | 'custom_build' | 'no_key';
  checked_at: string | null;
  check_error: string;
  available: ServerUpdateAvailable | null;
}

/** Chung cho dấu báo trên đầu trang và khung ở trang Cập nhật: hỏi máy chủ một lần, hai nơi luôn khớp nhau. */
const status = ref<ServerUpdateStatus | null>(null);

export function useServerUpdate() {
  const { hasAuth } = useAuth();

  // client.admin là cổng chung của nhóm API này, thiếu nó thì có mã riêng cũng bị 403.
  const canView = () => hasAuth('client.admin') && hasAuth('server_update.view');

  async function load() {
    if (!canView()) return;
    try {
      status.value = (await client.get('/server-update')) as unknown as ServerUpdateStatus;
    } catch {
      // Dấu báo chạy nền ở mọi trang: hỏng thì thôi, không được hiện lỗi đè lên việc nhân viên đang làm.
    }
  }

  async function check() {
    status.value = (await client.post('/server-update/check')) as unknown as ServerUpdateStatus;
  }

  /** Gọi ở nơi gắn lâu nhất (đầu trang); nơi khác chỉ đọc status. */
  function watchServerUpdate() {
    onMounted(load);
    useRealtimeRefresh(['server-update'], load);
  }

  return { status, canView, load, check, watchServerUpdate };
}
