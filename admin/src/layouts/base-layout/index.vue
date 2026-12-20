<script setup lang="ts">
import { computed, defineAsyncComponent, onBeforeUnmount, watch, watchEffect } from 'vue';
import { useRoute } from 'vue-router';
import { AdminLayout, LAYOUT_SCROLL_EL_ID } from '@sa/materials';
import type { LayoutMode } from '@sa/materials';
import { useAppStore } from '@/store/modules/app';
import { useThemeStore } from '@/store/modules/theme';
import { useWsNotify } from '@/hooks/common/ws-notify';
import { useGearAlert } from '@/hooks/common/gear-alert';
import { usePermissionSync } from '@/hooks/common/permission-sync';
import ChatWidget from '@/components/ChatWidget.vue';
import GlobalHeader from '../modules/global-header/index.vue';
import GlobalSider from '../modules/global-sider/index.vue';
import GlobalMenuView from '../modules/global-menu/index.vue';
import GlobalTab from '../modules/global-tab/index.vue';
import GlobalContent from '../modules/global-content/index.vue';
import GlobalFooter from '../modules/global-footer/index.vue';
import ThemeDrawer from '../modules/theme-drawer/index.vue';
import ForcePasswordChange from '../modules/force-password-change/index.vue';
import { setupMixMenuContext } from '../context';

defineOptions({ name: 'BaseLayout' });

const appStore = useAppStore();
const themeStore = useThemeStore();
const { childLevelMenus, isActiveFirstLevelMenuHasChildren } = setupMixMenuContext();

// Thông báo nổi cho đơn hàng / nạp tiền / phiên tự đóng / giới nghiêm. Gắn vào
// layout để chạy ở mọi trang, không chỉ trang liên quan.
useWsNotify();
useGearAlert();
// Quyền vừa sửa ở trang Phân quyền: tải lại nút bấm và menu tại chỗ.
usePermissionSync();

// Điện thoại: menu là ngăn kéo phủ lên trang. Chọn trang xong thì đóng nó, không thì trang vừa
// mở vẫn nằm sau ngăn kéo và phải chạm ra ngoài mới thấy.
const route = useRoute();
watch(
  () => route.fullPath,
  () => {
    if (appStore.isMobile) appStore.setSiderCollapse(true);
  }
);

// Thông báo nổi (z-index ~2000) nằm trên ngăn kéo menu (~100) và che các mục cuối danh sách:
// ẩn chúng trong lúc menu điện thoại đang mở (xem mobile.css).
const MOBILE_MENU_OPEN_CLASS = 'mobile-menu-open';
watchEffect(() => {
  document.body.classList.toggle(MOBILE_MENU_OPEN_CLASS, appStore.isMobile && !appStore.siderCollapse);
});
onBeforeUnmount(() => document.body.classList.remove(MOBILE_MENU_OPEN_CLASS));

// Menu nằm chung tệp với layout. Trước đây nó là tệp JS nạp riêng, nạp sau cùng: điện thoại rớt mạng đúng lúc đó
// thì bấm nút menu chỉ ra ngăn kéo trống cho tới khi tải lại trang. Vẫn bọc defineAsyncComponent để menu gắn
// sau khi layout đã nằm trên trang, vì nó Teleport vào khung của GlobalSider / GlobalHeader.
const GlobalMenu = defineAsyncComponent(() => Promise.resolve(GlobalMenuView));

const layoutMode = computed(() => {
  const vertical: LayoutMode = 'vertical';
  const horizontal: LayoutMode = 'horizontal';
  return themeStore.layout.mode.includes(vertical) ? vertical : horizontal;
});

const headerProps = computed(() => {
  const { mode, reverseHorizontalMix } = themeStore.layout;

  const headerPropsConfig: Record<UnionKey.ThemeLayoutMode, App.Global.HeaderProps> = {
    vertical: {
      showLogo: false,
      showMenu: false,
      showMenuToggler: true
    },
    'vertical-mix': {
      showLogo: false,
      showMenu: false,
      showMenuToggler: false
    },
    horizontal: {
      showLogo: true,
      showMenu: true,
      showMenuToggler: false
    },
    'horizontal-mix': {
      showLogo: true,
      showMenu: true,
      showMenuToggler: reverseHorizontalMix && isActiveFirstLevelMenuHasChildren.value
    }
  };

  return headerPropsConfig[mode];
});

const siderVisible = computed(() => themeStore.layout.mode !== 'horizontal');

const isVerticalMix = computed(() => themeStore.layout.mode === 'vertical-mix');

const isHorizontalMix = computed(() => themeStore.layout.mode === 'horizontal-mix');

const siderWidth = computed(() => getSiderWidth());

const siderCollapsedWidth = computed(() => getSiderCollapsedWidth());

function getSiderWidth() {
  const { reverseHorizontalMix } = themeStore.layout;
  const { width, mixWidth, mixChildMenuWidth } = themeStore.sider;

  if (isHorizontalMix.value && reverseHorizontalMix) {
    return isActiveFirstLevelMenuHasChildren.value ? width : 0;
  }

  let w = isVerticalMix.value || isHorizontalMix.value ? mixWidth : width;

  if (isVerticalMix.value && appStore.mixSiderFixed && childLevelMenus.value.length) {
    w += mixChildMenuWidth;
  }

  return w;
}

function getSiderCollapsedWidth() {
  const { reverseHorizontalMix } = themeStore.layout;
  const { collapsedWidth, mixCollapsedWidth, mixChildMenuWidth } = themeStore.sider;

  if (isHorizontalMix.value && reverseHorizontalMix) {
    return isActiveFirstLevelMenuHasChildren.value ? collapsedWidth : 0;
  }

  let w = isVerticalMix.value || isHorizontalMix.value ? mixCollapsedWidth : collapsedWidth;

  if (isVerticalMix.value && appStore.mixSiderFixed && childLevelMenus.value.length) {
    w += mixChildMenuWidth;
  }

  return w;
}
</script>

<template>
  <AdminLayout
    v-model:sider-collapse="appStore.siderCollapse"
    :mode="layoutMode"
    :scroll-el-id="LAYOUT_SCROLL_EL_ID"
    :scroll-mode="themeStore.layout.scrollMode"
    :is-mobile="appStore.isMobile"
    :full-content="appStore.fullContent"
    :fixed-top="themeStore.fixedHeaderAndTab"
    :header-height="themeStore.header.height"
    :tab-visible="themeStore.tab.visible && !appStore.isMobile"
    :tab-height="themeStore.tab.height"
    :content-class="appStore.contentXScrollable ? 'overflow-x-hidden' : ''"
    :sider-visible="siderVisible"
    :sider-width="siderWidth"
    :sider-collapsed-width="siderCollapsedWidth"
    :footer-visible="themeStore.footer.visible && !appStore.isMobile"
    :footer-height="themeStore.footer.height"
    :fixed-footer="themeStore.footer.fixed"
    :right-footer="themeStore.footer.right"
  >
    <template #header>
      <GlobalHeader v-bind="headerProps" />
    </template>
    <template #tab>
      <GlobalTab />
    </template>
    <template #sider>
      <GlobalSider />
    </template>
    <GlobalMenu />
    <GlobalContent />
    <ThemeDrawer />
    <ChatWidget />
    <ForcePasswordChange />
    <template #footer>
      <GlobalFooter />
    </template>
  </AdminLayout>
</template>

<style lang="scss">
#__SCROLL_EL_ID__ {
  @include scrollbar();
}
</style>
