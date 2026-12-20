import { onBeforeUnmount, onMounted } from 'vue';
import { ElNotification } from 'element-plus';
import { useWebSocketStore } from '@/store/modules/ws';
import { useAppStore } from '@/store/modules/app';
import { useRouterPush } from '@/hooks/common/router';
import { alertSettings } from '@/hooks/common/alert-settings';
import { $t } from '@/locales';

/**
 * Khách rời máy (trả máy, hết tiền, tắt máy ngang) mà còn giữ gear của quán: kêu ở mọi trang, cùng
 * kiểu với báo động đơn chưa thu tiền trong ws-notify.ts. Gọi từ base-layout như useWsNotify.
 */
export function useGearAlert() {
  const wsStore = useWebSocketStore();
  const appStore = useAppStore();
  const { routerPushByKey } = useRouterPush();

  function onUnreturned(data: any) {
    if (!alertSettings.value.enabled.gear_left) return;
    // Kêu tối đa ba lượt, hoặc tới khi nhân viên đóng thông báo.
    const audio = new Audio('/audio/alarm.mp3');
    audio.volume = 0.5;
    let luot = 1;
    audio.onended = () => {
      if (luot >= 3) return;
      luot += 1;
      audio.play().catch(() => {});
    };
    audio.play().catch(() => {});

    const notification = ElNotification({
      position: appStore.isMobile ? 'bottom-right' : 'top-right',
      title: $t('vnetPages.realtime.gearLeftTitle', { machine: data?.machine_code ?? '' }),
      message: $t(
        data?.reason === 'offline' ? 'vnetPages.realtime.gearLeftOffline' : 'vnetPages.realtime.gearLeftEnded',
        {
          member: data?.member_name || $t('vnetPages.realtime.guest'),
          items: (data?.items || []).join(', ')
        }
      ),
      type: 'error',
      duration: 0,
      onClose: () => {
        luot = 3;
        audio.pause();
      },
      onClick: () => {
        notification.close();
        routerPushByKey('vnet_gear', { query: { tab: 'active' } });
      }
    });
  }

  onMounted(() => wsStore.on('gear:unreturned-left', onUnreturned));
  onBeforeUnmount(() => wsStore.off('gear:unreturned-left', onUnreturned));
}
