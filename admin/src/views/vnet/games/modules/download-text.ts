import { $t } from '@/locales';

/** Game đang tải trong hàng đợi của quán (GET /games/queue, trường current) */
export interface DownloadSpeed {
  bytes_per_sec: number;
  /** Số máy nối thẳng; tải từ máy master hay vòng qua Hub thì là 0 */
  peers: number;
  via?: 'checking' | 'connecting' | 'p2p' | 'webseed' | 'relay';
}

function bitRate(bps: number) {
  const bits = bps * 8;
  if (bits >= 1_000_000) return `${(bits / 1_000_000).toFixed(1)} Mbps`;
  return `${Math.round(bits / 1000)} kbps`;
}

/** Tốc độ và đường đang tải. Chưa có dữ liệu nào về thì nói đang làm gì, không hiện "0 kbps" */
export function downloadText(q: DownloadSpeed) {
  const via = q.via || 'connecting';
  const text = $t(`vnetPages.hubGames.via.${via}` as App.I18n.I18nKey, { n: q.peers });
  return via === 'checking' || via === 'connecting' ? text : `${bitRate(q.bytes_per_sec)} · ${text}`;
}
