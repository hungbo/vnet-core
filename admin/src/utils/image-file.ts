/**
 * Kiểm một tệp ảnh ngay lúc chọn, trước khi tải lên.
 *
 * Loại ảnh đọc từ nội dung chứ không từ tên: ảnh lưu từ trang web hay là WebP mang đuôi .jpg, máy chủ nhận theo đuôi còn
 * máy trạm mở tệp ra mới từ chối, và quản trị viên không biết.
 */
export type ImageType = 'jpeg' | 'png' | 'gif' | 'webp';

export const ALL_IMAGE_TYPES: ImageType[] = ['jpeg', 'png', 'gif', 'webp'];

const EXTS: Record<ImageType, string[]> = { jpeg: ['jpg', 'jpeg'], png: ['png'], gif: ['gif'], webp: ['webp'] };

export const MB = 1024 * 1024;

/** 5242880 -> "5", 1572864 -> "1.5" */
export function toMB(bytes: number) {
  return String(Math.round((bytes / MB) * 10) / 10);
}

function imageTypeOf(head: Uint8Array): ImageType | null {
  const text = String.fromCharCode(...head);
  if (text.startsWith('\xFF\xD8\xFF')) return 'jpeg';
  if (text.startsWith('\x89PNG\r\n\x1A\n')) return 'png';
  if (text.startsWith('GIF8')) return 'gif';
  if (text.startsWith('RIFF') && text.slice(8, 12) === 'WEBP') return 'webp';
  return null;
}

/** Trả khoá câu báo lỗi (i18n) kèm tham số, hoặc null khi tệp dùng được. */
export async function imageProblem(
  file: File,
  types?: ImageType[],
  maxBytes?: number
): Promise<{ key: string; params: Record<string, string> } | null> {
  if (types) {
    const exts = types.flatMap(t => EXTS[t]);
    const ext = file.name.split('.').pop()?.toLowerCase() || '';
    const type = imageTypeOf(new Uint8Array(await file.slice(0, 12).arrayBuffer()));
    if (!type || !types.includes(type) || !exts.includes(ext)) {
      return { key: 'vnetPages.common.imageBadType', params: { types: exts.join(', ') } };
    }
  }
  if (maxBytes && file.size > maxBytes) {
    // Làm tròn lên để không ra "5 MB, lớn hơn mức 5 MB".
    const size = String(Math.ceil((file.size / MB) * 10) / 10);
    return { key: 'vnetPages.common.imageTooBig', params: { size, max: toMB(maxBytes) } };
  }
  return null;
}
