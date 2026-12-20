<template>
	<div class="dashboard">
		<header class="dash-header">
			<div class="header-left">
				<span class="machine-tag" :title="session.machineCode">{{ session.machineCode }}</span>
				<el-tag v-if="session.role === 'admin'" type="warning" size="small" effect="dark">Quản trị</el-tag>
				<el-tag v-else-if="session.role === 'combo'" type="info" size="small" effect="dark">Combo</el-tag>
			</div>
		</header>

		<main class="dash-main">
			<TimerWidget :role="session.role" :session="session.session" :now="now" :name="session.displayName" />
			<BalanceDisplay :role="session.role" :memberInfo="session.memberInfo" />

			<div class="actions-grid">
				<button
					v-for="a in visibleActions"
					:key="a.key"
					class="action-btn"
					:class="{ primary: a.key === 'topup' }"
					@click="bam(a)"
				>
					<el-icon v-if="dangMo === a.key" :size="26" class="is-loading" :style="{ color: a.color }"><Loading /></el-icon>
					<el-icon v-else :size="26" :style="{ color: a.color }"><component :is="a.icon" /></el-icon>
					<span>{{ a.label }}</span>
				</button>
			</div>

			<NotificationList />
		</main>

		<p v-if="baoGhiWeb && session.role !== 'admin'" class="web-notice">{{ baoGhiWeb }}</p>

		<footer class="dash-footer">
			<el-button text type="danger" size="small" @click="$emit('logout')">
				Đăng xuất
			</el-button>
		</footer>
	</div>
</template>

<script setup lang="ts">
import { ref, computed, onMounted, onUnmounted } from 'vue'
import { ElMessage } from 'element-plus'
import { Timer, Connection, Lock, Cpu, Monitor, InfoFilled, Coin, Chicken, ChatDotSquare, Calendar, Star, Trophy, Loading, Ticket } from '@element-plus/icons-vue'
import { useSessionStore } from '../stores/session.store'
import { useUiStore } from '../stores/ui.store'
import TimerWidget from '../components/TimerWidget.vue'
import BalanceDisplay from '../components/BalanceDisplay.vue'
import NotificationList from '../components/NotificationList.vue'

const emit = defineEmits<{
	navigate: [view: string]
	logout: []
}>()

const session = useSessionStore()
const ui = useUiStore()
const now = ref(Date.now())

let timer: number

function handlePlaytime() {
	ElMessage.info('Phiên quản trị - không tính giờ')
}

/**
 * Một bảng duy nhất mô tả mọi ô chức năng.
 *
 * Bản cũ viết tay sáu nút với bốn điều kiện v-if khác nhau, nên số ô đổi theo
 * vai trò mà lưới thì cố định ba cột: hội viên thấy 6 ô kín, vai trò combo thấy
 * 3 ô, quản trị chỉ 2 ô nằm lệch hẳn sang trái. Gom về một mảng thì số ô và điều
 * kiện hiện nằm cạnh nhau, nhìn một chỗ là biết vai trò nào thấy gì.
 *
 * `feature` nối vào công tắc bật/tắt ở trang quản trị; để trống nghĩa là luôn có.
 * `qrCombo`: chỉ khi máy chủ nhận mua combo bằng QR và có combo mua được ở máy này.
 */
const ACTIONS = [
	{ key: 'topup', icon: Coin, label: 'Nạp tiền', color: '#d9a441', roles: ['member'], run: () => emit('navigate', 'topup') },
	{ key: 'combo', icon: Ticket, label: 'Mua combo', color: '#3dd68c', roles: ['member', 'combo'], qrCombo: true, run: () => emit('navigate', 'combo') },
	{ key: 'playtime', icon: Timer, label: 'Giờ chơi', color: '#4c7dff', roles: ['admin'], run: handlePlaytime },
	{ key: 'order', icon: Chicken, label: 'Đồ ăn', color: '#f0603d', notRoles: ['admin'], run: () => emit('navigate', 'order') },
	{ key: 'games', icon: Trophy, label: 'Game', color: '#7b5cff', run: () => emit('navigate', 'games') },
	{ key: 'chat', icon: ChatDotSquare, label: 'Hỗ trợ', color: '#3fb950', run: () => emit('navigate', 'chat') },
	{ key: 'attendance', icon: Calendar, label: 'Điểm danh', color: '#4c7dff', roles: ['member'], feature: 'attendance_enabled', run: () => emit('navigate', 'attendance') },
	{ key: 'feedback', icon: Star, label: 'Đánh giá', color: '#d9a441', notRoles: ['admin'], feature: 'feedback_enabled', run: () => emit('navigate', 'feedback') },
	// Các phần của trang Cài đặt cũ, mỗi phần một ô mở cửa sổ phụ riêng.
	// `netLines`: chỉ khi quán đặt từ hai đường mạng trở lên.
	{ key: 'network', icon: Connection, label: 'Đổi đường mạng', color: '#3fb950', netLines: true, run: () => emit('navigate', 'network') },
	{ key: 'password', icon: Lock, label: 'Đổi mật khẩu', color: '#f0603d', run: () => emit('navigate', 'password') },
	{ key: 'device', icon: Cpu, label: 'Cấu hình thiết bị', color: '#7b5cff', roles: ['admin'], run: () => emit('navigate', 'device') },
	{ key: 'display', icon: Monitor, label: 'Màn hình & chuột', color: '#4c7dff', run: () => emit('navigate', 'display') },
	{ key: 'info', icon: InfoFilled, label: 'Thông tin', color: '#8b949e', run: () => emit('navigate', 'info') },
] as const

const visibleActions = computed(() =>
	ACTIONS.filter(a => {
		const role = session.role
		if ('roles' in a && a.roles && !a.roles.includes(role as never)) return false
		if ('notRoles' in a && a.notRoles && a.notRoles.includes(role as never)) return false
		if ('feature' in a && a.feature && !ui.enabled(a.feature)) return false
		if ('qrCombo' in a && a.qrCombo && !coComboQR.value) return false
		if ('netLines' in a && a.netLines && !coDuongMang.value) return false
		return true
	})
)

// Ô mở cửa sổ phụ: cửa sổ đó hiện lên sau một nhịp (thanh này chạy lại .exe để gõ cửa).
// Ô vừa bấm quay vòng tới khi cửa sổ lên trước — thanh này mất tiêu điểm — để khách biết
// máy đã nhận mà không bấm thêm lần nữa. Không thấy mất tiêu điểm thì thôi quay sau hạn.
const MO_CUA_SO_PHU = new Set(['topup', 'combo', 'order', 'games', 'chat', 'attendance', 'feedback', 'network', 'password', 'device', 'display', 'info'])
const QUAY_TOI_DA_MS = 2500
const dangMo = ref('')
let hanQuay: number | undefined

function bam(a: (typeof ACTIONS)[number]) {
	if (MO_CUA_SO_PHU.has(a.key)) {
		dangMo.value = a.key
		clearTimeout(hanQuay)
		hanQuay = window.setTimeout(thoiQuay, QUAY_TOI_DA_MS)
	}
	a.run()
}

function thoiQuay() {
	clearTimeout(hanQuay)
	dangMo.value = ''
}

// Ô Mua combo: hỏi một lần mỗi lần dựng bảng (mỗi lần đăng nhập, mỗi lần quay lại từ Cài
// đặt). Máy chủ cũ chưa có đường này thì thôi, không có ô.
const coComboQR = ref(false)
async function taiComboQR() {
	if (session.role !== 'member' && session.role !== 'combo') return
	try {
		const r = JSON.parse(await (window as any).go?.main?.App?.GetQRCombos())
		coComboQR.value = !!r?.ready && (r?.combos?.length || 0) > 0
	} catch { coComboQR.value = false }
}

// Ô Đổi đường mạng: cùng điều kiện với phần đó ở trang con (Windows + từ hai đường).
const coDuongMang = ref(false)
async function taiDuongMang() {
	try {
		coDuongMang.value = !!JSON.parse(await (window as any).go?.main?.App?.GetNetworkLines())?.supported
	} catch { coDuongMang.value = false }
}

// Dòng báo quán có lưu tên trang web đã mở; rỗng là không lưu.
const baoGhiWeb = ref('')
async function taiBaoGhiWeb() {
	try { baoGhiWeb.value = await (window as any).go?.main?.App?.GetWebHistoryNotice() || '' } catch { baoGhiWeb.value = '' }
}

onMounted(() => {
	taiDuongMang()
	taiBaoGhiWeb()
	window.addEventListener('blur', thoiQuay)
	session.loadData()
	ui.load()
	taiComboQR()
	timer = window.setInterval(() => {
		now.value = Date.now()
	}, 1000)
})

onUnmounted(() => {
	window.removeEventListener('blur', thoiQuay)
	clearTimeout(hanQuay)
	if (timer) clearInterval(timer)
})
</script>

<style scoped>
.dashboard {
	display: flex;
	flex-direction: column;
	/* Lấp phần còn lại dưới DockTitleBar, không phải cả màn hình (100vh sẽ tràn). */
	flex: 1;
	min-height: 0;
	background:
		radial-gradient(140% 40% at 100% 0%, rgba(76, 125, 255, 0.12), transparent 70%),
		var(--vnet-bg);
}

.dash-header {
	display: flex;
	justify-content: space-between;
	align-items: center;
	padding: 10px 8px 10px var(--vnet-gap);
	border-bottom: 1px solid var(--vnet-border);
}

.header-left {
	display: flex;
	align-items: center;
	gap: 8px;
	min-width: 0;
}

/* Tên máy mang dáng chữ logo: nghiêng, vát góc. Không còn ô nền xanh lá
   sáng — mảnh sót của bản giao diện sáng. */
.machine-tag {
	font-family: var(--vnet-font-display);
	font-style: italic;
	font-weight: 700;
	font-size: 18px;
	color: var(--vnet-text);
	white-space: nowrap;
	overflow: hidden;
	text-overflow: ellipsis;
}

.dash-main {
	flex: 1;
	overflow-y: auto;
	padding: var(--vnet-gap);
	display: flex;
	flex-direction: column;
	align-items: stretch;
	gap: var(--vnet-gap);
}

.actions-grid {
	display: grid;
	grid-template-columns: repeat(2, 1fr);
	gap: 8px;
	width: 100%;
}

/* Nút dạng hàng ngang: biểu tượng trái, chữ phải. Thanh chỉ rộng 360px nên
   ô vuông to làm danh sách dài quá màn hình; hàng thấp đọc lướt nhanh hơn. */
.action-btn {
	display: flex;
	align-items: center;
	gap: 10px;
	height: 56px;
	padding: 0 14px;
	border: 1px solid var(--vnet-border);
	border-radius: var(--vnet-radius-sm);
	background: var(--vnet-surface);
	color: var(--vnet-text);
	font-family: var(--vnet-font);
	font-size: 14px;
	font-weight: 500;
	text-align: left;
	cursor: pointer;
	transition: background 0.15s, border-color 0.15s;
}

.action-btn:hover {
	border-color: var(--vnet-primary);
	background: var(--vnet-surface-2);
}

/* Nạp tiền là việc khách cần nhất khi sắp hết giờ: chiếm trọn một hàng và
   mang màu logo. */
.action-btn.primary {
	grid-column: 1 / -1;
	justify-content: center;
	border: none;
	background: var(--vnet-brand);
	font-weight: 600;
	font-size: 15px;
}

.action-btn.primary :deep(.el-icon) {
	color: #fff !important;
}

.web-notice {
	margin: 0;
	padding: 8px var(--vnet-gap);
	border-top: 1px solid var(--vnet-border);
	font-size: 11px;
	line-height: 1.5;
	color: var(--vnet-text-muted);
}

.dash-footer {
	text-align: center;
	padding: 8px 0;
	border-top: 1px solid var(--vnet-border);
}
</style>
