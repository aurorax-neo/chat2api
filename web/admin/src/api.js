const TOKEN_KEY = 'chat2api_token';
let unauthorizedHandler = null;

export function getStoredToken() {
  return localStorage.getItem(TOKEN_KEY) || '';
}
export function setStoredToken(token) {
  if (token) localStorage.setItem(TOKEN_KEY, token);
  else localStorage.removeItem(TOKEN_KEY);
}
export function setUnauthorizedHandler(fn) {
  unauthorizedHandler = fn;
}

export async function request(method, url, body, token) {
  const headers = { 'Content-Type': 'application/json' };
  if (token) headers.Authorization = 'Bearer ' + token;
  let res;
  try {
    res = await fetch(url, {
      method,
      headers,
      body: body === undefined ? undefined : JSON.stringify(body),
    });
  } catch (e) {
    throw new Error('网络请求失败: ' + (e && e.message ? e.message : 'unknown'));
  }
  let data = null;
  const text = await res.text();
  if (text) {
    try {
      data = JSON.parse(text);
    } catch (e) {
      data = { error: text.slice(0, 200) };
    }
  }
  if (!res.ok) {
    let msg =
      (data && (data.error || (data.detail && (data.detail.msg || data.detail.error)) || data.message)) ||
      'HTTP ' + res.status;
    if (typeof msg !== 'string') msg = JSON.stringify(msg);
    if (res.status === 401 && unauthorizedHandler) unauthorizedHandler(token);
    const err = new Error(msg);
    err.status = res.status;
    throw err;
  }
  return data;
}

export function createClient(token) {
  return {
    token,
    get: (url) => request('GET', url, undefined, token),
    post: (url, body) => request('POST', url, body === undefined ? {} : body, token),
    put: (url, body) => request('PUT', url, body, token),
    del: (url) => request('DELETE', url, undefined, token),
  };
}
