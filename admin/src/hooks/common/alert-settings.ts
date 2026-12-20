import { ref } from 'vue';
import client from '@/api/client';

/**
 * Cài đặt thông báo nổi và chuông của trang quản trị (Cài đặt > Thông báo, nhóm `alerts`), chung cho cả quán.
 *
 * Quán chưa lưu lần nào thì nhóm này rỗng và chạy theo ALERT_DEFAULTS. Máy chủ kiểm cùng khoảng giá trị
 * (backend/internal/service/alert_settings.go): sửa một bên thì sửa cả bên kia.
 */
export const ALERT_LIMITS = { count: { min: 1, max: 100 }, seconds: { min: 3, max: 300 } };
const ALERT_DEFAULTS = { count: 10, seconds: 5 };

/** Mỗi loại là một công tắc `<loại>_enabled`, mặc định bật. */
export const ALERT_TYPES = ['topup', 'order', 'unpaid_left', 'gear_left', 'session_ended', 'curfew', 'chat'] as const;
export type AlertType = (typeof ALERT_TYPES)[number];

interface AlertSettings {
  /** Số lần báo một đơn chờ duyệt, tính cả lần đầu lúc đơn vừa tới. */
  count: number;
  /** Cách nhau mỗi lần báo. */
  seconds: number;
  enabled: Record<AlertType, boolean>;
}

/** Giá trị cài đặt trở về dạng chuỗi; thiếu hay sai khoảng thì lấy mặc định. */
export function parseAlertSettings(raw: Record<string, any>): AlertSettings {
  const int = (value: unknown, limit: { min: number; max: number }, def: number) => {
    const n = Number(value);
    return Number.isInteger(n) && n >= limit.min && n <= limit.max ? n : def;
  };
  return {
    count: int(raw.repeat_count, ALERT_LIMITS.count, ALERT_DEFAULTS.count),
    seconds: int(raw.repeat_seconds, ALERT_LIMITS.seconds, ALERT_DEFAULTS.seconds),
    enabled: Object.fromEntries(ALERT_TYPES.map(t => [t, String(raw[`${t}_enabled`]) !== 'false'])) as Record<
      AlertType,
      boolean
    >
  };
}

/** Cài đặt đang áp dụng. useWsNotify nạp lúc mở trang và mỗi khi có người đổi cài đặt. */
export const alertSettings = ref(parseAlertSettings({}));

/** Nạp lại từ máy chủ; trả về true nếu có gì khác trước. Lỗi mạng thì giữ giá trị đang dùng. */
export async function loadAlertSettings() {
  try {
    const rows: any = await client.get('/settings/alerts');
    const raw: Record<string, any> = {};
    (Array.isArray(rows) ? rows : []).forEach((row: any) => {
      raw[row.key] = row.value;
    });
    const next = parseAlertSettings(raw);
    if (JSON.stringify(next) === JSON.stringify(alertSettings.value)) return false;
    alertSettings.value = next;
    return true;
  } catch {
    return false;
  }
}
