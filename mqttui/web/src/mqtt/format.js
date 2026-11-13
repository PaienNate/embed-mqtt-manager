// Payload and time helpers. Everything here must work on IE11: no
// TextDecoder, no URLSearchParams, no BigInt.

// utf8Decode converts bytes to a string without TextDecoder (absent in IE11).
export function utf8Decode(bytes) {
  let out = '';
  let i = 0;
  while (i < bytes.length) {
    const b0 = bytes[i++];
    if (b0 < 0x80) {
      out += String.fromCharCode(b0);
      continue;
    }
    if (b0 >= 0xc0 && b0 < 0xe0 && i < bytes.length) {
      const b1 = bytes[i++];
      out += String.fromCharCode(((b0 & 0x1f) << 6) | (b1 & 0x3f));
      continue;
    }
    if (b0 >= 0xe0 && b0 < 0xf0 && i + 1 < bytes.length) {
      const b1 = bytes[i++];
      const b2 = bytes[i++];
      out += String.fromCharCode(((b0 & 0x0f) << 12) | ((b1 & 0x3f) << 6) | (b2 & 0x3f));
      continue;
    }
    if (b0 >= 0xf0 && i + 2 < bytes.length) {
      const b1 = bytes[i++];
      const b2 = bytes[i++];
      const b3 = bytes[i++];
      let cp = ((b0 & 0x07) << 18) | ((b1 & 0x3f) << 12) | ((b2 & 0x3f) << 6) | (b3 & 0x3f);
      cp -= 0x10000;
      out += String.fromCharCode(0xd800 + (cp >> 10), 0xdc00 + (cp & 0x3ff));
      continue;
    }
    out += '\ufffd';
  }
  return out;
}

export function base64Decode(str) {
  if (!str) {
    return new Uint8Array(0);
  }
  const binary = window.atob(str);
  const bytes = new Uint8Array(binary.length);
  for (let i = 0; i < binary.length; i++) {
    bytes[i] = binary.charCodeAt(i);
  }
  return bytes;
}

export function base64Encode(text) {
  const bytes = utf8Encode(text);
  let binary = '';
  for (let i = 0; i < bytes.length; i++) {
    binary += String.fromCharCode(bytes[i]);
  }
  return window.btoa(binary);
}

export function utf8Encode(text) {
  const out = [];
  for (let i = 0; i < text.length; i++) {
    let cp = text.charCodeAt(i);
    if (cp >= 0xd800 && cp <= 0xdbff && i + 1 < text.length) {
      const low = text.charCodeAt(i + 1);
      if (low >= 0xdc00 && low <= 0xdfff) {
        cp = 0x10000 + ((cp - 0xd800) << 10) + (low - 0xdc00);
        i++;
      }
    }
    if (cp < 0x80) {
      out.push(cp);
    } else if (cp < 0x800) {
      out.push(0xc0 | (cp >> 6), 0x80 | (cp & 0x3f));
    } else if (cp < 0x10000) {
      out.push(0xe0 | (cp >> 12), 0x80 | ((cp >> 6) & 0x3f), 0x80 | (cp & 0x3f));
    } else {
      out.push(
        0xf0 | (cp >> 18),
        0x80 | ((cp >> 12) & 0x3f),
        0x80 | ((cp >> 6) & 0x3f),
        0x80 | (cp & 0x3f),
      );
    }
  }
  return new Uint8Array(out);
}

// payloadText returns the decoded payload, using the server provided text when
// available and falling back to base64 decoding.
export function payloadText(message) {
  if (!message) {
    return '';
  }
  if (typeof message.text === 'string' && message.text !== '') {
    return message.text;
  }
  if (!message.payload) {
    return '';
  }
  try {
    return utf8Decode(base64Decode(message.payload));
  } catch (err) {
    return '';
  }
}

export function hexDump(message, maxBytes) {
  const limit = maxBytes || 512;
  let bytes;
  try {
    bytes = base64Decode(message.payload || '');
  } catch (err) {
    return '';
  }
  const n = Math.min(bytes.length, limit);
  const lines = [];
  for (let off = 0; off < n; off += 16) {
    const chunk = [];
    for (let i = off; i < Math.min(off + 16, n); i++) {
      chunk.push((bytes[i] < 16 ? '0' : '') + bytes[i].toString(16));
    }
    lines.push(('0000000' + off.toString(16)).slice(-8) + '  ' + chunk.join(' '));
  }
  if (bytes.length > limit) {
    lines.push('... (' + bytes.length + ' bytes)');
  }
  return lines.join('\n');
}

export function formatTime(ns) {
  if (!ns) {
    return '';
  }
  const ms = Math.floor(ns / 1e6);
  const d = new Date(ms);
  const pad = (n, width) => {
    const s = String(n);
    return s.length >= width ? s : '0000000000'.slice(0, width - s.length) + s;
  };
  return (
    d.getFullYear() +
    '-' +
    pad(d.getMonth() + 1, 2) +
    '-' +
    pad(d.getDate(), 2) +
    ' ' +
    pad(d.getHours(), 2) +
    ':' +
    pad(d.getMinutes(), 2) +
    ':' +
    pad(d.getSeconds(), 2) +
    '.' +
    pad(d.getMilliseconds(), 3)
  );
}

// displayPayload renders one message body for the chat-style item: JSON is
// pretty printed, Base64/Hex are shown as-is, everything else as text.
// maxBytes > 0 caps what is rendered (the "max payload display size" setting).
export function displayPayload(message, type, maxBytes) {
  if (!message) {
    return '';
  }
  const limit = maxBytes > 0 ? Math.floor(maxBytes) : 0;
  if (type === 'Base64') {
    return clipPayload(message.payload || '', limit);
  }
  if (type === 'Hex') {
    return clipPayload(hexDump(message, 1024), limit);
  }
  const text = payloadText(message);
  if (type === 'JSON' && !(limit && text.length > limit)) {
    try {
      return JSON.stringify(JSON.parse(text), null, 2);
    } catch (err) {
      return clipPayload(text, limit);
    }
  }
  return clipPayload(text, limit);
}

// clipPayload cuts a rendered payload and appends the original size so the
// reader knows the rest exists (and can use the detail dialog/export).
export function clipPayload(text, limit) {
  const source = String(text || '');
  if (!limit || source.length <= limit) {
    return source;
  }
  return source.slice(0, limit) + '\n…（已截断，原始 ' + source.length + ' 字符）';
}

export function truncate(text, max) {
  if (!text) {
    return '';
  }
  const limit = max || 160;
  return text.length > limit ? text.slice(0, limit) + '…' : text;
}

export function formatBytes(n) {
  const num = Number(n || 0);
  if (num < 1024) {
    return num + ' B';
  }
  if (num < 1024 * 1024) {
    return (num / 1024).toFixed(1) + ' KB';
  }
  if (num < 1024 * 1024 * 1024) {
    return (num / (1024 * 1024)).toFixed(1) + ' MB';
  }
  return (num / (1024 * 1024 * 1024)).toFixed(2) + ' GB';
}
