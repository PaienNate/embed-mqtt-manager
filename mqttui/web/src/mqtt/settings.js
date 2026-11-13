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
  showPerf: false,
  maxPayloadDisplayKB: 64,
  showList: true,
};

export function loadSettings() {
  try {
    const raw = localStorage.getItem(KEY);
    const parsed = raw ? JSON.parse(raw) : {};
    return Object.assign({}, defaultSettings, parsed);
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
