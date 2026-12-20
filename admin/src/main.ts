import './plugins/polyfill';
import { createApp } from 'vue';
import './plugins/assets';
import './plugins/ui';
import {
  setupAppErrorHandle,
  setupAppVersionNotification,
  setupDayjs,
  setupIconifyOffline,
  setupLoading,
  setupMobileViewport,
  setupNProgress,
  setupReloadOnNewVersion,
  setupWebSocket
} from './plugins';
import { setupStore } from './store';
import { router, setupRouter } from './router';
import { setupI18n } from './locales';
import App from './App.vue';

async function setupApp() {
  setupLoading();

  setupNProgress();

  setupMobileViewport();

  setupIconifyOffline();

  setupDayjs();

  const app = createApp(App);

  setupAppErrorHandle(app);

  setupStore(app);

  setupReloadOnNewVersion(router);

  await setupRouter(app);

  setupWebSocket();

  setupI18n(app);

  setupAppVersionNotification();

  app.mount('#app');
}

setupApp();
