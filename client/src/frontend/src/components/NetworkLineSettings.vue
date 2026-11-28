<template>
	<!--
		Chỉ hiện khi quán đặt từ hai đường mạng trở lên (Cài đặt > Máy trạm trên trang
		quản trị) và máy là Windows. Class settings-card lấy kiểu từ SettingsPage, như
		DisplaySettings.
	-->
	<section v-if="info?.supported" class="settings-card">
		<h4>Đổi đường mạng</h4>

		<div class="lines">
			<button
				v-for="line in info.lines"
				:key="line.gateway"
				type="button"
				class="line"
				:class="{ active: line.gateway === info.current }"
				:disabled="dangDoi || line.gateway === info.current"
				@click="chon(line)"
			>
				<span class="line-name">{{ line.name }}</span>
				<span v-if="line.gateway === info.current" class="line-tag">Đang dùng</span>
				<span v-else-if="dangDoi && line.gateway === dich" class="line-tag">Đang đổi…</span>
			</button>
		</div>

		<p class="hint">
			Đổi đường làm rớt kết nối game đang chơi, nên đổi trước khi vào trận. Khi đăng xuất, máy tự về đường mặc
			định.
		</p>
	</section>
</template>

<script setup lang="ts">
import { onBeforeUnmount, onMounted, ref } from 'vue'
import { ElMessage } from 'element-plus'

declare const window: any
const api = () => window.go?.main?.App

interface Line { name: string; gateway: string }
interface Info {
	supported: boolean
	service: boolean
	lines: Line[]
	current: string
	want: string
	error: string
}

// Dịch vụ nền đổi ở nhịp báo cáo kế (hai giây một nhịp), route.exe chạy thêm chút nữa.
const CHO_TOI_DA_MS = 10000

const info = ref<Info | null>(null)
const dangDoi = ref(false)
const dich = ref('')
let timer: ReturnType<typeof setTimeout> | undefined

async function tai() {
	try {
		info.value = JSON.parse(await api().GetNetworkLines())
	} catch {
		info.value = null
	}
}

async function chon(line: Line) {
	try {
		await api().SetNetworkLine(line.gateway)
	} catch (e: any) {
		ElMessage.error(String(e?.message || e))
		return
	}
	dangDoi.value = true
	dich.value = line.gateway
	const batDau = Date.now()
	const kiem = async () => {
		await tai()
		const i = info.value
		if (i?.current === line.gateway) {
			dangDoi.value = false
			ElMessage.success(`Đã chuyển sang đường ${line.name}`)
		} else if (i?.error || Date.now() - batDau > CHO_TOI_DA_MS) {
			dangDoi.value = false
			ElMessage.error(i?.error ? `Không đổi được đường mạng: ${i.error}` : 'Đổi đường mạng chưa xong, vui lòng báo nhân viên')
		} else {
			timer = setTimeout(kiem, 1000)
		}
	}
	timer = setTimeout(kiem, 1000)
}

onMounted(tai)
onBeforeUnmount(() => clearTimeout(timer))
</script>

<style scoped>
.settings-card h4 {
	font-size: 14px;
	font-weight: 600;
	color: var(--vnet-text);
	margin-bottom: 14px;
}

.lines {
	display: flex;
	flex-direction: column;
	gap: 8px;
}

.line {
	display: flex;
	align-items: center;
	justify-content: space-between;
	gap: 8px;
	width: 100%;
	padding: 10px 12px;
	border: 1px solid var(--vnet-border);
	border-radius: 8px;
	background: transparent;
	color: var(--vnet-text);
	font: inherit;
	text-align: left;
	cursor: pointer;
}

.line:disabled {
	cursor: default;
}

.line:not(:disabled):hover {
	border-color: var(--el-color-primary);
}

.line.active {
	border-color: var(--el-color-primary);
}

.line-name {
	font-weight: 600;
}

.line-tag {
	font-size: 12px;
	color: var(--el-color-primary);
}

.hint {
	font-size: 13px;
	color: var(--vnet-text-muted);
	margin-top: 10px;
}
</style>
