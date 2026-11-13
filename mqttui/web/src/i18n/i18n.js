import Vue from 'vue';
import VueI18n from 'vue-i18n';
import cn from './langs/cn';
import en from './langs/en';

Vue.use(VueI18n);

const saved = typeof localStorage !== 'undefined' ? localStorage.lang : '';
const i18n = new VueI18n({
  locale: saved === 'en' ? 'en' : 'cn',
  fallbackLocale: 'cn',
  silentFallbackWarn: true,
  messages: { cn, en },
});

export function currentLocale() {
  return i18n.locale;
}

export function setLocale(locale) {
  i18n.locale = locale === 'en' ? 'en' : 'cn';
  if (typeof localStorage !== 'undefined') {
    localStorage.lang = i18n.locale;
  }
}

export default i18n;
