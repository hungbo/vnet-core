import { onBeforeUnmount, onMounted, watch } from 'vue';
import { ElNotification } from 'element-plus';
import type { NotificationHandle } from 'element-plus';
import client from '@/api/client';
import { useWebSocketStore } from '@/store/modules/ws';
import { useAppStore } from '@/store/modules/app';
import { useAuth } from '@/hooks/business/auth';
import { useRouterPush } from '@/hooks/common/router';
import { alertSettings, loadAlertSettings } from '@/hooks/common/alert-settings';
import { formatPrice } from '@/utils/money';
import { $t } from '@/locales';

/**
 * Thông báo nổi cho những việc nhân viên KHÔNG được bỏ lỡ, chạy ở mọi trang.
 *
 * Trước đây mỗi trang tự đăng ký handler WebSocket trong onMounted, nên thông
 * báo chỉ hiện khi đang đứng đúng trang đó: khách gửi yêu cầu nạp tiền mà nhân
 * viên đang ở Bảng điều khiển thì không có tiếng, không có chữ, không có gì.
 *
 * Chỗ gọi là base-layout chứ không phải một plugin ở main.ts. Lúc đăng xuất,
 * `wsStore.disconnect()` gọi `handlers.clear()`; plugin chỉ chạy một lần lúc
 * khởi động app nên đăng nhập lại trong cùng tab sẽ mất sạch handler mà không
 * báo lỗi gì. Trang đăng nhập dùng layout.blank, nên base-layout thật sự
 * unmount rồi remount và onMounted dưới đây chạy lại.
 *
 * Chat KHÔNG nằm ở đây: ChatWidget vốn đã mount toàn cục, nên thông báo tin
 * nhắn nằm ngay trong useChatWs. Gom hai thứ vào một "trung tâm thông báo" chỉ
 * thêm một lớp trung gian mà không giải quyết gì.
 */
export function useWsNotify() {
  const wsStore = useWebSocketStore();
  const { hasAuth } = useAuth();
  const { routerPushByKey } = useRouterPush();
  const appStore = useAppStore();

  // Điện thoại: thông báo ở đáy màn. Ở trên thì nó che header và thanh tìm kiếm của
  // trang, mà nhắc đơn chờ cứ vài giây lại hiện nên đóng đi cũng không yên.
  const viTri = () => (appStore.isMobile ? 'bottom-right' : 'top-right');

  // Đơn chờ duyệt (khách gọi món, khách xin nạp tiền) chỉ kêu một lần lúc đơn tới
  // thì nhân viên không đứng ở quầy là lỡ. Còn đơn "pending" thì kêu lại theo nhịp và
  // số lần ở Cài đặt > Thông báo, mỗi loại đếm riêng. Đủ số lần thì thôi kêu, nhưng
  // khung thông báo vẫn giữ tới khi không còn đơn nào chờ (nhân viên đóng thì thôi).
  //
  // Mỗi lượt đếm lại bằng API chứ không cộng trừ theo sự kiện WebSocket: nhân viên
  // khác duyệt ở máy khác, hay rớt mạng lỡ sự kiện, thì vẫn tắt đúng lúc. Hết đơn
  // chờ thì thôi hỏi; đơn đổi, đơn mới tới hay WebSocket nối lại thì hỏi lại.
  type LoaiDon = 'topup' | 'order';
  const LOAI_DON: LoaiDon[] = ['topup', 'order'];
  /** Mã các đơn đang chờ đã biết; có mã lạ là có đơn mới. Loại đang tắt thì luôn rỗng. */
  const dangCho: Record<LoaiDon, string[]> = { topup: [], order: [] };
  /** Đã kêu mấy lượt kể từ đơn mới nhất của loại đó. */
  const daBao: Record<LoaiDon, number> = { topup: 0, order: 0 };
  let luotDem = 0;
  let nhacTimer: ReturnType<typeof setTimeout> | null = null;
  let donDoiTimer: ReturnType<typeof setTimeout> | null = null;
  let nhacHop: NotificationHandle | null = null;
  let nhacChu = '';
  let dangMo = false;

  function play(src: string, onBlocked?: () => void) {
    const audio = new Audio(src);
    audio.volume = 0.5;
    // Trình duyệt chặn phát tiếng cho tới khi người dùng bấm vào trang lần đầu.
    // Chữ vẫn hiện, nên nuốt lỗi ở đây là đúng.
    audio.play().catch(e => {
      if (e?.name === 'NotAllowedError') onBlocked?.();
    });
  }

  function onOrderNew(data: any) {
    const isTopup = data?.order_type === 'topup';
    const loai: LoaiDon = isTopup ? 'topup' : 'order';
    if (!alertSettings.value.enabled[loai]) return;

    // Đơn mới: loại này đếm lại từ đầu, tiếng ngay đây là lượt 1. Bỏ kết quả của lượt đếm
    // đang bay: nó hỏi trước khi có đơn này, dùng nó thì lần sau đơn bị coi là mới thêm lần nữa.
    luotDem += 1;
    daBao[loai] = 0;
    if (data?.order_id) dangCho[loai].push(data.order_id);
    keuMotLuot([loai]);

    const notification = ElNotification({
      position: viTri(),
      title: $t(isTopup ? 'vnetPages.realtime.topupTitle' : 'vnetPages.realtime.orderTitle'),
      message: $t(isTopup ? 'vnetPages.realtime.topupBody' : 'vnetPages.realtime.orderBody', {
        code: data?.order_code ?? '',
        amount: formatPrice(data?.final_amount)
      }),
      type: isTopup ? 'warning' : 'info',
      duration: 8000,
      onClick: () => {
        notification.close();
        routerPushByKey('vnet_orders');
      }
    });
    // Tiếng và thông báo của chính đơn này vừa phát xong: lượt sau tính nhịp từ đây.
    huyHen();
    henNhac();
  }

  function huyHen() {
    if (nhacTimer) clearTimeout(nhacTimer);
    nhacTimer = null;
  }

  function henNhac() {
    if (!dangMo || nhacTimer) return;
    nhacTimer = setTimeout(() => {
      nhacTimer = null;
      nhacDonCho(true);
    }, alertSettings.value.seconds * 1000);
  }

  function dongNhac() {
    nhacHop?.close();
    nhacHop = null;
    nhacChu = '';
  }

  // Một tiếng chung cho các loại còn lượt, nạp tiền được ưu tiên. Trang vừa mở chưa ai
  // bấm vào thì trình duyệt chặn tiếng: không ai nghe thấy nên lượt đó không tính.
  function keuMotLuot(cacLoai: LoaiDon[]) {
    cacLoai.forEach(loai => {
      daBao[loai] += 1;
    });
    play(cacLoai[0] === 'topup' ? '/audio/deposit.mp3' : '/audio/order.mp3', () => {
      cacLoai.forEach(loai => {
        daBao[loai] = Math.max(0, daBao[loai] - 1);
      });
    });
  }

  /** Đếm lại đơn chờ. Trả về chữ của khung thông báo ('' là hết đơn chờ), null là đã có lượt đếm mới hơn. */
  async function demDonCho(): Promise<string | null> {
    luotDem += 1;
    const luot = luotDem;
    const data: any = await client.get('/orders', { params: { status: 'pending', page: 1, page_size: 100 } });
    if (!dangMo || luot !== luotDem) return null;
    const tatCa: any[] = data?.items ?? [];
    // Đơn nạp QR còn hạn thì tự duyệt khi tiền về (hoặc tự huỷ khi hết hạn): không
    // kêu quầy, kêu thì nhân viên dễ duyệt tay trong lúc khách đang chuyển.
    const items = tatCa.filter((o: any) => o.payment_method !== 'qr');
    LOAI_DON.forEach(loai => {
      const ids: string[] = alertSettings.value.enabled[loai]
        ? items.filter((o: any) => (o.order_type === 'topup') === (loai === 'topup')).map((o: any) => o.id)
        : [];
      if (ids.some(id => !dangCho[loai].includes(id))) daBao[loai] = 0;
      dangCho[loai] = ids;
    });

    const napTien = dangCho.topup.length;
    // Quá 100 đơn chờ thì phần nằm ngoài trang đầu tính vào gọi món.
    const goiMon = dangCho.order.length && dangCho.order.length + (data?.total ?? 0) - tatCa.length;
    return [
      goiMon ? $t('vnetPages.realtime.pendingOrders', { count: goiMon }) : '',
      napTien ? $t('vnetPages.realtime.pendingTopups', { count: napTien }) : ''
    ]
      .filter(Boolean)
      .join(' ');
  }

  /**
   * Đếm lại đơn chờ rồi sửa, mở hay đóng khung thông báo, và hẹn lượt sau.
   *
   * @param theoNhip Lượt theo nhịp: còn lượt thì kêu, và mở lại khung nếu nhân viên đã đóng.
   * @param moHop Mở khung dù không kêu (lúc mở trang, lúc nối lại).
   */
  async function nhacDonCho(theoNhip: boolean, moHop = false) {
    if (!dangMo || !hasAuth('orders.view')) return;
    let chu: string | null;
    try {
      chu = await demDonCho();
    } catch {
      henNhac();
      return;
    }
    if (chu === null) return;
    if (!chu) {
      huyHen();
      dongNhac();
      return;
    }
    const conLuot = LOAI_DON.filter(loai => dangCho[loai].length && daBao[loai] < alertSettings.value.count);
    const keu = theoNhip && conLuot.length > 0;
    if (keu) keuMotLuot(conLuot);
    hienHop(chu, keu || moHop);
    henNhac();
  }

  /** Khung đang mở thì sửa chữ; đã đóng thì chỉ mở lại khi `mo`. */
  function hienHop(chu: string, mo: boolean) {
    if (nhacHop ? chu === nhacChu : !mo) return;
    nhacHop?.close();
    nhacChu = chu;
    const hop = ElNotification({
      position: viTri(),
      title: $t('vnetPages.realtime.pendingTitle'),
      message: chu,
      type: 'warning',
      duration: 0,
      onClose: () => {
        if (nhacHop === hop) nhacHop = null;
      },
      onClick: () => {
        hop.close();
        routerPushByKey('vnet_orders');
      }
    });
    nhacHop = hop;
  }

  // Lúc mở trang, lúc nối lại. Đã có lượt hẹn thì để lượt đó lo.
  async function kiemNgay() {
    await loadAlertSettings();
    if (!nhacTimer) nhacDonCho(false, true);
  }

  // Đơn vừa được duyệt, huỷ hay xoá, ở trang này hay máy khác: ngừng báo ngay, không đợi
  // lượt sau. Một thao tác thường phát hai sự kiện nên gộp lại.
  function onDonDoi() {
    if (donDoiTimer) clearTimeout(donDoiTimer);
    donDoiTimer = setTimeout(() => nhacDonCho(false), 200);
  }

  // Nghe thẳng chứ không qua useRealtimeRefresh: hook đó hoãn khi tab đang ẩn, mà tab ẩn vẫn kêu.
  async function onCaiDatDoi() {
    if (!(await loadAlertSettings())) return;
    huyHen();
    nhacDonCho(false);
  }

  watch(
    () => wsStore.connected,
    now => {
      if (now && dangMo) kiemNgay();
    }
  );

  function onSessionAutoEnded(data: any) {
    if (!alertSettings.value.enabled.session_ended) return;
    ElNotification({
      position: viTri(),
      title: $t('vnetPages.realtime.sessionEndedTitle'),
      message: $t('vnetPages.realtime.sessionEndedBody', {
        machine: data?.machine_code ?? '',
        reason: $t(`vnetPages.realtime.reasons.${data?.reason ?? 'slot_ended'}` as never)
      }),
      type: 'info',
      duration: 6000
    });
  }

  function onCurfewEnforced(data: any) {
    if (!alertSettings.value.enabled.curfew) return;
    play('/audio/alarm.mp3');
    ElNotification({
      position: viTri(),
      title: $t('vnetPages.realtime.curfewTitle'),
      message: $t('vnetPages.realtime.curfewBody', { machine: data?.machine_code ?? '' }),
      type: 'warning',
      duration: 0
    });
  }

  // Khách rời máy (trả máy, hết tiền, tắt máy ngang) mà còn đơn chưa thu tiền.
  // Kêu lặp tới khi nhân viên đóng thông báo, tối đa ba lượt (~15 giây): kêu một
  // lần dễ lẫn vào tiếng ồn của quán, mà lỡ lúc này là khách ra khỏi cửa.
  function onUnpaidLeft(data: any) {
    if (!alertSettings.value.enabled.unpaid_left) return;
    const audio = new Audio('/audio/alarm.mp3');
    audio.volume = 0.5;
    let luot = 1;
    audio.onended = () => {
      if (luot >= 3) return;
      luot += 1;
      audio.play().catch(() => {});
    };
    audio.play().catch(() => {});

    const offline = data?.reason === 'offline';
    const notification = ElNotification({
      position: viTri(),
      title: $t('vnetPages.realtime.unpaidLeftTitle', { machine: data?.machine_code ?? '' }),
      message: $t(offline ? 'vnetPages.realtime.unpaidLeftOffline' : 'vnetPages.realtime.unpaidLeftEnded', {
        member: data?.member_name || $t('vnetPages.realtime.guest'),
        count: data?.order_count ?? 0,
        amount: formatPrice(data?.amount)
      }),
      type: 'error',
      duration: 0,
      onClose: () => {
        luot = 3;
        audio.pause();
      },
      onClick: () => {
        notification.close();
        routerPushByKey('vnet_orders');
      }
    });
  }

  onMounted(() => {
    wsStore.on('order:new', onOrderNew);
    wsStore.on('session:auto-ended', onSessionAutoEnded);
    wsStore.on('curfew:enforced', onCurfewEnforced);
    wsStore.on('order:unpaid-left', onUnpaidLeft);
    wsStore.on('order:updated', onDonDoi);
    wsStore.on('orders:changed', onDonDoi);
    wsStore.on('settings:changed', onCaiDatDoi);
    dangMo = true;
    kiemNgay();
  });

  onBeforeUnmount(() => {
    wsStore.off('order:new', onOrderNew);
    wsStore.off('session:auto-ended', onSessionAutoEnded);
    wsStore.off('curfew:enforced', onCurfewEnforced);
    wsStore.off('order:unpaid-left', onUnpaidLeft);
    wsStore.off('order:updated', onDonDoi);
    wsStore.off('orders:changed', onDonDoi);
    wsStore.off('settings:changed', onCaiDatDoi);
    dangMo = false;
    huyHen();
    if (donDoiTimer) clearTimeout(donDoiTimer);
    dongNhac();
  });
}
