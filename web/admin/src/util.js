export function fmtTime(v) {
  if (!v) return '-';
  const d = new Date(v);
  if (isNaN(d.getTime())) return '-';
  return d.toLocaleString('zh-CN', { hour12: false });
}

export function fmtUnix(v) {
  if (!v) return '-';
  return new Date(v * 1000).toLocaleString('zh-CN', { hour12: false });
}

export function fmtMoney(cents) {
  return '¥' + ((Number(cents) || 0) / 100).toFixed(2);
}

export function fmtNumber(v) {
  return (Number(v) || 0).toLocaleString();
}

export function copyText(text, onDone) {
  if (navigator.clipboard && navigator.clipboard.writeText) {
    navigator.clipboard.writeText(text).then(() => onDone && onDone());
    return;
  }
  const ta = document.createElement('textarea');
  ta.value = text;
  document.body.appendChild(ta);
  ta.select();
  try {
    document.execCommand('copy');
    onDone && onDone();
  } catch (e) {
    /* ignore */
  }
  document.body.removeChild(ta);
}

export function toISO(v) {
  if (!v) return null;
  const d = new Date(v);
  if (isNaN(d.getTime())) return null;
  return d.toISOString();
}

export function toLocalInput(v) {
  if (!v) return '';
  const d = new Date(v);
  if (isNaN(d.getTime())) return '';
  const pad = (n) => String(n).padStart(2, '0');
  return `${d.getFullYear()}-${pad(d.getMonth() + 1)}-${pad(d.getDate())}T${pad(d.getHours())}:${pad(d.getMinutes())}`;
}
