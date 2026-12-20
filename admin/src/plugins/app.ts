import { h } from 'vue';
import type { App } from 'vue';
import type { Router } from 'vue-router';
import { reportAppError } from '@/utils/error-report';
import { $t } from '@/locales';

export function setupAppErrorHandle(app: App) {
  app.config.errorHandler = (err, vm, info) => {
    // eslint-disable-next-line no-console
    console.error(err, vm, info);
    reportAppError(err, `vue: ${info}`);
  };

  window.addEventListener('error', e => {
    reportAppError(e.error ?? e.message, `${e.filename}:${e.lineno}:${e.colno}`);
  });

  window.addEventListener('unhandledrejection', e => {
    const reason = e.reason;
    // Lỗi gọi API (ApiError mang code/status, lỗi axios) thì server đã ghi phía
    // nó, hoặc là lỗi của người dùng (4xx) — gửi lại chỉ làm rác nhật ký.
    if (reason && (typeof reason.code === 'number' || typeof reason.status === 'number' || reason.isAxiosError)) {
      return;
    }
    reportAppError(reason, 'unhandledrejection');
  });
}

export function setupAppVersionNotification() {
  // Update check interval in milliseconds
  const UPDATE_CHECK_INTERVAL = 3 * 60 * 1000;

  const canAutoUpdateApp = import.meta.env.VITE_AUTOMATICALLY_DETECT_UPDATE === 'Y' && import.meta.env.PROD;

  if (!canAutoUpdateApp) return;

  let isShow = false;
  let updateInterval: ReturnType<typeof setInterval> | undefined;

  const checkForUpdates = async () => {
    if (isShow) return;

    const buildTime = await getHtmlBuildTime();

    // If failed to get build time or build time hasn't changed, no update is needed
    if (!buildTime || buildTime === BUILD_TIME) {
      return;
    }

    isShow = true;

    // Show update notification
    const n = window.$notification!({
      duration: 0,
      title: $t('system.updateTitle'),
      message: h('div', {}, [
        h('p', {}, $t('system.updateContent')),
        h('div', { style: { display: 'flex', justifyContent: 'end', gap: '12px' } }, [
          h(
            ElButton,
            {
              onClick() {
                n?.close();
                isShow = false;
              }
            },
            () => $t('system.updateCancel')
          ),
          h(
            ElButton,
            {
              type: 'primary',
              onClick() {
                location.reload();
              }
            },
            () => $t('system.updateConfirm')
          )
        ])
      ]),
      onClose() {
        isShow = false;
      }
    });
  };
  const startUpdateInterval = () => {
    if (updateInterval) {
      clearInterval(updateInterval);
    }
    updateInterval = setInterval(checkForUpdates, UPDATE_CHECK_INTERVAL);
  };
  // If updates should be checked, set up the visibility change listener and start the update interval
  if (!isShow && document.visibilityState === 'visible') {
    // Check for updates when the document is visible
    document.addEventListener('visibilitychange', () => {
      if (document.visibilityState === 'visible') {
        checkForUpdates();
        startUpdateInterval();
      }
    });
    // Start the update interval
    startUpdateInterval();
  }
}

/**
 * Máy chủ lên bản mới thì tệp JS của bản cũ không còn. Trang đang mở từ bản cũ mà chuyển sang trang chưa nạp là hỏng
 * trong im lặng: bấm Đăng nhập hay chọn mục menu mà không thấy gì. Gặp vậy thì mở lại đúng trang đó bằng bản mới.
 *
 * Bản chưa đổi (chỉ rớt mạng) thì để yên: tải lại lúc mất mạng là mất luôn trang đang xem.
 */
export function setupReloadOnNewVersion(router: Router) {
  router.onError(async (_error, to) => {
    const buildTime = await getHtmlBuildTime();

    if (buildTime && buildTime !== BUILD_TIME) {
      window.location.assign(to.fullPath);
    }
  });
}

async function getHtmlBuildTime(): Promise<string | null> {
  const baseUrl = import.meta.env.VITE_BASE_URL || '/';

  try {
    const res = await fetch(`${baseUrl}index.html?time=${Date.now()}`);

    if (!res.ok) {
      // eslint-disable-next-line no-console
      console.error('getHtmlBuildTime error:', res.status, res.statusText);
      return null;
    }

    const html = await res.text();
    const match = html.match(/<meta name="buildTime" content="(.*)">/);
    return match?.[1] || null;
  } catch (error) {
    // eslint-disable-next-line no-console
    console.error('getHtmlBuildTime error:', error);
    return null;
  }
}
