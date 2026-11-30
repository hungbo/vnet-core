<template>
	<el-card shadow="never" class="notif-panel">
		<template #header>
			<div class="notif-header">
				<span>Thông báo</span>
				<el-button v-if="unreadCount > 0" text size="small" @click="markAllRead">Đã đọc tất cả</el-button>
			</div>
		</template>
		<div v-if="items.length === 0" class="notif-empty">Không có thông báo</div>
		<div v-for="n in items" :key="n.id" class="notif-item" :class="{ unread: !n.is_read }" @click="markRead(n)">
			<div class="notif-title">{{ n.title }}</div>
			<div class="notif-body">{{ n.body }}</div>
			<div class="notif-time">{{ formatTime(n.created_at) }}</div>
		</div>
	</el-card>
</template>

<script setup lang="ts">
import { ref, onMounted, onUnmounted } from 'vue'
import { EventsOn } from '../../wailsjs/runtime/runtime'

declare const window: any
const api = () => window.go?.main?.App

const emit = defineEmits<{
	close: []
	'update:unreadCount': [count: number]
}>()

const items = ref<any[]>([])
const unreadCount = ref(0)

function formatTime(t: string) {
	if (!t) return ''
	const d = new Date(t)
	const now = new Date()
	const diff = now.getTime() - d.getTime()
	if (diff < 60000) return 'Vừa xong'
	if (diff < 3600000) return `${Math.floor(diff / 60000)} phút trước`
	const h = String(d.getHours()).padStart(2, '0')
	const m = String(d.getMinutes()).padStart(2, '0')
	return `${h}:${m}`
}

async function load() {
	try {
		// Phía Go đã bóc vỏ {code,message,data} và lấy sẵn items, nên bóc thêm
		// một lớp "data" nữa ở đây khiến danh sách luôn rỗng và chấm đỏ luôn 0.
		const unreadStr = await api().GetUnreadNotificationCount()
		const unread = JSON.parse(unreadStr)
		unreadCount.value = unread?.count ?? unread?.data?.count ?? 0
		emit('update:unreadCount', unreadCount.value)

		const notifStr = await api().GetNotifications()
		const parsed = JSON.parse(notifStr)
		items.value = Array.isArray(parsed) ? parsed : parsed?.items || []
	} catch { /* ignore */ }
}

async function markRead(n: any) {
	if (n.is_read) return
	try {
		await api().MarkNotificationRead(n.id)
		n.is_read = true
		unreadCount.value = Math.max(0, unreadCount.value - 1)
		emit('update:unreadCount', unreadCount.value)
	} catch { /* ignore */ }
}

async function markAllRead() {
	try {
		await api().MarkAllNotificationsRead()
		items.value.forEach((n: any) => n.is_read = true)
		unreadCount.value = 0
		emit('update:unreadCount', 0)
	} catch { /* ignore */ }
}

// Khung luôn hiện dưới các ô chức năng: tải ngay khi dựng, và tải lại khi máy chủ
// đẩy thông báo mới, để khách thấy tin mà không phải bấm gì.
let boNghe: (() => void) | undefined
onMounted(() => {
	load()
	boNghe = EventsOn('vnet:notification:new', load)
})
onUnmounted(() => boNghe?.())

defineExpose({ load })
</script>

<style scoped>
.notif-panel {
	/* Nằm trong cột flex cuộn được của màn chính: không cho co lại thành một vạch. */
	flex-shrink: 0;
	width: 100%;
	max-width: 100%;
	max-height: 320px;
	overflow-y: auto;
	border-radius: 12px;
}

.notif-header {
	display: flex;
	justify-content: space-between;
	align-items: center;
	font-size: 14px;
	font-weight: 600;
}

.notif-empty {
	text-align: center;
	color: var(--vnet-text-muted);
	padding: 24px 0;
	font-size: 13px;
}

.notif-item {
	padding: 10px 0;
	border-bottom: 1px solid var(--vnet-border);
	cursor: pointer;
}

.notif-item:last-child {
	border-bottom: none;
}

.notif-item.unread {
	background: var(--vnet-surface-2);
	margin: 0 -16px;
	padding: 10px 16px;
}

.notif-title {
	font-size: 14px;
	font-weight: 500;
	color: var(--vnet-text);
}

.notif-body {
	font-size: 13px;
	color: var(--vnet-text-muted);
	margin-top: 2px;
}

.notif-time {
	font-size: 11px;
	color: var(--vnet-text-faint);
	margin-top: 4px;
}
</style>
