<script setup lang="ts">
import { computed, nextTick, onMounted, reactive, ref, watch } from 'vue';
import { ElMessage } from 'element-plus';
import { useI18n } from 'vue-i18n';
import client from '@/api/client';
import { type PaymentMethod, usePaymentMethods } from '@/hooks/business/payment-methods';
import { useAuth } from '@/hooks/business/auth';
import { useRealtimeRefresh } from '@/hooks/common/realtime';
import { ALERT_LIMITS, ALERT_TYPES, parseAlertSettings } from '@/hooks/common/alert-settings';
import { moneyInput } from '@/utils/money';
import ImageUpload from '@/components/common/ImageUpload.vue';

const { t: $t } = useI18n();
const { reload: reloadPaymentMethods, enabledMethods } = usePaymentMethods();
const { hasAuth } = useAuth();

const loading = ref(false);
const saving = ref(false);
const activeTab = ref('general');
const settings = reactive<Record<string, any>>({});

// Mệnh giá nạp lưu dưới dạng jsonb `{"values": [...]}` nên không gắn thẳng vào
// một ô nhập được; giữ riêng thành mảng số rồi đóng/mở gói lúc đọc/ghi.
const presets = ref<number[]>([]);

// Bảng mốc nạp tặng (khoá `bonus_tiers` của nhóm `topup`); máy chủ kiểm và sắp
// xếp lại lúc lưu.
interface BonusTier {
  min: number;
  type: 'fixed' | 'percent';
  value: number;
}
const bonusTiers = ref<BonusTier[]>([]);

// Phương thức nạp được tặng (khoá `bonus_methods`). null là quán chưa từng chọn:
// máy chủ tặng cho mọi phương thức, nên hiện tích hết và không gửi khoá này.
const bonusMethods = ref<string[] | null>(null);
const bonusMethodOptions = computed(() => [
  ...enabledMethods.value.map(m => ({ code: m.code, name: m.name })),
  { code: 'qr', name: $t('vnetPages.qrPay.methodQr') }
]);
const bonusMethodsModel = computed({
  get: () => bonusMethods.value ?? bonusMethodOptions.value.map(o => o.code),
  set: (v: string[]) => {
    bonusMethods.value = v;
  }
});

// Công tắc từng loại thông báo ở tab "Thông báo"; khoá lưu là `<loại>_enabled`.
const alertLabels = computed(() => ({
  topup: $t('vnetPages.settings.alertTopup'),
  order: $t('vnetPages.settings.alertOrder'),
  unpaid_left: $t('vnetPages.settings.alertUnpaidLeft'),
  gear_left: $t('vnetPages.settings.alertGearLeft'),
  session_ended: $t('vnetPages.settings.alertSessionEnded'),
  curfew: $t('vnetPages.settings.alertCurfew'),
  chat: $t('vnetPages.settings.alertChat')
}));

// Tab "Thanh toán" đọc qua GET /payment-methods thay vì /settings/payment: API
// đó đã điền sẵn danh sách mặc định khi quán chưa lưu lần nào.
const paymentMethods = ref<PaymentMethod[]>([]);

// Biểu mẫu đúng như lúc vừa nạp từ máy chủ. Khác đi là người dùng đang sửa dở:
// tải lại vì một thay đổi ở nơi khác lúc đó sẽ xoá mất những gì họ vừa gõ.
let savedForm = '';

function formSnapshot() {
  return JSON.stringify([settings, presets.value, bonusTiers.value, bonusMethods.value, paymentMethods.value]);
}

async function markSaved() {
  // Đợi các ô nhập chuẩn hoá giá trị vừa nạp (ElInputNumber kẹp về min/max)
  // để chính việc đó không bị tính là sửa dở.
  await nextTick();
  savedForm = formSnapshot();
}

// Cài đặt chỉ đổi qua PUT /settings/:group (kể cả phương thức thanh toán, nhóm
// "payment"). Sự kiện không nói nhóm nào nên tải lại tab đang mở, trừ lúc đang
// sửa dở hay đang lưu.
const { resume } = useRealtimeRefresh(['settings'], fetchSettings, {
  paused: () => saving.value || formSnapshot() !== savedForm
});

async function fetchPaymentMethods() {
  loading.value = true;
  try {
    const res: any = await client.get('/payment-methods');
    paymentMethods.value = (Array.isArray(res) ? res : []).map((m: PaymentMethod) => ({ ...m }));
  } catch (e: any) {
    ElMessage.error(e?.message || $t('vnetPages.settings.messages.saveError'));
  } finally {
    loading.value = false;
  }
}

function addPaymentMethod() {
  paymentMethods.value.push({ code: '', name: '', enabled: true });
}

function parsePresets(raw: unknown): number[] {
  if (Array.isArray(raw)) return raw.map(Number).filter(n => Number.isFinite(n));
  if (typeof raw !== 'string' || !raw) return [];
  try {
    const parsed = JSON.parse(raw);
    const list = Array.isArray(parsed) ? parsed : parsed?.values;
    return Array.isArray(list) ? list.map(Number).filter(n => Number.isFinite(n)) : [];
  } catch {
    return [];
  }
}

function parseBonusTiers(raw: unknown): BonusTier[] {
  let list: unknown = raw;
  if (typeof raw === 'string') {
    try {
      list = raw ? JSON.parse(raw) : [];
    } catch {
      list = [];
    }
  }
  if (!Array.isArray(list)) return [];
  return list.map((t: any) => ({
    min: Number(t?.min) || 0,
    type: t?.type === 'percent' ? 'percent' : 'fixed',
    value: Number(t?.value) || 0
  }));
}

function parseBonusMethods(raw: unknown): string[] | null {
  let list: unknown = raw;
  if (typeof raw === 'string') {
    try {
      list = JSON.parse(raw);
    } catch {
      return null;
    }
  }
  return Array.isArray(list) ? list.map(String) : null;
}

function addBonusTier() {
  const last = bonusTiers.value.at(-1);
  bonusTiers.value.push({ min: last ? last.min + 50000 : 50000, type: 'fixed', value: 10000 });
}

function removeBonusTier(idx: number) {
  bonusTiers.value.splice(idx, 1);
}

async function fetchSettings() {
  if (activeTab.value === 'payment') {
    await fetchPaymentMethods();
    await markSaved();
    resume();
    return;
  }
  loading.value = true;
  // Mỗi tab là một nhóm cài đặt riêng; xoá sạch khoá của tab trước để không
  // lẫn khoá nhóm này sang nhóm kia lúc bấm Lưu.
  Object.keys(settings).forEach(k => Reflect.deleteProperty(settings, k));
  presets.value = [];
  bonusTiers.value = [];
  bonusMethods.value = null;
  try {
    // The API returns a list of {key, value} rows, not an object. Assigning the
    // list straight onto a reactive object produced numeric indices and left
    // every named field undefined, so the form always rendered empty.
    const res: any = await client.get(`/settings/${activeTab.value}`);
    const rows: any[] = Array.isArray(res) ? res : res?.items || [];
    rows.forEach(row => {
      if (row?.key !== undefined) settings[row.key] = row.value;
    });
    if (activeTab.value === 'topup') {
      presets.value = parsePresets(settings.presets);
      bonusTiers.value = parseBonusTiers(settings.bonus_tiers);
      bonusMethods.value = parseBonusMethods(settings.bonus_methods);
    }
    if (activeTab.value === 'limits') coerceNumbers();
    if (activeTab.value === 'features') applyFeatureDefaults();
    if (activeTab.value === 'client') applyClientDefaults();
    if (activeTab.value === 'qr_payment') applyQRDefaults();
    if (activeTab.value === 'alerts') applyAlertDefaults();
  } catch (e: any) {
    // A group with no rows yet is a normal first-run state, not an error:
    // the form stays blank and saving creates the rows.
    if (e?.status !== 404 && e?.message) ElMessage.error(e.message);
    if (activeTab.value === 'features') applyFeatureDefaults();
    if (activeTab.value === 'client') applyClientDefaults();
    if (activeTab.value === 'qr_payment') applyQRDefaults();
    if (activeTab.value === 'alerts') applyAlertDefaults();
  } finally {
    loading.value = false;
  }
  await markSaved();
  // Lúc đang tải, biểu mẫu bị xoá trắng nên trông như "sửa dở": sự kiện tới
  // đúng lúc đó đã bị hoãn — tải bù, không thì lỡ tới lần thay đổi sau.
  resume();
}

// Giá trị trong cột jsonb trở về dạng CHUỖI. ElInputNumber đòi số: đưa chuỗi
// vào thì Vue cảnh báo sai kiểu ở mọi lần mở tab, và phép tăng/giảm làm việc
// trên một thứ không phải số.
function coerceNumbers() {
  [
    'max_bookings_per_day',
    'max_bookings_per_member',
    'cancel_before_minutes',
    'max_debt',
    'min_session_charge'
  ].forEach(k => {
    const n = Number(settings[k]);
    settings[k] = settings[k] === '' || settings[k] === undefined || Number.isNaN(n) ? undefined : n;
  });
}

// Nhóm "features" chưa tồn tại cho tới lần Lưu đầu tiên, và backend mặc định
// BẬT khi thiếu khoá. Không điền mặc định ở đây thì công tắc hiện TẮT trong khi
// tính năng vẫn đang chạy — hai bên nói ngược nhau.
function applyFeatureDefaults() {
  ['attendance_enabled', 'feedback_enabled'].forEach(k => {
    if (settings[k] !== 'true' && settings[k] !== 'false') settings[k] = 'true';
  });
  // Xác thực 2 bước thì ngược lại: backend mặc định TẮT.
  if (settings.two_factor_required !== 'true' && settings.two_factor_required !== 'false') {
    settings.two_factor_required = 'false';
  }
}

// Nhóm "client" cũng chưa tồn tại cho tới lần Lưu đầu tiên; máy chủ dùng mặc
// định khởi động lại / 60 giây / 300 giây. Điền đúng các mặc định đó để form
// không hiện trống trong khi chính sách vẫn đang chạy.
function applyClientDefaults() {
  if (settings.tamper_action !== 'restart' && settings.tamper_action !== 'shutdown') settings.tamper_action = 'restart';
  const lock = Number(settings.offline_lock_seconds);
  settings.offline_lock_seconds = Number.isFinite(lock) && lock > 0 ? lock : 60;
  const reboot = Number(settings.offline_reboot_seconds);
  settings.offline_reboot_seconds =
    settings.offline_reboot_seconds === undefined || settings.offline_reboot_seconds === '' || !Number.isFinite(reboot)
      ? 300
      : reboot;
  if (settings.idle_action !== 'shutdown' && settings.idle_action !== 'standby') settings.idle_action = 'shutdown';
  // Phím nóng Alt+K mặc định TẮT; khoảng đổi hình nền là số (cột lưu chuỗi).
  if (settings.close_hotkey !== 'true' && settings.close_hotkey !== 'false') settings.close_hotkey = 'false';
  // Lịch sử web mặc định BẬT, giữ 30 ngày: khớp webHistoryDays ở máy chủ.
  if (settings.web_history_enabled !== 'false') settings.web_history_enabled = 'true';
  const whDays = Number(settings.web_history_days);
  settings.web_history_days = Number.isFinite(whDays) && whDays >= 1 ? whDays : 30;
  const wp = Number(settings.wallpaper_interval_seconds);
  settings.wallpaper_interval_seconds = Number.isFinite(wp) && wp > 0 ? wp : 0;
  const idle = Number(settings.idle_shutdown_minutes);
  settings.idle_shutdown_minutes =
    settings.idle_shutdown_minutes === undefined || settings.idle_shutdown_minutes === '' || !Number.isFinite(idle)
      ? 5
      : idle;
}

// Nhóm "qr_payment": máy chủ mặc định TẮT, chỉ gợi ý (không tự duyệt), mã sống 10 phút.
function applyQRDefaults() {
  ['enabled', 'auto_confirm'].forEach(k => {
    if (settings[k] !== 'true' && settings[k] !== 'false') settings[k] = 'false';
  });
  if (!settings.bank) settings.bank = 'mb';
  const m = Number(settings.expire_minutes);
  settings.expire_minutes = Number.isFinite(m) && m >= 3 ? m : 10;
}

// Nhóm "alerts": điền đúng giá trị mà trang quản trị đang chạy khi quán chưa lưu.
function applyAlertDefaults() {
  const a = parseAlertSettings(settings);
  settings.repeat_count = a.count;
  settings.repeat_seconds = a.seconds;
  ALERT_TYPES.forEach(type => {
    settings[`${type}_enabled`] = String(a.enabled[type]);
  });
}

// Hình nền máy trạm lưu thành một chuỗi nhiều dòng (mỗi dòng một đường dẫn /uploads/...); trang giữ nó dạng danh sách để
// thêm và bỏ từng ảnh.
const wallpaperList = computed(() =>
  String(settings.wallpaper_urls || '')
    .split('\n')
    .map(s => s.trim())
    .filter(Boolean)
);
const newWallpaper = ref('');
watch(newWallpaper, url => {
  if (!url) return;
  settings.wallpaper_urls = [...wallpaperList.value, url].join('\n');
  newWallpaper.value = '';
});
function removeWallpaper(i: number) {
  const list = [...wallpaperList.value];
  list.splice(i, 1);
  settings.wallpaper_urls = list.join('\n');
}

function addPreset() {
  presets.value.push(10000);
}

function removePreset(idx: number) {
  presets.value.splice(idx, 1);
}

async function handleSave() {
  saving.value = true;
  let body: Record<string, any> = { ...settings };
  if (activeTab.value === 'topup') {
    // Máy khách đọc đúng khoá `presets` của nhóm `topup`; giữ nguyên dạng
    // {"values": [...]} mà seed đang lưu để không phải chạy lại seed.
    body = {
      presets: { values: [...presets.value].sort((a, b) => a - b) },
      bonus_tiers: bonusTiers.value,
      ...(bonusMethods.value ? { bonus_methods: bonusMethods.value } : {})
    };
  } else if (activeTab.value === 'payment') {
    body = { methods: paymentMethods.value };
  }
  try {
    await client.put(`/settings/${activeTab.value}`, body);
    ElMessage.success($t('vnetPages.settings.messages.saveSuccess'));
    if (activeTab.value === 'client') settings.local_admin_password = '';
    if (activeTab.value === 'topup') await fetchSettings();
    if (activeTab.value === 'payment') {
      // Máy chủ sinh mã cho dòng mới; tải lại để thấy mã, và để các trang
      // nhận tiền đang mở dùng ngay danh sách mới.
      await fetchPaymentMethods();
      await reloadPaymentMethods();
    }
    // Biểu mẫu giờ đã khớp với máy chủ, không còn là "sửa dở".
    await markSaved();
  } catch (e: any) {
    ElMessage.error(e.message || $t('vnetPages.settings.messages.saveError'));
  } finally {
    saving.value = false;
    // Sự kiện tới trong lúc lưu (của chính lần lưu này hay của ai khác) đã bị
    // hoãn: tải bù.
    resume();
  }
}

onMounted(() => {
  fetchSettings();
});
</script>

<template>
  <div>
    <ElCard v-loading="loading" class="dt-dinh">
      <template #header>
        <div style="display: flex; justify-content: space-between; align-items: center">
          <span>{{ $t('vnetPages.settings.title') }}</span>
          <ElButton v-if="hasAuth('settings.edit')" type="primary" :loading="saving" @click="handleSave">
            {{ $t('vnetPages.common.save') }}
          </ElButton>
        </div>
      </template>
      <ElTabs v-model="activeTab" @tab-change="fetchSettings">
        <ElTabPane :label="$t('vnetPages.settings.general')" name="general">
          <ElForm :model="settings" label-width="180px" label-position="left">
            <ElFormItem :label="$t('vnetPages.settings.storeName')">
              <ElInput v-model="settings.store_name" />
            </ElFormItem>
            <ElFormItem :label="$t('vnetPages.settings.menuLogo')">
              <ImageUpload :model-value="settings.menu_logo || ''" @update:model-value="(v: string) => (settings.menu_logo = v)" />
              <div style="color: var(--el-text-color-secondary); font-size: 12px; line-height: 1.5">
                {{ $t('vnetPages.settings.menuLogoHint') }}
              </div>
            </ElFormItem>
            <ElFormItem :label="$t('vnetPages.settings.address')">
              <ElInput v-model="settings.store_address" type="textarea" :rows="2" />
            </ElFormItem>
            <ElFormItem :label="$t('vnetPages.settings.phone')">
              <ElInput v-model="settings.store_phone" />
            </ElFormItem>
            <!-- Đã bỏ hai ô "Email cửa hàng" và "Múi giờ": không nơi nào đọc
                 chúng. Hoá đơn chỉ in tên/địa chỉ/điện thoại, còn toàn bộ mốc
                 thời gian của backend neo cứng Asia/Ho_Chi_Minh trong
                 utils.VietnamLocation(). Ô Múi giờ nguy hiểm hơn vì trông như
                 có tác dụng: đổi xong người vận hành tưởng báo cáo đã đổi theo. -->
          </ElForm>
        </ElTabPane>

        <ElTabPane :label="$t('vnetPages.settings.limits')" name="limits">
          <ElAlert type="info" :closable="false" show-icon style="margin-bottom: 16px">
            {{ $t('vnetPages.settings.limitsHint') }}
          </ElAlert>
          <ElForm :model="settings" label-width="180px" label-position="left">
            <ElFormItem :label="$t('vnetPages.settings.maxBookingsPerDay')">
              <ElInputNumber v-model="settings.max_bookings_per_day" :min="0" style="width: 100%" />
            </ElFormItem>
            <ElFormItem :label="$t('vnetPages.settings.maxBookingsPerMember')">
              <ElInputNumber v-model="settings.max_bookings_per_member" :min="0" style="width: 100%" />
            </ElFormItem>
            <ElFormItem :label="$t('vnetPages.settings.cancelBeforeMinutes')">
              <ElInputNumber v-model="settings.cancel_before_minutes" :min="0" style="width: 100%" />
            </ElFormItem>
            <ElFormItem :label="$t('vnetPages.settings.maxDebt')">
              <ElInputNumber
                v-bind="moneyInput"
                v-model="settings.max_debt"
                :min="0"
                :step="10000"
                :precision="0"
                style="width: 100%"
              />
            </ElFormItem>
            <ElFormItem :label="$t('vnetPages.settings.minSessionCharge')">
              <ElInputNumber
                v-bind="moneyInput"
                v-model="settings.min_session_charge"
                :min="0"
                :step="1000"
                :precision="0"
                style="width: 100%"
              />
              <div style="color: var(--el-text-color-secondary); font-size: 12px; line-height: 1.5">
                {{ $t('vnetPages.settings.minSessionChargeHint') }}
              </div>
            </ElFormItem>
          </ElForm>
        </ElTabPane>

        <ElTabPane :label="$t('vnetPages.settings.invoice')" name="invoice">
          <ElAlert type="info" :closable="false" show-icon style="margin-bottom: 16px">
            {{ $t('vnetPages.settings.invoiceHint') }}
          </ElAlert>
          <ElForm :model="settings" label-width="180px" label-position="left">
            <ElFormItem :label="$t('vnetPages.settings.invoiceTitle')">
              <ElInput v-model="settings.invoice_title" />
            </ElFormItem>
            <ElFormItem :label="$t('vnetPages.settings.invoiceFooter')">
              <ElInput v-model="settings.invoice_footer" type="textarea" :rows="2" />
            </ElFormItem>
            <ElFormItem :label="$t('vnetPages.settings.taxCode')">
              <ElInput v-model="settings.tax_code" />
            </ElFormItem>
          </ElForm>
        </ElTabPane>

        <ElTabPane :label="$t('vnetPages.settings.topup')" name="topup">
          <ElAlert type="info" :closable="false" show-icon style="margin-bottom: 16px">
            {{ $t('vnetPages.settings.topupHint') }}
          </ElAlert>
          <ElForm label-width="180px" label-position="left">
            <ElFormItem :label="$t('vnetPages.settings.topupPresets')">
              <div style="display: flex; flex-wrap: wrap; gap: 8px; width: 100%">
                <div v-for="(_, idx) in presets" :key="idx" style="display: flex; gap: 4px">
                  <ElInputNumber
                    v-bind="moneyInput"
                    v-model="presets[idx]"
                    :min="1000"
                    :step="10000"
                    style="width: 150px"
                  />
                  <ElButton type="danger" plain @click="removePreset(idx)">
                    {{ $t('vnetPages.common.delete') }}
                  </ElButton>
                </div>
                <ElButton @click="addPreset">{{ $t('vnetPages.settings.addPreset') }}</ElButton>
              </div>
            </ElFormItem>
            <ElFormItem :label="$t('vnetPages.settings.topupBonus')">
              <div style="width: 100%">
                <ElAlert type="info" :closable="false" style="margin-bottom: 8px">
                  {{ $t('vnetPages.settings.topupBonusHint') }}
                </ElAlert>
                <div style="display: flex; flex-wrap: wrap; align-items: center; gap: 4px 12px; margin-bottom: 8px">
                  <span>{{ $t('vnetPages.settings.topupBonusMethods') }}:</span>
                  <ElCheckboxGroup v-model="bonusMethodsModel">
                    <ElCheckbox v-for="m in bonusMethodOptions" :key="m.code" :value="m.code" :label="m.name" />
                  </ElCheckboxGroup>
                </div>
                <ElTable v-if="bonusTiers.length" :data="bonusTiers" border style="width: 100%; margin-bottom: 8px">
                  <ElTableColumn :label="$t('vnetPages.settings.topupBonusMin')" min-width="170">
                    <template #default="{ row }">
                      <ElInputNumber
                        v-bind="moneyInput"
                        v-model="row.min"
                        :min="1000"
                        :step="10000"
                        style="width: 150px"
                      />
                    </template>
                  </ElTableColumn>
                  <ElTableColumn :label="$t('vnetPages.settings.topupBonusType')" min-width="150">
                    <template #default="{ row }">
                      <ElSelect v-model="row.type" style="width: 140px">
                        <ElOption value="fixed" :label="$t('vnetPages.settings.topupBonusFixed')" />
                        <ElOption value="percent" :label="$t('vnetPages.settings.topupBonusPercent')" />
                      </ElSelect>
                    </template>
                  </ElTableColumn>
                  <ElTableColumn :label="$t('vnetPages.settings.topupBonusValue')" min-width="170">
                    <template #default="{ row }">
                      <ElInputNumber
                        v-if="row.type === 'fixed'"
                        v-bind="moneyInput"
                        v-model="row.value"
                        :min="1"
                        :step="10000"
                        style="width: 150px"
                      />
                      <ElInputNumber v-else v-model="row.value" :min="1" :max="1000" :step="10" style="width: 150px" />
                    </template>
                  </ElTableColumn>
                  <ElTableColumn width="90">
                    <template #default="{ $index }">
                      <ElButton type="danger" plain @click="removeBonusTier($index)">
                        {{ $t('vnetPages.common.delete') }}
                      </ElButton>
                    </template>
                  </ElTableColumn>
                </ElTable>
                <ElButton @click="addBonusTier">{{ $t('vnetPages.settings.addTopupBonus') }}</ElButton>
              </div>
            </ElFormItem>
          </ElForm>
        </ElTabPane>

        <ElTabPane :label="$t('vnetPages.settings.payment')" name="payment">
          <ElAlert type="info" :closable="false" show-icon style="margin-bottom: 16px">
            {{ $t('vnetPages.settings.paymentHint') }}
          </ElAlert>
          <ElTable :data="paymentMethods" border style="width: 100%; margin-bottom: 12px">
            <ElTableColumn :label="$t('vnetPages.settings.paymentName')" min-width="200">
              <template #default="{ row }">
                <ElInput v-model="row.name" maxlength="50" />
              </template>
            </ElTableColumn>
            <ElTableColumn :label="$t('vnetPages.settings.paymentCode')" width="180">
              <template #default="{ row }">
                <span v-if="row.code">{{ row.code }}</span>
                <span v-else style="color: var(--el-text-color-secondary)">
                  {{ $t('vnetPages.settings.paymentCodeAuto') }}
                </span>
              </template>
            </ElTableColumn>
            <ElTableColumn :label="$t('vnetPages.settings.paymentEnabled')" width="110" align="center">
              <template #default="{ row }">
                <ElSwitch v-model="row.enabled" :disabled="row.code === 'cash'" />
              </template>
            </ElTableColumn>
            <ElTableColumn width="100" align="center">
              <!--
                Chỉ xoá được dòng chưa lưu. Dòng đã lưu có thể đã nằm trong lịch
                sử giao dịch; xoá đi thì lịch sử chỉ còn hiện mã. Muốn ngừng dùng
                thì tắt.
              -->
              <template #default="{ row, $index }">
                <ElButton v-if="!row.code" type="danger" plain size="small" @click="paymentMethods.splice($index, 1)">
                  {{ $t('vnetPages.common.delete') }}
                </ElButton>
              </template>
            </ElTableColumn>
          </ElTable>
          <ElButton @click="addPaymentMethod">{{ $t('vnetPages.settings.addPaymentMethod') }}</ElButton>
        </ElTabPane>

        <ElTabPane :label="$t('vnetPages.qrPay.tab')" name="qr_payment">
          <ElAlert type="info" :closable="false" show-icon style="margin-bottom: 16px">
            {{ $t('vnetPages.qrPay.hint') }}
          </ElAlert>
          <ElForm label-width="200px" class="max-w-640px">
            <ElFormItem :label="$t('vnetPages.qrPay.enabled')">
              <ElSwitch v-model="settings.enabled" active-value="true" inactive-value="false" />
            </ElFormItem>
            <ElFormItem :label="$t('vnetPages.qrPay.bank')">
              <ElRadioGroup v-model="settings.bank">
                <ElRadioButton value="mb">MB Bank</ElRadioButton>
                <ElRadioButton value="vcb">Vietcombank</ElRadioButton>
              </ElRadioGroup>
            </ElFormItem>
            <ElFormItem :label="$t('vnetPages.qrPay.accountNo')">
              <ElInput v-model="settings.account_no" maxlength="19" inputmode="numeric" />
            </ElFormItem>
            <ElFormItem :label="$t('vnetPages.qrPay.accountName')">
              <ElInput v-model="settings.account_name" maxlength="50" />
              <div class="form-hint">{{ $t('vnetPages.qrPay.accountNameHint') }}</div>
            </ElFormItem>
            <ElFormItem :label="$t('vnetPages.qrPay.expireMinutes')">
              <ElInputNumber v-model="settings.expire_minutes" :min="3" :max="60" />
            </ElFormItem>
            <ElFormItem :label="$t('vnetPages.qrPay.autoConfirm')">
              <ElSwitch v-model="settings.auto_confirm" active-value="true" inactive-value="false" />
              <div class="form-hint">{{ $t('vnetPages.qrPay.autoConfirmHint') }}</div>
            </ElFormItem>
          </ElForm>
        </ElTabPane>

        <ElTabPane :label="$t('vnetPages.settings.alerts')" name="alerts">
          <ElAlert type="info" :closable="false" show-icon class="mb-16px">
            {{ $t('vnetPages.settings.alertsHint') }}
          </ElAlert>
          <ElForm label-width="260px" label-position="left">
            <ElFormItem :label="$t('vnetPages.settings.alertRepeatCount')">
              <ElInputNumber
                v-model="settings.repeat_count"
                :min="ALERT_LIMITS.count.min"
                :max="ALERT_LIMITS.count.max"
                :precision="0"
                value-on-clear="min"
              />
              <div class="form-hint">{{ $t('vnetPages.settings.alertRepeatCountHint') }}</div>
            </ElFormItem>
            <ElFormItem :label="$t('vnetPages.settings.alertRepeatSeconds')">
              <ElInputNumber
                v-model="settings.repeat_seconds"
                :min="ALERT_LIMITS.seconds.min"
                :max="ALERT_LIMITS.seconds.max"
                :precision="0"
                value-on-clear="min"
              />
              <div class="form-hint">{{ $t('vnetPages.settings.alertRepeatSecondsHint', ALERT_LIMITS.seconds) }}</div>
            </ElFormItem>
            <ElDivider content-position="left">{{ $t('vnetPages.settings.alertToggles') }}</ElDivider>
            <div class="form-hint mb-12px">{{ $t('vnetPages.settings.alertTogglesHint') }}</div>
            <ElFormItem v-for="type in ALERT_TYPES" :key="type" :label="alertLabels[type]">
              <ElSwitch
                :model-value="settings[`${type}_enabled`] ?? 'true'"
                active-value="true"
                inactive-value="false"
                @update:model-value="(v: any) => (settings[`${type}_enabled`] = v)"
              />
            </ElFormItem>
          </ElForm>
        </ElTabPane>

        <ElTabPane :label="$t('vnetPages.settings.features')" name="features">
          <ElAlert type="info" :closable="false" show-icon style="margin-bottom: 16px">
            {{ $t('vnetPages.settings.featuresHint') }}
          </ElAlert>
          <ElForm label-width="220px" label-position="left">
            <ElFormItem :label="$t('vnetPages.settings.attendanceEnabled')">
              <!--
                active-value/inactive-value là CHUỖI, không phải boolean. Giá trị
                lưu trong cột jsonb trở về dạng chuỗi, nên "false" là chuỗi khác
                rỗng: bind kiểu boolean thì công tắc luôn hiện "bật" và không bao
                giờ tắt được gì.
              -->
              <!--
                ElTabs dựng sẵn mọi pane, nên hai công tắc này tồn tại cả khi
                đang mở tab khác — lúc đó khoá chưa nạp và ElSwitch cảnh báo
                "model-value must be active-value or inactive-value". Mặc định
                "true" khớp với mặc định BẬT của backend.
              -->
              <ElSwitch
                :model-value="settings.attendance_enabled ?? 'true'"
                active-value="true"
                inactive-value="false"
                @update:model-value="(v: any) => (settings.attendance_enabled = v)"
              />
            </ElFormItem>
            <ElFormItem :label="$t('vnetPages.settings.feedbackEnabled')">
              <ElSwitch
                :model-value="settings.feedback_enabled ?? 'true'"
                active-value="true"
                inactive-value="false"
                @update:model-value="(v: any) => (settings.feedback_enabled = v)"
              />
            </ElFormItem>
            <ElFormItem :label="$t('vnetPages.settings.twoFactorRequired')">
              <div>
                <ElSwitch
                  :model-value="settings.two_factor_required ?? 'false'"
                  active-value="true"
                  inactive-value="false"
                  @update:model-value="(v: any) => (settings.two_factor_required = v)"
                />
                <div class="text-12px text-gray-500 leading-18px">{{ $t('vnetPages.settings.twoFactorHint') }}</div>
              </div>
            </ElFormItem>
          </ElForm>
        </ElTabPane>

        <ElTabPane :label="$t('vnetPages.settings.client')" name="client">
          <ElAlert type="info" :closable="false" show-icon style="margin-bottom: 16px">
            {{ $t('vnetPages.settings.clientHint') }}
          </ElAlert>
          <ElForm label-width="260px" label-position="left">
            <ElFormItem :label="$t('vnetPages.settings.tamperAction')">
              <!-- Mặc định "restart" khi khoá chưa nạp: ElTabs dựng sẵn mọi pane. -->
              <ElRadioGroup
                :model-value="settings.tamper_action ?? 'restart'"
                @update:model-value="(v: any) => (settings.tamper_action = v)"
              >
                <ElRadio value="restart">{{ $t('vnetPages.settings.tamperRestart') }}</ElRadio>
                <ElRadio value="shutdown">{{ $t('vnetPages.settings.tamperShutdown') }}</ElRadio>
              </ElRadioGroup>
            </ElFormItem>
            <ElFormItem :label="$t('vnetPages.settings.offlineLockSeconds')">
              <ElInputNumber v-model="settings.offline_lock_seconds" :min="30" :step="10" style="width: 100%" />
            </ElFormItem>
            <ElFormItem :label="$t('vnetPages.settings.offlineRebootSeconds')">
              <ElInputNumber v-model="settings.offline_reboot_seconds" :min="0" :step="30" style="width: 100%" />
              <div style="color: var(--el-text-color-secondary); font-size: 12px; line-height: 1.5">
                {{ $t('vnetPages.settings.offlineRebootHint') }}
              </div>
            </ElFormItem>
            <ElFormItem :label="$t('vnetPages.settings.idleShutdownMinutes')">
              <ElInputNumber v-model="settings.idle_shutdown_minutes" :min="0" :max="1440" :step="1" style="width: 100%" />
              <div style="color: var(--el-text-color-secondary); font-size: 12px; line-height: 1.5">
                {{ $t('vnetPages.settings.idleShutdownHint') }}
              </div>
            </ElFormItem>
            <ElFormItem :label="$t('vnetPages.settings.idleAction')">
              <ElRadioGroup
                :model-value="settings.idle_action ?? 'shutdown'"
                @update:model-value="(v: any) => (settings.idle_action = v)"
              >
                <ElRadio value="shutdown">{{ $t('vnetPages.settings.idleActionShutdown') }}</ElRadio>
                <ElRadio value="standby">{{ $t('vnetPages.settings.idleActionStandby') }}</ElRadio>
              </ElRadioGroup>
              <div style="color: var(--el-text-color-secondary); font-size: 12px; line-height: 1.5">
                {{ $t('vnetPages.settings.idleActionHint') }}
              </div>
            </ElFormItem>
            <ElDivider content-position="left">{{ $t('vnetPages.settings.blockedAppsTitle') }}</ElDivider>
            <ElFormItem :label="$t('vnetPages.settings.blockedApps')">
              <ElInput
                v-model="settings.blocked_apps"
                type="textarea"
                :rows="5"
                :placeholder="$t('vnetPages.settings.blockedAppsPlaceholder')"
              />
              <div style="color: var(--el-text-color-secondary); font-size: 12px; line-height: 1.5">
                {{ $t('vnetPages.settings.blockedAppsHint') }}
              </div>
            </ElFormItem>
            <ElDivider content-position="left">{{ $t('vnetPages.settings.hiddenShortcutsTitle') }}</ElDivider>
            <ElFormItem :label="$t('vnetPages.settings.hiddenShortcuts')">
              <ElInput
                v-model="settings.hidden_shortcuts"
                type="textarea"
                :rows="3"
                :placeholder="$t('vnetPages.settings.hiddenShortcutsPlaceholder')"
              />
              <div style="color: var(--el-text-color-secondary); font-size: 12px; line-height: 1.5">
                {{ $t('vnetPages.settings.hiddenShortcutsHint') }}
              </div>
            </ElFormItem>
            <ElDivider content-position="left">{{ $t('vnetPages.settings.wallpaperTitle') }}</ElDivider>
            <ElFormItem :label="$t('vnetPages.settings.wallpapers')">
              <div style="display: flex; flex-wrap: wrap; gap: 12px; align-items: center">
                <div v-for="(url, i) in wallpaperList" :key="url" class="wallpaper-item">
                  <ElImage :src="url" fit="cover" style="width: 120px; height: 68px; border-radius: 6px" />
                  <ElButton size="small" type="danger" circle class="wallpaper-remove" @click="removeWallpaper(i)">×</ElButton>
                </div>
                <ImageUpload v-if="wallpaperList.length < 20" v-model="newWallpaper" />
              </div>
              <div style="color: var(--el-text-color-secondary); font-size: 12px; line-height: 1.5">
                {{ $t('vnetPages.settings.wallpaperHint') }}
              </div>
            </ElFormItem>
            <ElFormItem :label="$t('vnetPages.settings.wallpaperInterval')">
              <ElInputNumber v-model="settings.wallpaper_interval_seconds" :min="0" :max="86400" :step="30" style="width: 100%" />
              <div style="color: var(--el-text-color-secondary); font-size: 12px; line-height: 1.5">
                {{ $t('vnetPages.settings.wallpaperIntervalHint') }}
              </div>
            </ElFormItem>
            <ElDivider content-position="left">{{ $t('vnetPages.settings.startupTitle') }}</ElDivider>
            <ElFormItem :label="$t('vnetPages.settings.startupApps')">
              <ElInput
                v-model="settings.startup_apps"
                type="textarea"
                :rows="4"
                :placeholder="$t('vnetPages.settings.startupAppsPlaceholder')"
              />
              <div style="color: var(--el-text-color-secondary); font-size: 12px; line-height: 1.5">
                {{ $t('vnetPages.settings.startupAppsHint') }}
              </div>
            </ElFormItem>
            <ElDivider content-position="left">{{ $t('vnetPages.settings.closeTitle') }}</ElDivider>
            <ElFormItem :label="$t('vnetPages.settings.closeHotkey')">
              <ElSwitch
                :model-value="settings.close_hotkey === 'true'"
                @update:model-value="(v: any) => (settings.close_hotkey = v ? 'true' : 'false')"
              />
              <div style="color: var(--el-text-color-secondary); font-size: 12px; line-height: 1.5; margin-left: 12px">
                {{ $t('vnetPages.settings.closeHotkeyHint') }}
              </div>
            </ElFormItem>
            <ElFormItem :label="$t('vnetPages.settings.closeExclude')">
              <ElInput
                v-model="settings.close_exclude"
                type="textarea"
                :rows="3"
                :placeholder="$t('vnetPages.settings.closeExcludePlaceholder')"
              />
              <div style="color: var(--el-text-color-secondary); font-size: 12px; line-height: 1.5">
                {{ $t('vnetPages.settings.closeExcludeHint') }}
              </div>
            </ElFormItem>
            <ElDivider content-position="left">{{ $t('vnetPages.settings.webHistoryTitle') }}</ElDivider>
            <ElFormItem :label="$t('vnetPages.settings.webHistoryEnabled')">
              <ElSwitch
                :model-value="settings.web_history_enabled === 'true'"
                @update:model-value="(v: any) => (settings.web_history_enabled = v ? 'true' : 'false')"
              />
              <div class="text-12px text-[var(--el-text-color-secondary)] leading-normal">
                {{ $t('vnetPages.settings.webHistoryHint') }}
              </div>
            </ElFormItem>
            <ElFormItem :label="$t('vnetPages.settings.webHistoryDays')">
              <ElInputNumber v-model="settings.web_history_days" :min="1" :max="365" :step="1" class="w-full" />
              <div class="text-12px text-[var(--el-text-color-secondary)] leading-normal">
                {{ $t('vnetPages.settings.webHistoryDaysHint') }}
              </div>
            </ElFormItem>
            <ElDivider content-position="left">{{ $t('vnetPages.settings.networkLinesTitle') }}</ElDivider>
            <ElFormItem :label="$t('vnetPages.settings.networkLines')">
              <ElInput
                v-model="settings.network_lines"
                type="textarea"
                :rows="3"
                :placeholder="$t('vnetPages.settings.networkLinesPlaceholder')"
              />
              <div style="color: var(--el-text-color-secondary); font-size: 12px; line-height: 1.5">
                {{ $t('vnetPages.settings.networkLinesHint') }}
              </div>
            </ElFormItem>
            <ElDivider content-position="left">{{ $t('vnetPages.settings.riotMetadataTitle') }}</ElDivider>
            <ElFormItem :label="$t('vnetPages.settings.riotMetadataSource')">
              <ElInput
                v-model="settings.riot_metadata_source"
                :placeholder="$t('vnetPages.settings.riotMetadataPlaceholder')"
                clearable
              />
              <div style="color: var(--el-text-color-secondary); font-size: 12px; line-height: 1.5">
                {{ $t('vnetPages.settings.riotMetadataHint') }}
              </div>
            </ElFormItem>
            <ElDivider content-position="left">{{ $t('vnetPages.settings.localAdminTitle') }}</ElDivider>
            <ElAlert type="info" :closable="false" show-icon style="margin-bottom: 16px">
              {{ $t('vnetPages.settings.localAdminHint') }}
            </ElAlert>
            <ElFormItem :label="$t('vnetPages.settings.localAdminUsername')">
              <ElInput v-model="settings.local_admin_username" autocomplete="off" clearable />
            </ElFormItem>
            <!-- Máy chủ chỉ giữ băm, không bao giờ trả mật khẩu về: để trống là giữ nguyên. -->
            <ElFormItem :label="$t('vnetPages.settings.localAdminPassword')">
              <ElInput
                v-model="settings.local_admin_password"
                type="password"
                show-password
                autocomplete="new-password"
                :placeholder="$t('vnetPages.settings.localAdminPasswordPlaceholder')"
              />
            </ElFormItem>
          </ElForm>
        </ElTabPane>
      </ElTabs>

      <!--
        Tab "Máy in" đã gỡ: bốn ô ở đó không service nào đọc, và chúng mâu thuẫn
        với trang Máy in vốn đọc từ bảng printer_configs — khai một loại máy in ở
        đây rồi in ra máy khác là chuyện đã xảy ra được.
      -->
      <ElAlert type="info" :closable="false" show-icon style="margin-top: 8px">
        {{ $t('vnetPages.settings.printerMoved') }}
      </ElAlert>
    </ElCard>
  </div>
</template>

<style scoped>
.form-hint {
  width: 100%;
  font-size: 12px;
  line-height: 1.5;
  color: var(--el-text-color-secondary);
}
.wallpaper-item {
  position: relative;
}
.wallpaper-remove {
  position: absolute;
  top: -8px;
  right: -8px;
}
</style>
