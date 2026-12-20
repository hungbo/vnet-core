import { onMounted, ref } from 'vue';
import axios from 'axios';
import client from '@/api/client';
import { useAuth } from '@/hooks/business/auth';
import { useRealtimeRefresh } from '@/hooks/common/realtime';

export interface ServerUpdateAvailable {
  version: string;
  size: number;
  notes: string;
  signed_at: string;
  page_url: string;
  /** Bản đang chạy quá cũ để chỉ thay exe: phải chạy bộ cài đầy đủ. */
  needs_installer: boolean;
}

export interface ServerUpdateJob {
  phase: 'downloading' | 'checking' | 'backing_up' | 'restarting' | 'verifying' | 'failed';
  version: string;
  done: number;
  total: number;
  error: string;
}

export interface ServerUpdateResult {
  from: string;
  to: string;
  result: 'done' | 'rolled_back' | 'failed';
  error: string;
  backup_file: string;
  finished_at: string;
}

export interface ServerUpdateStatus {
  current: string;
  blocked: '' | 'custom_build' | 'no_key';
  can_install: boolean;
  checked_at: string | null;
  check_error: string;
  available: ServerUpdateAvailable | null;
  impact: { active_sessions: number; downloading_games: string[] } | null;
  job: ServerUpdateJob | null;
  last: ServerUpdateResult | null;
}

/** Chung cho dấu báo trên đầu trang và khung ở trang Cập nhật: hỏi máy chủ một lần, hai nơi luôn khớp nhau. */
const status = ref<ServerUpdateStatus | null>(null);

/** Quá lâu mà máy chủ chưa trả lời: phải có người ra xem máy chủ. */
const restartTimedOut = ref(false);

/** Lượt thay exe xấu nhất khoảng 95 giây (internal/serverupdate/apply.go); quá gấp đôi là có chuyện. */
const RESTART_TIMEOUT = 180_000;
const POLL_INTERVAL = 2000;

let waiting = false;

const sleep = (ms: number) =>
  new Promise<void>(resolve => {
    setTimeout(resolve, ms);
  });

/** Số bản máy chủ đang trả lời, '' là chưa trả lời. Gọi axios trần: client chung báo lỗi và đăng xuất khi máy chủ tắt. */
async function runningVersion(): Promise<string> {
  try {
    const res = await axios.get('/api/health', { timeout: 3000, params: { t: Date.now() } });
    return res.data?.data?.version ?? '';
  } catch {
    return '';
  }
}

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

  async function install(version: string) {
    restartTimedOut.value = false;
    status.value = (await client.post('/server-update/install', { version })) as unknown as ServerUpdateStatus;
  }

  /**
   * Máy chủ đang tắt để thay bản: WebSocket đứt nên không có tin nào tới, phải tự hỏi. Lên bằng bản mới thì tải lại
   * trang (giao diện nằm trong chính tệp vừa thay); về bản cũ thì hiện lý do.
   */
  async function waitForRestart(target: string) {
    if (waiting) return;
    waiting = true;
    restartTimedOut.value = false;
    const deadline = Date.now() + RESTART_TIMEOUT;
    try {
      while (Date.now() < deadline) {
        // eslint-disable-next-line no-await-in-loop
        await sleep(POLL_INTERVAL);
        // eslint-disable-next-line no-await-in-loop
        const version = await runningVersion();
        if (version === target) {
          window.location.reload();
          return;
        }
        if (version) {
          // eslint-disable-next-line no-await-in-loop
          await load();
          const job = status.value?.job;
          if (!job || job.phase === 'failed') return;
        }
      }
      restartTimedOut.value = true;
    } finally {
      waiting = false;
    }
  }

  /** Gọi ở nơi gắn lâu nhất (đầu trang); nơi khác chỉ đọc status. */
  function watchServerUpdate() {
    onMounted(load);
    useRealtimeRefresh(['server-update'], load);
  }

  return { status, restartTimedOut, canView, load, check, install, waitForRestart, watchServerUpdate };
}
