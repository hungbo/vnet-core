<template>
	<!--
		Danh sách combo để chọn một, dùng chung cho màn hình khoá (LockScreenQr) và cửa sổ
		Mua combo (ComboDialog). Máy chủ chỉ gửi các combo mua được ngay lúc này ở máy này.
	-->
	<div class="combo-list" role="radiogroup">
		<button
			v-for="c in combos"
			:key="c.id"
			type="button"
			role="radio"
			:aria-checked="modelValue === c.id"
			:class="['combo-item', { active: modelValue === c.id }]"
			@click="$emit('update:modelValue', c.id)"
		>
			<span class="combo-top">
				<span class="combo-name">{{ c.name }}</span>
				<span class="combo-price">{{ money(c.price) }}</span>
			</span>
			<span class="combo-meta">{{ moTa(c) }}</span>
			<span v-if="c.description" class="combo-desc">{{ c.description }}</span>
		</button>
	</div>
</template>

<script setup lang="ts">
defineProps<{
	combos: any[]
	modelValue: string
}>()
defineEmits<{ 'update:modelValue': [id: string] }>()

function money(n: number) {
	return new Intl.NumberFormat('vi-VN', { style: 'currency', currency: 'VND' }).format(n || 0)
}

// "08:00:00" → "08:00".
const gio = (s?: string | null) => String(s || '').slice(0, 5)

// Một dòng nói combo cho gì: khung giờ, hay bao nhiêu giờ chơi; kèm hạn dùng nếu có.
function moTa(c: any) {
	const phan: string[] = []
	if (c.type === 'fixed_slot' && c.slot_start && c.slot_end) phan.push(`Khung giờ ${gio(c.slot_start)}–${gio(c.slot_end)}`)
	else if (c.total_minutes) {
		const h = Math.floor(c.total_minutes / 60), m = c.total_minutes % 60
		phan.push(`${h ? h + ' giờ' : ''}${h && m ? ' ' : ''}${m ? m + ' phút' : ''} chơi`)
	}
	if (c.validity_days) phan.push(`dùng trong ${c.validity_days} ngày`)
	return phan.join(' · ')
}
</script>

<style scoped>
.combo-list {
	display: flex;
	flex-direction: column;
	gap: 8px;
	margin-bottom: 16px;
}

.combo-item {
	display: flex;
	flex-direction: column;
	gap: 2px;
	padding: 10px 12px;
	border: 1px solid var(--vnet-border);
	border-radius: 8px;
	background: var(--vnet-surface);
	color: var(--vnet-text);
	font-family: var(--vnet-font);
	text-align: left;
	cursor: pointer;
	transition: border-color .2s, background .2s;
}

.combo-item:hover {
	border-color: var(--vnet-primary);
}

.combo-item.active {
	border-color: var(--vnet-primary);
	background: var(--vnet-primary-soft);
	box-shadow: 0 0 0 1px var(--vnet-primary) inset;
}

.combo-top {
	display: flex;
	justify-content: space-between;
	align-items: baseline;
	gap: 12px;
}

.combo-name {
	font-size: 14px;
	font-weight: 600;
	min-width: 0;
	overflow-wrap: anywhere;
}

.combo-price {
	flex: none;
	font-family: var(--vnet-font-display);
	font-weight: 700;
	color: var(--vnet-success);
}

.combo-meta {
	font-size: 12px;
	color: var(--vnet-text-muted);
}

.combo-desc {
	font-size: 12px;
	color: var(--vnet-text-faint);
	overflow-wrap: anywhere;
}
</style>
