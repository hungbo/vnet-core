<template>
	<!--
		Nạp tiền / mua combo bằng QR ngay ở màn hình khoá, khi chưa ai đăng nhập. Ba bước:
		chọn (nạp bao nhiêu hay combo nào, tài khoản nào) → mã QR → tiền về thì vào máy.
		Máy chủ tự xác nhận khi tiền về, không cần quầy duyệt. Vào máy đi đúng đường đăng
		nhập của màn hình khoá (emit login), nên mọi kiểm tra của Login vẫn áp dụng.
	-->
	<div class="lock-qr">
		<template v-if="buoc === 'chon'">
			<div class="seg" role="tablist">
				<button type="button" :class="{ active: loai === 'topup' }" :aria-pressed="loai === 'topup'" @click="loai = 'topup'">Nạp tiền</button>
				<button v-if="combos.length" type="button" :class="{ active: loai === 'combo' }" :aria-pressed="loai === 'combo'" @click="loai = 'combo'">Mua combo</button>
			</div>

			<template v-if="loai === 'topup'">
				<div class="section-label">Chọn số tiền nạp</div>
				<div class="preset-grid">
					<button
						v-for="amount in presets"
						:key="amount"
						type="button"
						:class="['preset-btn', { active: selectedAmount === amount }]"
						@click="selectedAmount = amount"
					>
						{{ money(amount) }}
					</button>
				</div>
				<span class="section-label">Hoặc nhập số tiền</span>
				<el-input-number
					v-model="customAmount"
					:min="1000"
					:step="10000"
					:precision="0"
					:formatter="nhomNghin"
					:parser="boDauCham"
					size="large"
					class="custom-amount"
					controls-position="right"
					@focus="selectedAmount = null"
				/>
			</template>
			<ComboPicker v-else v-model="comboId" :combos="combos" />

			<div class="section-label">Tài khoản</div>
			<div class="seg">
				<button type="button" :class="{ active: taiKhoan === 'cu' }" :aria-pressed="taiKhoan === 'cu'" @click="taiKhoan = 'cu'">Đã có tài khoản</button>
				<button type="button" :class="{ active: taiKhoan === 'moi' }" :aria-pressed="taiKhoan === 'moi'" @click="taiKhoan = 'moi'">Khách mới</button>
			</div>
			<el-form v-if="taiKhoan === 'cu'" class="acc-form" @submit.prevent="taoMa">
				<el-input v-model="user" placeholder="Tài khoản" size="large" clearable />
				<el-input v-model="pass" type="password" placeholder="Mật khẩu" size="large" show-password @keyup.enter="taoMa" />
			</el-form>
			<p v-else class="hint left">
				Chuyển khoản xong máy tự tạo tài khoản mới cho bạn và hiện tài khoản, mật khẩu
				trên màn hình.
			</p>

			<el-button type="primary" size="large" class="full-btn main-btn" :loading="dangTao" @click="taoMa">
				Tạo mã QR · {{ money(soTien) }}
			</el-button>
			<el-button size="large" class="full-btn" @click="$emit('close')">Quay lại đăng nhập</el-button>
		</template>

		<template v-else-if="buoc === 'qr'">
			<p class="qr-for">{{ moTaMa }}</p>
			<QrPayPanel
				:qr="qr"
				paid-title="Đã nhận"
				paid-text="Đang vào máy…"
				cancel-text="Huỷ, chọn lại"
				:poll="hoiMa"
				:cancel-request="huyMa"
				:poll-ms="3000"
				@paid="daTra"
				@retry="veChon(true)"
				@cancelled="veChon(false)"
			/>
		</template>

		<template v-else>
			<div class="paid-box">
				<strong>Đã nhận {{ money(qr.amount) }}</strong>
				<span>{{ qr.combo_name ? `Đã mua combo ${qr.combo_name}.` : 'Tiền đã cộng vào tài khoản.' }}</span>
			</div>
			<template v-if="qr.new_account">
				<dl class="cred">
					<div><dt>Tài khoản</dt><dd>{{ tenDangNhap || '…' }}</dd></div>
					<div><dt>Mật khẩu</dt><dd>{{ matKhau }}</dd></div>
				</dl>
				<p class="cred-note">Ghi lại để lần sau đăng nhập. Mật khẩu chỉ hiện lần này.</p>
			</template>
			<el-button
				type="primary"
				size="large"
				class="full-btn main-btn"
				:loading="loading"
				:disabled="!tenDangNhap"
				@click="vaoMay"
			>
				Vào máy<template v-if="demNguoc > 0"> ({{ demNguoc }})</template>
			</el-button>
			<p v-if="!tenDangNhap" class="hint">Đang lấy tài khoản từ máy chủ…</p>
		</template>
	</div>
</template>

<script setup lang="ts">
import { ref, computed, onUnmounted } from 'vue'
import { ElMessage } from 'element-plus'
import QrPayPanel from './QrPayPanel.vue'
import ComboPicker from './ComboPicker.vue'

declare const window: any
const api = () => window.go?.main?.App

// options: trả lời của GetKioskQROptions. username/password: những gì khách đã gõ ở ô
// đăng nhập, để khỏi gõ lại.
const props = defineProps<{
	options: any
	loading?: boolean
	username?: string
	password?: string
}>()
const emit = defineEmits<{
	login: [username: string, password: string]
	close: []
}>()

// Khách mới mà quên bấm: tự vào máy sau chừng này giây, đủ để chép tài khoản.
const TU_VAO_SAU_GIAY = 10
const MAC_DINH_NAP = [10000, 20000, 50000, 100000, 200000, 500000]

const presets = computed<number[]>(() => props.options?.topup_presets?.length ? props.options.topup_presets : MAC_DINH_NAP)
const combos = computed<any[]>(() => props.options?.combos || [])

const buoc = ref<'chon' | 'qr' | 'xong'>('chon')
const loai = ref<'topup' | 'combo'>('topup')
const selectedAmount = ref<number | null>(null)
const customAmount = ref(50000)
const comboId = ref(combos.value[0]?.id || '')
const taiKhoan = ref<'cu' | 'moi'>('cu')
const user = ref(props.username || '')
const pass = ref(props.password || '')
const dangTao = ref(false)
// Trả lời của RequestKioskQR: mã đang hiện, mã nhận (claim_token), mật khẩu mới.
const qr = ref<any>(null)
const tenDangNhap = ref('')
const matKhau = ref('')
const demNguoc = ref(0)
let dongHo: ReturnType<typeof setInterval> | undefined
let hoiTen: ReturnType<typeof setTimeout> | undefined

const comboChon = computed(() => combos.value.find(c => c.id === comboId.value))
const soTien = computed(() => loai.value === 'combo' ? (comboChon.value?.price || 0) : (selectedAmount.value || customAmount.value))

const moTaMa = computed(() => {
	const viec = qr.value?.combo_name ? `Mua combo ${qr.value.combo_name}` : `Nạp ${money(qr.value?.amount)}`
	return qr.value?.new_account ? `${viec} · tài khoản mới tạo khi tiền về` : `${viec} vào tài khoản ${user.value}`
})

// Ô số tiền hiện "1.000.000" thay vì "1000000", như cửa sổ Nạp tiền.
const nhomNghin = (v: string) => String(v ?? '').replace(/\B(?=(\d{3})+(?!\d))/g, '.')
const boDauCham = (v: string) => String(v ?? '').replace(/[^\d]/g, '')

function money(n: number) {
	return new Intl.NumberFormat('vi-VN', { style: 'currency', currency: 'VND' }).format(n || 0)
}

const loiCuaGo = (e: unknown) => String(e).replace(/^Error:\s*/, '')

async function taoMa() {
	if (dangTao.value) return
	if (loai.value === 'combo' && !comboChon.value) {
		ElMessage.warning('Chọn một combo')
		return
	}
	if (loai.value === 'topup' && (!soTien.value || soTien.value < 1000)) {
		ElMessage.warning('Chọn số tiền nạp')
		return
	}
	const cu = taiKhoan.value === 'cu'
	if (cu && (!user.value || !pass.value)) {
		ElMessage.warning('Nhập tài khoản và mật khẩu, hoặc chọn Khách mới')
		return
	}
	dangTao.value = true
	try {
		qr.value = JSON.parse(await api().RequestKioskQR(
			loai.value, loai.value === 'topup' ? soTien.value : 0, loai.value === 'combo' ? comboId.value : '',
			cu ? user.value : '', cu ? pass.value : '',
		))
		buoc.value = 'qr'
	} catch (e) {
		// Sai mật khẩu, tài khoản bị khoá, quán vừa tắt QR...: máy chủ đã nói bằng tiếng Việt.
		ElMessage.error(loiCuaGo(e))
	} finally {
		dangTao.value = false
	}
}

const hoiMa = () => api().GetKioskQR(qr.value.request_id, qr.value.claim_token)
const huyMa = () => api().CancelKioskQR(qr.value.request_id, qr.value.claim_token)

// Huỷ thì về chọn lại, giữ nguyên những gì đã gõ. Hết hạn thì có thể khách đã bỏ đi:
// xoá mật khẩu để người ngồi sau không bấm "hiện mật khẩu" ra được.
function veChon(hetHan: boolean) {
	if (hetHan) pass.value = ''
	qr.value = null
	buoc.value = 'chon'
	api()?.SetKioskQROpen?.(true) // khách còn đây, đang chọn lại: máy đợi thêm
}

// Tiền đã về. Tài khoản để đăng nhập là tên máy chủ trả (tài khoản cũ: tên chuẩn của nó;
// khách mới: tên vừa tạo); lần hỏi thấy "paid" thường đã mang sẵn, không thì hỏi thêm.
async function daTra(status?: any) {
	matKhau.value = qr.value.new_account ? (qr.value.new_password || '') : pass.value
	buoc.value = 'xong'
	await layTenDangNhap(status, 0)
}

async function layTenDangNhap(status: any, lan: number) {
	let s = status
	if (!s?.username) {
		try { s = JSON.parse(await hoiMa()) } catch { /* hỏi lại bên dưới */ }
	}
	if (s?.username) {
		tenDangNhap.value = s.username
		if (qr.value.new_account) batDemNguoc()
		else vaoMay()
		return
	}
	if (lan < 20) hoiTen = setTimeout(() => layTenDangNhap(null, lan + 1), 3000)
}

function batDemNguoc() {
	demNguoc.value = TU_VAO_SAU_GIAY
	clearInterval(dongHo)
	dongHo = setInterval(() => {
		if (--demNguoc.value <= 0) vaoMay()
	}, 1000)
}

// Đăng nhập lỗi (máy chủ chập chờn...) thì màn hình khoá báo lỗi và ở nguyên đây: nút Vào
// máy bấm lại được, tài khoản mới vẫn hiện.
function vaoMay() {
	clearInterval(dongHo)
	demNguoc.value = 0
	if (!tenDangNhap.value || props.loading) return
	emit('login', tenDangNhap.value, matKhau.value)
}

onUnmounted(() => {
	clearInterval(dongHo)
	clearTimeout(hoiTen)
})
</script>

<style scoped>
.lock-qr {
	display: flex;
	flex-direction: column;
	align-items: stretch;
}

.seg {
	display: grid;
	grid-auto-columns: 1fr;
	grid-auto-flow: column;
	gap: 4px;
	padding: 4px;
	margin-bottom: 14px;
	border: 1px solid var(--vnet-border);
	border-radius: 10px;
	background: var(--vnet-bg);
}

.seg button {
	height: 36px;
	border: none;
	border-radius: 7px;
	background: transparent;
	color: var(--vnet-text-muted);
	font-family: var(--vnet-font);
	font-size: 14px;
	font-weight: 500;
	cursor: pointer;
}

.seg button.active {
	background: var(--vnet-surface-2);
	color: var(--vnet-text);
	box-shadow: 0 0 0 1px var(--vnet-primary) inset;
}

.section-label {
	display: block;
	font-size: 13px;
	color: var(--vnet-text-muted);
	margin-bottom: 8px;
}

.preset-grid {
	display: grid;
	grid-template-columns: repeat(3, 1fr);
	gap: 8px;
	margin-bottom: 12px;
}

.preset-btn {
	padding: 10px 4px;
	border: 1px solid var(--vnet-border);
	border-radius: 8px;
	background: var(--vnet-surface);
	cursor: pointer;
	font-size: 13px;
	font-weight: 500;
	color: var(--vnet-text);
	transition: all .2s;
}

.preset-btn:hover {
	border-color: var(--vnet-primary);
	color: var(--vnet-primary);
}

.preset-btn.active {
	background: var(--vnet-primary);
	color: var(--vnet-surface);
	border-color: var(--vnet-primary);
}

.custom-amount {
	width: 100%;
	margin-bottom: 16px;
}

.acc-form {
	display: flex;
	flex-direction: column;
	gap: 10px;
	margin-bottom: 4px;
}

.acc-form :deep(.el-input__wrapper),
.custom-amount :deep(.el-input__wrapper) {
	background: var(--vnet-bg);
	box-shadow: 0 0 0 1px var(--vnet-border) inset;
}

.acc-form :deep(.el-input__wrapper.is-focus),
.custom-amount :deep(.el-input__wrapper.is-focus) {
	box-shadow: 0 0 0 1px var(--vnet-primary) inset;
}

.hint {
	font-size: 12px;
	color: var(--vnet-text-muted);
	text-align: center;
	margin-top: 8px;
}

.hint.left {
	text-align: left;
	margin: 0 0 4px;
}

.full-btn {
	width: 100%;
	margin-top: 10px;
	/* Element Plus đẩy nút đứng sau một nút khác sang phải 12px. */
	margin-left: 0 !important;
}

.main-btn {
	height: 48px;
	margin-top: 16px;
	font-size: 16px;
	font-weight: 600;
	border: none;
	background: var(--vnet-brand);
}

.qr-for {
	margin: 0 0 12px;
	font-size: 13px;
	color: var(--vnet-text-muted);
	text-align: center;
	overflow-wrap: anywhere;
}

.paid-box {
	display: flex;
	flex-direction: column;
	gap: 6px;
	padding: 18px 16px;
	border-radius: 8px;
	text-align: center;
	background: var(--vnet-surface-2);
	font-size: 13px;
	color: var(--vnet-text-muted);
}

.paid-box strong {
	font-size: 18px;
	color: var(--vnet-success);
}

/* Tài khoản mới: thứ khách phải chép lại, nên to và dễ đọc nhất màn hình. */
.cred {
	margin: 14px 0 0;
	padding: 14px 16px;
	border: 1px solid var(--vnet-warning);
	border-radius: 8px;
	background: rgba(255, 181, 71, 0.08);
}

.cred > div {
	display: flex;
	justify-content: space-between;
	align-items: baseline;
	gap: 12px;
	padding: 4px 0;
}

.cred dt {
	flex: none;
	font-size: 13px;
	color: var(--vnet-text-muted);
}

.cred dd {
	font-family: var(--vnet-font-display);
	font-size: 24px;
	font-weight: 700;
	letter-spacing: 1px;
	color: var(--vnet-text);
	text-align: right;
	overflow-wrap: anywhere;
	user-select: all;
}

.cred-note {
	margin-top: 8px;
	font-size: 13px;
	font-weight: 600;
	text-align: center;
	color: var(--vnet-warning);
}
</style>
