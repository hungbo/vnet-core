<template>
	<!--
		Mua combo bằng QR khi đang chơi (cửa sổ phụ "combo"). Tiền về thì máy chủ chuyển
		ngay phiên đang tính giờ sang combo và gửi session:started như mọi lần mở phiên;
		thanh điều khiển tự đọc lại phiên (session.store updateSession), ở đây chỉ báo xong.
	-->
	<div class="combo-standalone">
		<h2 class="standalone-title">Mua combo</h2>

		<QrPayPanel
			v-if="qr"
			:qr="qr"
			paid-title="Đã trả"
			:paid-text="`Combo ${qr.combo_name || ''} đã thay cho giờ chơi đang tính.`"
			cancel-text="Huỷ, chọn combo khác"
			@close="dong"
			@retry="qr = null"
			@cancelled="qr = null"
		/>

		<template v-else-if="dangTai" />

		<div v-else-if="!ready" class="empty">{{ reason || 'Quán chưa nhận mua combo bằng QR lúc này.' }}</div>

		<div v-else-if="!combos.length" class="empty">Lúc này chưa có combo nào mua được ở máy này.</div>

		<template v-else>
			<div class="section-label">Chọn combo</div>
			<ComboPicker v-model="comboId" :combos="combos" />
			<el-button type="primary" size="large" class="full-btn" :loading="taoQR" @click="taoMaQR">
				Quét QR mua combo · {{ money(comboChon?.price) }}
			</el-button>
			<p class="hint">Trả xong, phiên đang tính giờ chuyển ngay sang combo. Không cần ra quầy.</p>
		</template>
	</div>
</template>

<script setup lang="ts">
import { ref, computed, onMounted } from 'vue'
import { ElMessage } from 'element-plus'
import QrPayPanel from '../components/QrPayPanel.vue'
import ComboPicker from '../components/ComboPicker.vue'
import { useBaoSanSang } from '../utils/panelReady'

declare const window: any
const api = () => window.go?.main?.App
const baoSanSang = useBaoSanSang()

const dangTai = ref(true)
const ready = ref(false)
const reason = ref('')
const combos = ref<any[]>([])
const comboId = ref('')
const taoQR = ref(false)
// Mã đang hiện (trả lời của RequestComboQR); null là đang chọn combo.
const qr = ref<any>(null)

const comboChon = computed(() => combos.value.find(c => c.id === comboId.value))

function money(n?: number) {
	return new Intl.NumberFormat('vi-VN', { style: 'currency', currency: 'VND' }).format(n || 0)
}

async function taoMaQR() {
	if (!comboChon.value) {
		ElMessage.warning('Chọn một combo')
		return
	}
	taoQR.value = true
	try {
		qr.value = JSON.parse(await api().RequestComboQR(comboId.value))
	} catch (e) {
		ElMessage.error(String(e).replace(/^Error:\s*/, ''))
	} finally {
		taoQR.value = false
	}
}

function dong() {
	api()?.HidePanel?.()
}

onMounted(async () => {
	try {
		const r = JSON.parse(await api().GetQRCombos())
		ready.value = !!r?.ready
		reason.value = r?.reason || ''
		combos.value = r?.combos || []
		comboId.value = combos.value[0]?.id || ''
	} catch (e) {
		reason.value = String(e).replace(/^Error:\s*/, '')
	} finally {
		dangTai.value = false
		baoSanSang()
	}
})
</script>

<style scoped>
/* Cột hẹp giữa cửa sổ, như cửa sổ Nạp tiền. */
.combo-standalone {
	min-height: 100vh;
	display: flex;
	flex-direction: column;
	justify-content: center;
	gap: 4px;
	max-width: 420px;
	margin: 0 auto;
	padding: 24px;
	background: var(--vnet-bg);
	color: var(--vnet-text);
}

.standalone-title {
	margin: 0 0 12px;
	font-size: 20px;
	font-weight: 600;
	text-align: center;
}

.section-label {
	font-size: 13px;
	color: var(--vnet-text-muted);
	margin-bottom: 8px;
}

.empty {
	padding: 20px 16px;
	border-radius: 8px;
	text-align: center;
	font-size: 14px;
	color: var(--vnet-text-muted);
	background: var(--vnet-surface-2);
}

.hint {
	font-size: 11px;
	color: var(--vnet-text-muted);
	text-align: center;
	margin-top: 8px;
}

.full-btn {
	width: 100%;
	/* Element Plus đẩy nút đứng sau một nút khác sang phải 12px. */
	margin-left: 0 !important;
}
</style>
