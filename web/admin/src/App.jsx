import { useCallback, useEffect, useState } from 'react';
import { createClient, getStoredToken, request, setStoredToken, setUnauthorizedHandler } from './api.js';
import { Empty, Field, Tag, ToastProvider, useLoader, useToast } from './ui.jsx';
import { fmtTime, fmtNumber } from './util.js';
import { AccountsPage, GroupsPage, KeysPage, ProxiesPage, UsersPage } from './pages/resource.jsx';
import {
  AuditsPage,
  ModerationPage,
  MonitorsPage,
  OrdersPage,
  OverviewPage,
  PlansPage,
  PlatformsPage,
  ProfilePage,
  RedeemPage,
  SubscriptionsPage,
  UsagePage,
} from './pages/business.jsx';

const ADMIN_NAV = [
  { label: '概览', items: [{ key: 'dashboard', label: '仪表盘', icon: '◈' }] },
  {
    label: '资源',
    items: [
      { key: 'users', label: '用户管理', icon: '👤' },
      { key: 'groups', label: '账号分组', icon: '🗂' },
      { key: 'accounts', label: '上游账号', icon: '🔑' },
      { key: 'proxies', label: '代理管理', icon: '🌐' },
      { key: 'keys', label: 'API Key', icon: '⚡' },
    ],
  },
  {
    label: '商业化',
    items: [
      { key: 'plans', label: '套餐', icon: '💳' },
      { key: 'orders', label: '订单', icon: '🧾' },
      { key: 'subscriptions', label: '订阅', icon: '📅' },
      { key: 'redeem', label: '兑换码', icon: '🎟' },
    ],
  },
  {
    label: '运营',
    items: [
      { key: 'monitors', label: '渠道监控', icon: '📡' },
      { key: 'moderation', label: '内容审核', icon: '🛡' },
      { key: 'usage', label: '用量日志', icon: '📊' },
      { key: 'audits', label: '审计日志', icon: '📜' },
      { key: 'platforms', label: '平台', icon: '🧩' },
    ],
  },
  { label: '账户', items: [{ key: 'profile', label: '账号设置', icon: '⚙' }] },
];

const USER_NAV = [
  {
    label: '概览',
    items: [
      { key: 'overview', label: '我的概览', icon: '◈' },
      { key: 'keys', label: '我的 API Key', icon: '⚡' },
      { key: 'usage', label: '我的用量', icon: '📊' },
    ],
  },
  {
    label: '订阅',
    items: [
      { key: 'plans', label: '购买套餐', icon: '💳' },
      { key: 'orders', label: '我的订单', icon: '🧾' },
      { key: 'redeem', label: '兑换码', icon: '🎟' },
    ],
  },
  { label: '账户', items: [{ key: 'profile', label: '账号设置', icon: '⚙' }] },
];

function allTitles(nav) {
  const m = {};
  nav.forEach((g) => g.items.forEach((i) => (m[i.key] = i.label)));
  return m;
}

function DashboardPage({ client }) {
  const { data, loading } = useLoader(async () => {
    const [stats, platforms, audits] = await Promise.all([
      client.get('/admin/api/stats'),
      client.get('/admin/api/platforms'),
      client.get('/admin/api/audits'),
    ]);
    return { stats: stats || {}, platforms: platforms.data || [], audits: audits.data || [] };
  }, []);
  const stats = (data && data.stats) || { users: 0, groups: 0, accounts: 0, proxies: 0, api_keys: 0 };
  const platforms = (data && data.platforms) || [];
  const audits = (data && data.audits) || [];

  return (
    <>
      <div className="stats">
        <div className="stat">
          <div className="k">用户</div>
          <div className="v">{stats.users}</div>
          <div className="d">注册/创建的管理用户</div>
        </div>
        <div className="stat">
          <div className="k">账号分组</div>
          <div className="v">{stats.groups}</div>
          <div className="d">按平台/策略隔离</div>
        </div>
        <div className="stat">
          <div className="k">上游账号</div>
          <div className="v">{stats.accounts}</div>
          <div className="d">已接入的凭证</div>
        </div>
        <div className="stat">
          <div className="k">API Key</div>
          <div className="v">{stats.api_keys}</div>
          <div className="d">本地调用凭证</div>
        </div>
        <div className="stat">
          <div className="k">代理</div>
          <div className="v">{stats.proxies}</div>
          <div className="d">账号级代理绑定</div>
        </div>
      </div>
      <div className="card">
        <div className="card-h">
          <h2>平台适配</h2>
          <span className="sub">统一以标准 Responses API 对外提供</span>
        </div>
        <div className="card-b">
          <div className="platform-grid">
            {platforms.map((p) => (
              <div className="platform-card" key={p.kind}>
                <h3>
                  {p.display_name} <Tag tone={p.enabled ? 'ok' : 'warn'}>{p.enabled ? '已启用' : '未启用'}</Tag>
                </h3>
                <div className="muted">
                  <span className="code">{p.kind}</span>
                </div>
                <p className="muted" style={{ margin: '8px 0 0' }}>
                  {p.description}
                </p>
              </div>
            ))}
            {!platforms.length && <div className="empty">{loading ? '加载中...' : '暂无平台'}</div>}
          </div>
        </div>
      </div>
      <div className="card">
        <div className="card-h">
          <h2>最近审计</h2>
        </div>
        <div className="table-wrap">
          <table>
            <thead>
              <tr>
                <th>时间</th>
                <th>操作者</th>
                <th>动作</th>
                <th>对象</th>
                <th>详情</th>
              </tr>
            </thead>
            <tbody>
              {audits.slice(0, 8).map((a) => (
                <tr key={a.id}>
                  <td className="muted">{fmtTime(a.time)}</td>
                  <td>{a.actor}</td>
                  <td>
                    <span className="code">{a.action}</span>
                  </td>
                  <td>{a.target}</td>
                  <td className="muted">{a.detail}</td>
                </tr>
              ))}
              {!audits.length && <Empty colSpan={5}>{loading ? '加载中...' : '暂无审计记录'}</Empty>}
            </tbody>
          </table>
        </div>
      </div>
    </>
  );
}

function LoginPage({ onLogin }) {
  const [mode, setMode] = useState('password');
  const [form, setForm] = useState({ username: 'admin', password: '', key: '' });
  const [busy, setBusy] = useState(false);
  const set = (k) => (e) => setForm((f) => ({ ...f, [k]: e.target.value }));
  const toast = useToast();

  const submit = async () => {
    setBusy(true);
    try {
      await onLogin(mode, form);
    } catch (e) {
      toast.push(e.message || '登录失败', 'err');
    }
    setBusy(false);
  };

  return (
    <div className="login-wrap">
      <div className="login-card">
        <h1>chat2api 控制台</h1>
        <p>登录以管理账号、分组、API Key、计费与审计</p>
        <div className="tabs">
          <div className={'tab' + (mode === 'password' ? ' active' : '')} onClick={() => setMode('password')}>
            账号登录
          </div>
          <div className={'tab' + (mode === 'key' ? ' active' : '')} onClick={() => setMode('key')}>
            API Key
          </div>
        </div>
        {mode === 'password' ? (
          <>
            <div className="field" style={{ marginBottom: 10 }}>
              <label>用户名</label>
              <input value={form.username} placeholder="admin" onChange={set('username')} onKeyUp={(e) => e.key === 'Enter' && submit()} />
            </div>
            <div className="field" style={{ marginBottom: 14 }}>
              <label>密码</label>
              <input type="password" value={form.password} placeholder="密码" onChange={set('password')} onKeyUp={(e) => e.key === 'Enter' && submit()} />
            </div>
          </>
        ) : (
          <div className="field" style={{ marginBottom: 14 }}>
            <label>管理员 API Key / 会话 Token</label>
            <input type="password" value={form.key} placeholder="sk-... 或 uc_..." onChange={set('key')} onKeyUp={(e) => e.key === 'Enter' && submit()} />
          </div>
        )}
        <button className="btn primary" style={{ width: '100%', height: 36 }} disabled={busy} onClick={submit}>
          {busy ? '登录中...' : '登录'}
        </button>
        <p className="muted" style={{ marginTop: 14 }}>
          初始管理员密码见服务端 conf/admin.credentials.txt 或环境变量 CHAT2API_ADMIN_PASSWORD
        </p>
      </div>
    </div>
  );
}

function Shell({ token, me, onLogout, onMeUpdate }) {
  const toast = useToast();
  const isAdmin = me.role === 'admin';
  const nav = isAdmin ? ADMIN_NAV : USER_NAV;
  const titles = allTitles(nav);
  const [tab, setTab] = useState(isAdmin ? 'dashboard' : 'overview');
  const [platforms, setPlatforms] = useState([]);
  const [refreshSeq, setRefreshSeq] = useState(0);
  const client = createClient(token);

  useEffect(() => {
    if (!isAdmin) return;
    request('GET', '/admin/api/platforms', undefined, token)
      .then((r) => setPlatforms((r && r.data) || []))
      .catch(() => {});
  }, [token, isAdmin]);

  const navigate = useCallback(
    (key) => {
      if (titles[key]) {
        setTab(key);
        setRefreshSeq((n) => n + 1);
      }
    },
    // eslint-disable-next-line react-hooks/exhaustive-deps
    [isAdmin]
  );

  const logout = async () => {
    try {
      if (me.role === 'admin' && me.username) await request('POST', '/api/auth/logout', {}, token);
    } catch (e) {
      /* ignore */
    }
    onLogout();
  };

  const renderPage = () => {
    switch (tab) {
      case 'dashboard':
        return <DashboardPage key={refreshSeq} client={client} />;
      case 'overview':
        return <OverviewPage key={refreshSeq} client={client} me={me} />;
      case 'users':
        return <UsersPage client={client} />;
      case 'groups':
        return <GroupsPage client={client} platforms={platforms} />;
      case 'accounts':
        return <AccountsPage client={client} platforms={platforms} />;
      case 'proxies':
        return <ProxiesPage client={client} />;
      case 'keys':
        return <KeysPage client={client} me={me} />;
      case 'plans':
        return <PlansPage client={client} me={me} onNavigate={navigate} />;
      case 'orders':
        return <OrdersPage client={client} me={me} />;
      case 'subscriptions':
        return <SubscriptionsPage client={client} />;
      case 'redeem':
        return <RedeemPage client={client} me={me} />;
      case 'monitors':
        return <MonitorsPage client={client} platforms={platforms} />;
      case 'moderation':
        return <ModerationPage client={client} />;
      case 'usage':
        return <UsagePage client={client} me={me} />;
      case 'audits':
        return <AuditsPage client={client} />;
      case 'platforms':
        return <PlatformsPage platforms={platforms} />;
      case 'profile':
        return <ProfilePage client={client} me={me} onMeUpdate={onMeUpdate} />;
      default:
        return null;
    }
  };

  return (
    <div className="app">
      <aside className="sidebar">
        <div className="brand">
          <span className="logo">c2</span> chat2api
        </div>
        <nav className="nav">
          {nav.map((group) => (
            <div key={group.label}>
              <div className="nav-group">{group.label}</div>
              {group.items.map((item) => (
                <div key={item.key} className={'nav-item' + (tab === item.key ? ' active' : '')} onClick={() => navigate(item.key)}>
                  <span className="ico">{item.icon}</span>
                  {item.label}
                </div>
              ))}
            </div>
          ))}
        </nav>
        <div className="side-foot">v1.0.8 · {isAdmin ? '管理员控制台' : '用户中心'}</div>
      </aside>
      <div className="main">
        <header className="topbar">
          <h1>{titles[tab] || '控制台'}</h1>
          {!isAdmin && <span className="tag info">普通用户</span>}
          <div className="spacer" />
          <button className="btn sm" onClick={() => setRefreshSeq((n) => n + 1)}>
            刷新
          </button>
          <div className="user-chip">
            <span className="avatar">{(me.username || 'A').slice(0, 1).toUpperCase()}</span>
            {me.username || 'admin'}
            {me.role === 'admin' && <span className="tag info">admin</span>}
          </div>
          <button className="btn sm" onClick={logout}>
            退出
          </button>
        </header>
        <div className="content">{renderPage()}</div>
      </div>
    </div>
  );
}

function AppInner() {
  const toast = useToast();
  const [auth, setAuth] = useState({ token: '', me: null });
  const [booting, setBooting] = useState(!!getStoredToken());

  useEffect(() => {
    setUnauthorizedHandler((tok) => {
      // 只在当前 token 失效时清理；登录请求本身不带旧 token
      if (tok && tok === getStoredToken()) {
        setStoredToken('');
        setAuth({ token: '', me: null });
      }
    });
  }, []);

  useEffect(() => {
    const stored = getStoredToken();
    if (!stored) return;
    (async () => {
      try {
        const r = await request('GET', '/api/auth/me', undefined, stored);
        if (r && r.user) {
          setAuth({ token: stored, me: r.user });
          setBooting(false);
          return;
        }
      } catch (e) {
        /* 可能不是会话 token，继续尝试管理员 key */
      }
      try {
        await request('GET', '/admin/api/stats', undefined, stored);
        setAuth({ token: stored, me: { username: 'admin', role: 'admin', status: 'active' } });
      } catch (e) {
        setStoredToken('');
      }
      setBooting(false);
    })();
  }, []);

  const handleLogin = async (mode, form) => {
    if (mode === 'password') {
      const r = await request('POST', '/api/auth/login', { username: form.username, password: form.password }, '');
      setStoredToken(r.token);
      setAuth({ token: r.token, me: r.user });
      toast.push('登录成功');
      return;
    }
    const key = (form.key || '').trim();
    if (!key) throw new Error('请输入 API Key');
    try {
      const r = await request('GET', '/api/auth/me', undefined, key);
      if (r && r.user) {
        setStoredToken(key);
        setAuth({ token: key, me: r.user });
        toast.push('已连接');
        return;
      }
    } catch (e) {
      /* 不是用户会话 token，尝试管理员 key */
    }
    const r = await request('GET', '/admin/api/stats', undefined, key);
    if (r) {
      setStoredToken(key);
      setAuth({ token: key, me: { username: 'admin', role: 'admin', status: 'active' } });
      toast.push('管理员连接成功');
    }
  };

  const logout = () => {
    setStoredToken('');
    setAuth({ token: '', me: null });
    toast.push('已退出');
  };

  if (booting) {
    return (
      <div className="login-wrap">
        <div className="login-card">
          <h1>chat2api 控制台</h1>
          <p>正在恢复会话...</p>
        </div>
      </div>
    );
  }

  if (!auth.token || !auth.me) {
    return <LoginPage onLogin={handleLogin} />;
  }

  return (
    <Shell
      key={auth.token}
      token={auth.token}
      me={auth.me}
      onLogout={logout}
      onMeUpdate={(u) => setAuth((a) => ({ ...a, me: u }))}
    />
  );
}

export default function App() {
  return (
    <ToastProvider>
      <AppInner />
    </ToastProvider>
  );
}
