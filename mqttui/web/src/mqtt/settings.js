// Persisted UI settings, mirroring the MQTTX settings page (minus desktop-only
// options such as gzip decompression or data backup, which are not in scope).
const KEY = 'mqttui.settings';

export const defaultSettings = {
  lang: 'cn',
  theme: 'light',
  autoResub: true,
  autoScroll: true,
  autoScrollInterval: 200,
  multiTopics: false,
  maxReconnectTimes: 0,
  topicWhitespaceDetection: false,
  maxPayloadDisplayKB: 64,
  showList: true,
};

export function loadSettings() {
  try {
    const raw = localStorage.getItem(KEY);
    const parsed = raw ? JSON.parse(raw) : {};
    const hostTheme = localStorage.getItem('theme');
    const hostLang = localStorage.getItem('lang');
    const defaults = Object.assign({}, defaultSettings);
    if (hostTheme === 'dark' || hostTheme === 'light') {
      defaults.theme = hostTheme;
    }
    if (hostLang === 'cn' || hostLang === 'en') {
      defaults.lang = hostLang;
    }
    const merged = Object.assign(defaults, parsed);
    // When embedded in a host shell that drives localStorage.theme/lang,
    // prefer the host values on boot so the iframe does not flash or disagree.
    if (hostTheme === 'dark' || hostTheme === 'light') {
      merged.theme = hostTheme;
    }
    if (hostLang === 'cn' || hostLang === 'en') {
      merged.lang = hostLang;
    }
    return merged;
  } catch (err) {
    return Object.assign({}, defaultSettings);
  }
}

export function saveSettings(settings) {
  try {
    localStorage.setItem(KEY, JSON.stringify(settings));
  } catch (err) {
    // storage may be unavailable (private mode); settings stay in memory
  }
}
