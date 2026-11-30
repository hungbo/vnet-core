<template>
	<!--
		Cửa sổ phụ (thực đơn, hỗ trợ) chạy trong TIẾN TRÌNH RIÊNG vì Wails v2 không
		tạo được cửa sổ thứ hai. Ở đó không dựng thanh điều khiển, chỉ render đúng
		một màn hình.
	-->
	<div v-if="windowMode" class="app-container child-window">
		<!--
			Lớp chờ phủ lên màn hình đang dựng: hiện NGAY khi đổi màn hình (không có hiệu
			ứng vào, để không lộ màn cũ), mờ dần khi màn mới báo đã tải xong (choManHinh).
			Bật/tắt bằng class chứ không bằng <Transition>: Transition chờ khung hình kế
			tiếp, mà cửa sổ đang ẩn thì trình duyệt có thể không vẽ khung nào — lớp chờ kẹt
			lại che kín cửa sổ.
		-->
		<div v-if="TEN_MAN[windowMode]" class="panel-cho" :class="{ xong: !dangMo }" :aria-hidden="!dangMo">
			<span class="panel-cho-vong" />
			<span>Đang mở {{ TEN_MAN[windowMode] }}…</span>
		</div>
		<!--
			Chờ khôi phục đăng nhập xong mới dựng: component con chạy onMounted
			TRƯỚC onMounted của App, nên dựng sớm là cửa sổ Nạp tiền hỏi số dư khi
			chưa có token — và hiện ra không có dòng "Số dư hiện tại". Hộp thông báo là
			ngoại lệ: nó chỉ đọc hàng chờ ở Go, không cần token, và không được để
			khách chờ máy chủ trả lời mới thấy thông báo.
		-->
		<!--
			Một cửa sổ cho mọi màn hình phụ, dựng sẵn ẩn từ lúc đăng nhập. KeepAlive
			giữ nguyên từng màn hình khi đổi qua lại: giỏ hàng đang chọn dở không
			mất khi khách mở Hỗ trợ rồi quay lại.
		-->
		<template v-if="(!childReady && windowMode !== 'notice') || windowMode === 'blank'" />
		<!--
			Chỉ giữ nguyên Đồ ăn (giỏ hàng chọn dở). Nạp tiền, Điểm danh, Đánh giá
			là biểu mẫu một lần: dựng MỚI mỗi lần mở (khoá theo lanMo), nếu không
			màn hình Nạp tiền kẹt ở "Đã gửi yêu cầu" và khách không gửi được yêu
			cầu thứ hai. Game cũng dựng mới để mỗi lần mở là một danh sách vừa tải.

			Hỗ trợ cũng dựng mới, KHÔNG giữ: KeepAlive tháo cây DOM của nó khi
			khách sang Game, và <vue-advanced-chat> dỡ phần ruột lúc bị tháo mà
			không dựng lại khi gắn về — quay lại Hỗ trợ (hay tin tới kéo cửa sổ
			lên) chỉ thấy khung trống. Cuộc trò chuyện nằm ở chat.store và được
			tải lại từ máy chủ lúc dựng, nên không mất tin nào.
		-->
		<KeepAlive v-else :include="['ServiceMenu']">
			<ServiceMenu v-if="windowMode === 'order'" key="order" standalone />
			<TopupDialog v-else-if="windowMode === 'topup'" :key="'topup' + lanMo" standalone />
			<ComboDialog v-else-if="windowMode === 'combo'" :key="'combo' + lanMo" />
			<AttendanceDialog v-else-if="windowMode === 'attendance'" :key="'attendance' + lanMo" standalone />
			<FeedbackDialog v-else-if="windowMode === 'feedback'" :key="'feedback' + lanMo" standalone />
			<GameMenu v-else-if="windowMode === 'games'" :key="'games' + lanMo" />
			<NoticeDialog v-else-if="windowMode === 'notice'" :key="'notice' + lanMo" />
			<SettingsPage v-else-if="CAI_DAT.includes(windowMode)" :key="windowMode + lanMo" :section="windowMode" />
			<ChatWidget v-else key="support" fullPage standalone />
		</KeepAlive>
	</div>

	<div v-else class="app-container dock-window">
		<MachineLockOverlay />

		<LockScreen
			v-if="!session.loggedIn"
			@login="handleLogin"
			:loading="session.loginLoading"
			:reason="session.dangKhoiPhuc ? 'Đang khôi phục phiên…' : session.lockReason"
		/>

		<template v-else>
			<!--
				Chỉ khi đã đăng nhập: màn hình đăng nhập phủ kín màn hình và không được
				thu nhỏ, nên không có thanh này ở đó.
			-->
			<DockTitleBar />

			<Dashboard
				v-if="currentView === 'dashboard'"
				@navigate="navigateTo"
				@logout="handleLogout"
			/>

		</template>
	</div>
</template>

<script setup lang="ts">
import { ref, onMounted, defineAsyncComponent, provide } from 'vue'
import { ElMessage } from 'element-plus'
import { EventsOn } from '../wailsjs/runtime/runtime'
import { phatAm } from './utils/sound'
import { useSessionStore } from './stores/session.store'
import { useChatStore } from './stores/chat.store'
import LockScreen from './views/LockScreen.vue'
import Dashboard from './views/Dashboard.vue'
import ServiceMenu from './views/ServiceMenu.vue'
import SettingsPage from './views/SettingsPage.vue'
import TopupDialog from './views/TopupDialog.vue'
import ComboDialog from './views/ComboDialog.vue'
import AttendanceDialog from './views/AttendanceDialog.vue'
import FeedbackDialog from './views/FeedbackDialog.vue'
import GameMenu from './views/GameMenu.vue'
import NoticeDialog from './views/NoticeDialog.vue'
import MachineLockOverlay from './components/MachineLockOverlay.vue'
import DockTitleBar from './components/DockTitleBar.vue'
import { PANEL_SAN_SANG } from './utils/panelReady'

// Khung chat (vue-advanced-chat, ~520 kB, tự đăng ký custom element lúc nạp) chỉ có ở
// cửa sổ phụ Hỗ trợ; thanh chính không bao giờ vẽ nó nên màn hình khoá không phải chờ nó.
const ChatWidget = defineAsyncComponent(() => import('./components/ChatWidget.vue'))

declare const window: any
const api = () => window.go?.main?.App

const session = useSessionStore()
const chat = useChatStore()
const currentView = ref('dashboard')
const windowMode = ref('')
// Đếm số lần cửa sổ phụ được mở, để dựng mới các biểu mẫu một lần (xem template).
const lanMo = ref(0)
const childReady = ref(false)

// Màn chờ của cửa sổ phụ. Mở một màn hình phụ có độ trễ: thanh chính chạy lại .exe để
// gõ cửa, cửa sổ hiện lên rồi màn hình mới mới dựng và hỏi máy chủ. Trong quãng đó khách
// thấy lớp "Đang mở …" thay vì màn cũ hay một màn trống. Màn hình báo xong qua
// PANEL_SAN_SANG (utils/panelReady.ts). Hộp thông báo không cần: nó nhỏ và không tải gì.
const TEN_MAN: Record<string, string> = {
	order: 'Đồ ăn', support: 'Hỗ trợ', topup: 'Nạp tiền', combo: 'Mua combo', attendance: 'Điểm danh', feedback: 'Đánh giá', games: 'Game',
	network: 'Đổi đường mạng', password: 'Đổi mật khẩu', device: 'Cấu hình thiết bị', display: 'Màn hình & chuột', info: 'Thông tin',
}
// Các phần của trang Cài đặt cũ: mỗi phần một cửa sổ phụ (SettingsPage hiện đúng phần đó).
const CAI_DAT = ['network', 'password', 'device', 'display', 'info']
// Màn nào quên báo, hoặc máy chủ treo, thì lớp chờ cũng không che khách quá chừng này.
const CHO_TOI_DA_MS = 3000
const dangMo = ref(true)
let hanCho: number | undefined
function choManHinh() {
	dangMo.value = true
	clearTimeout(hanCho)
	hanCho = window.setTimeout(xongCho, CHO_TOI_DA_MS)
}
function xongCho() {
	clearTimeout(hanCho)
	dangMo.value = false
}
provide(PANEL_SAN_SANG, xongCho)

// Hai màn hình này mở thành CỬA SỔ HỆ ĐIỀU HÀNH RIÊNG: thực đơn cần rộng hơn
// thanh 360px, và cửa sổ hỗ trợ phải nổi lên trên được khi khách đang chơi game
// toàn màn hình. Wails v2 không tạo được cửa sổ thứ hai nên đây là một tiến
// trình .exe nữa; bấm lần hai chỉ đánh thức cửa sổ đang chạy.
const EXTERNAL_WINDOWS: Record<string, string> = {
	order: 'order', chat: 'support', topup: 'topup', combo: 'combo', attendance: 'attendance', feedback: 'feedback', games: 'games',
	network: 'network', password: 'password', device: 'device', display: 'display', info: 'info',
}

function navigateTo(view: string) {
	const external = EXTERNAL_WINDOWS[view]
	if (external) {
		api()?.OpenWindow(external)?.catch?.((e: any) => ElMessage.error(String(e)))
		return
	}
	currentView.value = view
}

// Khách vừa vào máy thì mở luôn menu Game: quán muốn khách thấy game ngay, khỏi đi
// tìm nút. Nhân viên vào máy để làm việc khác nên thôi. Chỉ ở lần đăng nhập mới (tay
// hoặc màn khoá native): khôi phục phiên khi giao diện khởi động lại giữa buổi thì
// không mở lại.
let daTuMoGameCho = '' // token của lần đăng nhập đã tự mở menu Game
function moMenuGameSauDangNhap() {
	if (windowMode.value || !session.loggedIn || session.role === 'admin') return
	// Đăng nhập ở màn khoá native có thể báo hai lần (sự kiện và lần hỏi lúc dựng).
	if (daTuMoGameCho === session.token) return
	daTuMoGameCho = session.token
	navigateTo('games')
}

async function handleLogin(username: string, password: string) {
	try {
		await session.login(username, password)
		currentView.value = 'dashboard'
		moMenuGameSauDangNhap()
	} catch (e) {
		// Bỏ tiền tố "Error:" mà JS gắn vào: thông báo từ máy chủ đã là câu
		// tiếng Việt hoàn chỉnh, dán thêm chữ đó vào chỉ làm khách tưởng máy hỏng.
		ElMessage.error(String(e).replace(/^Error:\s*/, ''))
	}
}

async function handleLogout() {
	await session.logout()
	currentView.value = 'dashboard'
}

onMounted(async () => {
	// Biết mình là cửa sổ nào TRƯỚC khi dựng gì: cửa sổ phụ không có thanh điều
	// khiển, không có màn hình khoá.
	try { windowMode.value = (await api()?.GetWindowMode()) || '' } catch { /* ngoài Wails */ }
	// Cửa sổ phụ khởi động thẳng vào một màn hình (chưa dựng sẵn kịp): che trong lúc
	// WebView2 khởi động lạnh và khôi phục đăng nhập.
	if (TEN_MAN[windowMode.value]) choManHinh()
	// Cửa sổ phụ dựng sẵn từ lúc đăng nhập: nạp trước khung chat để lần đầu bấm Hỗ trợ khỏi chờ.
	if (windowMode.value) import('./components/ChatWidget.vue').catch(() => {})

	// Địa chỉ máy chủ chỉ có MỘT nguồn: config.json cạnh vnet-client.exe, nơi
	// dịch vụ nền cũng đọc. Bản cũ để một bản lưu trong trình duyệt ghi đè nó,
	// và bản lưu đó sống sót qua cả gỡ-cài-lại: giao diện nói chuyện với một
	// máy chủ cũ trong khi dịch vụ nền nói chuyện với máy chủ mới.
	localStorage.removeItem('vnet_server_url')

	// Khôi phục đăng nhập chạy NỀN, không chờ: máy chủ treo thì màn hình khoá và ô
	// đăng nhập vẫn phải hiện ngay — cho khách, và cho kỹ thuật viên cần vào máy
	// lúc mất mạng. session.restore tự có hạn chót và về màn hình khoá khi hỏng.
	// Chỉ cửa sổ phụ phải chờ nó xong mới dựng (childReady). Các handler bên dưới
	// đăng ký NGAY: để sau lời chờ này thì máy chủ treo là mất luôn sự kiện hết
	// phiên, nối lại mạng và chốt kiểm 20 giây.
	//
	// Thanh điều khiển thì hỏi Go trước: khách có thể đã vào máy ở màn khoá native
	// trong lúc trang còn nạp phía sau — có lần đăng nhập đó thì nhận nó, không khôi
	// phục gì nữa. Lần đăng nhập xong SAU lúc này thì Go gõ cửa; nghe cửa đăng ký trước
	// lần hỏi để lần xong đúng giữa hai bước không lọt mất.
	if (!windowMode.value) EventsOn('vnet:login:native', () => {
		session.adoptCurrentLogin().then(co => { if (co) moMenuGameSauDangNhap() })
	})
	const dangNhapLucDung = windowMode.value
		? session.restore()
		: session.adoptCurrentLogin().then(co => {
			if (!co) return session.restore()
			moMenuGameSauDangNhap()
			return co
		})
	dangNhapLucDung.finally(() => {
		childReady.value = true
		// Cần userID của phiên vừa khôi phục.
		chat.initWsHandlers(session.userID)
	})

	// Cửa sổ phụ dựng sẵn: thanh chính bấm nút nào thì đổi sang màn hình đó.
	//
	// Mở lại đúng Đồ ăn hay Hỗ trợ thì màn hình vẫn nguyên đó (không dựng lại, xem
	// template): không có gì để chờ. Các màn khác dựng mới mỗi lần mở nên chờ chúng báo.
	EventsOn('vnet:panel:mode', (m: string) => {
		const giuNguyen = m === windowMode.value && (m === 'order' || m === 'support')
		windowMode.value = m
		lanMo.value++
		if (giuNguyen) xongCho()
		else choManHinh()
	})
	// Go báo ngay trước khi ẩn cửa sổ (App.anPanel). Bật sẵn lớp chờ cho lần mở sau, để
	// lúc cửa sổ hiện lại khách không thấy lại màn cũ trong nhịp trước khi màn mới dựng.
	// Trừ Đồ ăn và Hỗ trợ: mở lại đúng màn đó thì nó hiện ngay, không cần che.
	EventsOn('vnet:panel:hidden', () => {
		if (windowMode.value === 'order' || windowMode.value === 'support') return
		clearTimeout(hanCho)
		dangMo.value = true
	})

	// Chốt chặn cho sự kiện WebSocket bị rơi: hội viên đăng nhập mà máy chủ
	// không còn phiên nào thì về màn hình khoá.
	if (!windowMode.value) setInterval(() => session.verifySession(), 20000)

	EventsOn('vnet:session:updated', (data: string) => {
		try { session.updateSession(JSON.parse(data)) } catch {}
	})

	EventsOn('vnet:session:ended', (data: string) => {
		let d: any = {}
		try { d = JSON.parse(data) } catch {}
		// Cửa sổ phụ không có màn hình khoá: phiên hết thì nó tự đóng. Chỉ phiên của
		// chính người đang đăng nhập — bản cũ đóng với mọi sự kiện hết phiên tới máy này,
		// nên menu Game đang mở tự tắt trong khi thanh chính vẫn đăng nhập như thường.
		if (windowMode.value) {
			if (session.phienCuaToiKetThuc(d)) api()?.Logout()
			return
		}
		session.clearSession(d)
		currentView.value = 'dashboard'
	})

	// Vừa nối lại máy chủ sau khi bị khoá vì mất kết nối: hỏi ngay phiên còn
	// không, đừng chờ lượt kiểm 20 giây.
	EventsOn('vnet:offline:cleared', () => {
		session.verifySession()
	})

	EventsOn('vnet:balance:updated', (data: any) => {
		session.updateBalance(data)
	})

	EventsOn('vnet:notification:new', () => {
		session.loadData()
		if (!windowMode.value) phatAm('thong-bao')
	})

	EventsOn('vnet:topup:confirmed', () => {
		session.loadData()
		// Cửa sổ Nạp tiền tự báo kết quả đổi thẻ kèm số tiền; báo thêm dòng này
		// là hai thông báo chồng nhau cho cùng một lần nạp.
		if (windowMode.value === 'topup') return
		ElMessage.success('Nạp tiền thành công!')
	})

	EventsOn('vnet:chat:message', (data: string) => {
		// Cửa sổ hỗ trợ tự lo tin nhắn của nó; thanh điều khiển chỉ có việc kéo
		// cửa sổ đó lên trước mặt khách.
		if (windowMode.value) return
		try {
			const msg = JSON.parse(data)
			// Tin do chính khách gửi cũng vọng về đây: không bật cửa sổ, không
			// thông báo, không kêu chuông cho câu khách vừa tự gõ.
			if (msg?.sender_type === 'member') return
			phatAm('tin-nhan')
			// Nhân viên nhắn lúc khách đang chơi game toàn màn hình thì một dòng
			// toast sau lưng game là vô hình. Mở/đánh thức cửa sổ hỗ trợ mới là
			// thứ khách thấy được.
			api()?.OpenWindow('support')
			const who = msg?.sender_username ? `${msg.sender_type} - ${msg.sender_username}` : 'Hỗ trợ'
			ElMessage.info(`${who}: ${String(msg?.message ?? '').slice(0, 60)}`)
		} catch {}
	})
})
</script>

<style>
* {
	margin: 0;
	padding: 0;
	box-sizing: border-box;
}

body {
	font-family: var(--vnet-font);
	overflow: hidden;
}

.app-container {
	width: 100vw;
	height: 100vh;
	background: var(--vnet-bg);
	color: var(--vnet-text);
}

/* Thanh dọc không có viền hệ điều hành: thanh tiêu đề tự vẽ ở trên, phần còn lại chia
   cho màn hình đang mở (Dashboard, SettingsPage lấp đầy bằng flex: 1). */
.dock-window {
	display: flex;
	flex-direction: column;
}

/* Cửa sổ phụ là cửa sổ thường, có viền hệ điều hành — không dán mép nên cứ để
   nội dung chiếm hết. */
.child-window {
	overflow: hidden;
}

/* Lớp chờ khi đổi màn hình trong cửa sổ phụ (xem choManHinh). */
.panel-cho {
	position: fixed;
	inset: 0;
	z-index: 3000;
	display: flex;
	flex-direction: column;
	align-items: center;
	justify-content: center;
	gap: 16px;
	background:
		radial-gradient(ellipse at top, rgba(123, 92, 255, 0.14), transparent 60%),
		var(--vnet-bg);
	color: var(--vnet-text-muted);
	font-size: 15px;
}

.panel-cho-vong {
	width: 44px;
	height: 44px;
	border-radius: 50%;
	border: 4px solid var(--vnet-surface-2);
	border-top-color: var(--vnet-primary);
	border-right-color: var(--vnet-violet);
	animation: panel-cho-quay .8s linear infinite;
}

@keyframes panel-cho-quay {
	to { transform: rotate(360deg); }
}

/* Chỉ mờ dần lúc gỡ; lúc vào thì hiện ngay để không lộ màn cũ. Gỡ xong thì không
   chặn chuột nữa, kể cả khi trình duyệt chưa vẽ xong hiệu ứng. */
.panel-cho.xong {
	opacity: 0;
	visibility: hidden;
	pointer-events: none;
	transition: opacity .18s ease, visibility 0s linear .18s;
}
</style>
