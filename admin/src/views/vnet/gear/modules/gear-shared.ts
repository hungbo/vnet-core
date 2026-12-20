import dayjs from 'dayjs';
import { useI18n } from 'vue-i18n';
import { formatPrice } from '@/utils/money';

export const GEAR_CATEGORIES = ['headset', 'mouse', 'keyboard', 'gamepad', 'other'] as const;
export const ITEM_STATUSES = ['good', 'worn', 'broken', 'lost', 'retired'] as const;
export const RENTAL_STATUSES = ['active', 'returned', 'lost', 'cancelled'] as const;

type TagType = 'success' | 'warning' | 'danger' | 'info' | 'primary';

const ITEM_TAG: Record<string, TagType> = {
  good: 'success',
  worn: 'warning',
  broken: 'danger',
  lost: 'danger',
  retired: 'info'
};
const RENTAL_TAG: Record<string, TagType> = {
  active: 'primary',
  returned: 'success',
  lost: 'danger',
  cancelled: 'info'
};

/** Chữ và màu dùng chung cho bốn tab của trang Thuê gear và tab Thuê gear ở chi tiết hội viên. */
export function useGearText() {
  const { t: $t } = useI18n();

  const categoryText = (c: string) => (c ? $t(`vnetPages.gear.categories.${c}`) : '-');
  const itemStatusText = (s: string) => (s ? $t(`vnetPages.gear.itemStatus.${s}`) : '-');
  const itemStatusTag = (s: string): TagType => ITEM_TAG[s] || 'info';
  const rentalStatusText = (s: string) => (s ? $t(`vnetPages.gear.rentalStatus.${s}`) : '-');
  const rentalStatusTag = (s: string): TagType => RENTAL_TAG[s] || 'info';

  /** "10.000 ₫ / lượt", hoặc "Miễn phí" khi loại này cho mượn không lấy tiền. */
  function priceText(mode: string, price: number) {
    if (!mode) return '-';
    if (!price) return $t('vnetPages.gear.free');
    return $t(mode === 'per_hour' ? 'vnetPages.gear.pricePerHour' : 'vnetPages.gear.pricePerUse', {
      price: formatPrice(price)
    });
  }

  function minutesText(total: number) {
    const h = Math.floor((total || 0) / 60);
    const m = (total || 0) % 60;
    if (!h) return $t('vnetPages.gear.minutes', { m });
    if (!m) return $t('vnetPages.gear.hours', { h });
    return $t('vnetPages.gear.hoursMinutes', { h, m });
  }

  const timeText = (v?: string | null) => (v ? dayjs(v).format('DD/MM HH:mm') : '-');

  return {
    categoryText,
    itemStatusText,
    itemStatusTag,
    rentalStatusText,
    rentalStatusTag,
    priceText,
    minutesText,
    timeText
  };
}

/** Các đơn tiền gear của một lượt thuê còn chờ thu. */
export function unpaidOrders(row: any): { id: string; code: string; amount: number }[] {
  return [
    {
      id: row.handover_order_id,
      code: row.handover_order_code,
      status: row.handover_order_status,
      amount: row.handover_order_amount
    },
    {
      id: row.return_order_id,
      code: row.return_order_code,
      status: row.return_order_status,
      amount: row.return_order_amount
    }
  ].filter(o => o.id && (o.status === 'pending' || o.status === 'confirmed'));
}
