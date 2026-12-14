import 'url-polyfill';
import 'intersection-observer';
import ResizeObserverPolyfill from 'resize-observer-polyfill';
import { Buffer } from 'buffer';

// IE11 lacks both observers. vue-virtual-scroller (RecycleScroller) needs
// IntersectionObserver; Element UI and CodeMirror benefit from ResizeObserver.
if (typeof window !== 'undefined' && !window.ResizeObserver) {
  window.ResizeObserver = ResizeObserverPolyfill;
}

import Vue from 'vue';
import ElementUI from 'element-ui';
import App from './App';
import router from './router';
import i18n, { setLocale } from './i18n/i18n';
import { state } from './mqtt/store';
import './styles/app.scss';

// Browser globals some dependencies still expect.
window.Buffer = Buffer;
window.process = window.process || { env: {}, platform: '', versions: {} };

// ---- Element UI theme ----------------------------------------------------
// Same mechanism as redisui: the Element theme is a static CSS file loaded
// through a <link> BEFORE the bundled app CSS, so component-level overrides win
// the cascade. Paths are relative, so the SPA works under any host prefix.
const THEME_CSS = {
  light: 'static/theme/light/index.css',
  dark: 'static/theme/dark/index.css',
};

function resolveTheme(theme) {
  if (theme === 'dark' || theme === 'light') {
    return theme;
  }
  return window.matchMedia && window.matchMedia('(prefers-color-scheme: dark)').matches ? 'dark' : 'light';
}

function applyTheme(theme) {
  const t = resolveTheme(theme);
  let link = document.getElementById('theme-link');
  if (!link) {
    link = document.createElement('link');
    link.id = 'theme-link';
    link.rel = 'stylesheet';
    document.head.insertBefore(link, document.head.firstChild);
  }
  link.href = THEME_CSS[t];
  document.body.classList.toggle('dark-mode', t === 'dark');
}

window.globalChangeTheme = (theme) => {
  const resolved = resolveTheme(theme);
  localStorage.theme = resolved;
  state.settings.theme = resolved;
  applyTheme(resolved);
};
window.globalChangeLang = (lang) => {
  const resolved = lang === 'en' ? 'en' : 'cn';
  state.settings.lang = resolved;
  setLocale(resolved);
};
// Persisted/host settings win over the OS preference on first paint.
setLocale(state.settings.lang);
applyTheme(state.settings.theme);

Vue.use(ElementUI, { size: 'small' });
Vue.config.productionTip = false;

const vue = new Vue({
  router,
  i18n,
  // Runtime-only Vue build: a template string on the root instance would not be
  // compiled, so mount with a render function (redisui hit this).
  render: (h) => h(App),
}).$mount('#app');

window.addEventListener('error', (event) => {
  const err = event.error || event.message;
  if (!err) {
    return;
  }
  vue.$message.error({ message: String(err), duration: 5000 });
});

export default vue;
