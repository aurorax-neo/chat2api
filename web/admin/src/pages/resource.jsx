import { useState } from 'react';
import { Empty, Field, Modal, Progress, StatusTag, Tag, useLoader, useToast } from '../ui.jsx';
import { copyText, fmtTime, fmtUnix, toISO, toLocalInput } from '../util.js';

const emptyUserForm = { username: '', password: '', email: '', role: 'user', status: 'active', notes: '' };

export function UsersPage({ client }) {
  const toast = useToast();
  const { data, loading, reload } = useLoader(async () => (await client.get('/admin/api/users')).data || [], []);
  const users = data || [];
  const [modal, setModal] = useState(null);
  const [editingId, setEditingId] = useState(null);
  const [form, setForm] = useState(emptyUserForm);
  const [saving, setSaving] = useState(false);
  const set = (k) => (e) => setForm((f) => ({ ...f, [k]: e.target.value }));

  const openNew = () => {
    setEditingId(null);
    setForm(emptyUserForm);
    setModal('user');
  };
  const openEdit = (u) => {
    setEditingId(u.id);
    setForm({ username: u.username, password: '', email: u.email || '', role: u.role, status: u.status, notes: u.notes || '' });
    setModal('user');
  };
  const save = async () => {
    setSaving(true);
    try {
      if (editingId) {
        const body = { email: form.email, role: form.role, status: form.status, notes: form.notes };
        if (form.password) body.password = form.password;
        await client.put('/admin/api/users/' + editingId, body);
      } else {
        await client.post('/admin/api/users', form);
      }
      setModal(null);
      toast.push('已保存');
      await reload();
    } catch (e) {
      toast.push(e.message, 'err');
    }
    setSaving(false);
  };
  const toggle = async (u) => {
    try {
      await client.put('/admin/api/users/' + u.id, { status: u.status === 'active' ? 'disabled' : 'active' });
      await reload();
    } catch (e) {
      toast.push(e.message, 'err');
    }
  };
  const remove = async (u) => {
    if (!confirm('删除用户 ' + u.username + ' 及其 API Key？')) return;
    try {
      await client.del('/admin/api/users/' + u.id);
      await reload();
    } catch (e) {
      toast.push(e.message, 'err');
    }
  };

  return (
    <div className="card">
      <div className="card-h">
        <h2>用户管理</h2>
        <div className="right">
          <span className="muted">共 {users.length} 个</span>
          <button className="btn primary sm" onClick={openNew}>
            新建用户
          </button>
        </div>
      </div>
      <div className="table-wrap">
        <table>
          <thead>
            <tr>
              <th>ID</th>
              <th>用户名</th>
              <th>邮箱</th>
              <th>角色</th>
              <th>状态</th>
              <th>余额 Token</th>
              <th>已用 Token</th>
              <th>备注</th>
              <th>操作</th>
            </tr>
          </thead>
          <tbody>
            {users.map((u) => (
              <tr key={u.id}>
                <td>{u.id}</td>
                <td>{u.username}</td>
                <td>{u.email || '-'}</td>
                <td>
                  <Tag tone={u.role === 'admin' ? 'info' : ''}>{u.role}</Tag>
                </td>
                <td>
                  <StatusTag value={u.status} />
                </td>
                <td>{u.balance_tokens}</td>
                <td>{u.used_tokens}</td>
                <td className="muted">{u.notes}</td>
                <td>
                  <div className="row-actions">
                    <button className="btn sm" onClick={() => openEdit(u)}>
                      编辑
                    </button>
                    <button className="btn sm" onClick={() => toggle(u)}>
                      {u.status === 'active' ? '禁用' : '启用'}
                    </button>
                    <button className="btn sm danger" onClick={() => remove(u)}>
                      删除
                    </button>
                  </div>
                </td>
              </tr>
            ))}
            {!users.length && <Empty colSpan={9}>{loading ? '加载中...' : '暂无用户'}</Empty>}
          </tbody>
        </table>
      </div>
      {modal === 'user' && (
        <Modal title={editingId ? '编辑用户' : '新建用户'} onClose={() => setModal(null)} onSave={save} saving={saving}>
          <div className="form-grid">
            <Field label="用户名">
              <input value={form.username} disabled={!!editingId} onChange={set('username')} />
            </Field>
            <Field label="密码" hint={editingId ? '(留空不改)' : ''}>
              <input type="password" value={form.password} onChange={set('password')} />
            </Field>
            <Field label="邮箱">
              <input value={form.email} onChange={set('email')} />
            </Field>
            <Field label="角色">
              <select value={form.role} onChange={set('role')}>
                <option value="user">user</option>
                <option value="admin">admin</option>
              </select>
            </Field>
            <Field label="状态">
              <select value={form.status} onChange={set('status')}>
                <option value="active">active</option>
                <option value="disabled">disabled</option>
              </select>
            </Field>
            <Field label="备注" wide>
              <input value={form.notes} onChange={set('notes')} />
            </Field>
          </div>
        </Modal>
      )}
    </div>
  );
}

const emptyGroupForm = { name: '', platform: 'chatgpt', status: 'active', rpm: 0, allowlistText: '', description: '' };

export function GroupsPage({ client, platforms }) {
  const toast = useToast();
  const { data, loading, reload } = useLoader(async () => (await client.get('/admin/api/groups')).data || [], []);
  const groups = data || [];
  const [modal, setModal] = useState(null);
  const [editingId, setEditingId] = useState(null);
  const [form, setForm] = useState(emptyGroupForm);
  const [saving, setSaving] = useState(false);
  const set = (k) => (e) => setForm((f) => ({ ...f, [k]: e.target.value }));

  const openNew = () => {
    setEditingId(null);
    setForm(emptyGroupForm);
    setModal('group');
  };
  const openEdit = (g) => {
    setEditingId(g.id);
    setForm({
      name: g.name,
      platform: g.platform,
      status: g.status,
      rpm: g.rpm || 0,
      allowlistText: (g.model_allowlist || []).join(', '),
      description: g.description || '',
    });
    setModal('group');
  };
  const save = async () => {
    setSaving(true);
    try {
      const body = {
        name: form.name,
        platform: form.platform,
        status: form.status,
        description: form.description,
        rpm: Number(form.rpm) || 0,
        model_allowlist: form.allowlistText
          .split(',')
          .map((s) => s.trim())
          .filter(Boolean),
      };
      if (editingId) await client.put('/admin/api/groups/' + editingId, body);
      else await client.post('/admin/api/groups', body);
      setModal(null);
      toast.push('已保存');
      await reload();
    } catch (e) {
      toast.push(e.message, 'err');
    }
    setSaving(false);
  };
  const remove = async (g) => {
    if (!confirm('删除分组 ' + g.name + '？账号和 Key 将回退到默认分组')) return;
    try {
      await client.del('/admin/api/groups/' + g.id);
      await reload();
    } catch (e) {
      toast.push(e.message, 'err');
    }
  };

  return (
    <div className="card">
      <div className="card-h">
        <h2>账号分组</h2>
        <div className="right">
          <button className="btn primary sm" onClick={openNew}>
            新建分组
          </button>
        </div>
      </div>
      <div className="table-wrap">
        <table>
          <thead>
            <tr>
              <th>ID</th>
              <th>名称</th>
              <th>平台</th>
              <th>状态</th>
              <th>模型白名单</th>
              <th>RPM</th>
              <th>账号数</th>
              <th>Key 数</th>
              <th>说明</th>
              <th>操作</th>
            </tr>
          </thead>
          <tbody>
            {groups.map((g) => (
              <tr key={g.id}>
                <td>{g.id}</td>
                <td>{g.name}</td>
                <td>
                  <Tag tone="info">{g.platform}</Tag>
                </td>
                <td>
                  <StatusTag value={g.status} />
                </td>
                <td>
                  <span className="muted">{(g.model_allowlist || []).join(', ') || '不限'}</span>
                </td>
                <td>{g.rpm || 0}</td>
                <td>{g.account_count}</td>
                <td>{g.key_count}</td>
                <td className="muted">{g.description}</td>
                <td>
                  <div className="row-actions">
                    <button className="btn sm" onClick={() => openEdit(g)}>
                      编辑
                    </button>
                    <button className="btn sm danger" onClick={() => remove(g)}>
                      删除
                    </button>
                  </div>
                </td>
              </tr>
            ))}
            {!groups.length && <Empty colSpan={10}>{loading ? '加载中...' : '暂无分组'}</Empty>}
          </tbody>
        </table>
      </div>
      {modal === 'group' && (
        <Modal title={editingId ? '编辑分组' : '新建分组'} onClose={() => setModal(null)} onSave={save} saving={saving}>
          <div className="form-grid">
            <Field label="名称">
              <input value={form.name} onChange={set('name')} />
            </Field>
            <Field label="平台">
              <select value={form.platform} onChange={set('platform')}>
                {(platforms || []).map((p) => (
                  <option key={p.kind} value={p.kind}>
                    {p.display_name} ({p.kind})
                  </option>
                ))}
              </select>
            </Field>
            <Field label="状态">
              <select value={form.status} onChange={set('status')}>
                <option value="active">active</option>
                <option value="disabled">disabled</option>
              </select>
            </Field>
            <Field label="RPM 限制" hint="(0=不限)">
              <input type="number" min="0" value={form.rpm} onChange={set('rpm')} />
            </Field>
            <Field label="模型白名单" hint="(逗号分隔，留空不限)" wide>
              <input value={form.allowlistText} placeholder="gpt-6, auto" onChange={set('allowlistText')} />
            </Field>
            <Field label="描述" wide>
              <input value={form.description} onChange={set('description')} />
            </Field>
          </div>
        </Modal>
      )}
    </div>
  );
}

const emptyAccountForm = {
  name: '',
  platform: 'chatgpt',
  group_id: 0,
  proxy_id: 0,
  access_token: '',
  refresh_token: '',
  base_url: '',
  wire_api: 'responses',
  account_id: '',
  team_user_id: '',
  puid: '',
  email: '',
  priority: 0,
  status: 'active',
};

export function AccountsPage({ client, platforms }) {
  const toast = useToast();
  const { data, loading, reload } = useLoader(async () => {
    const [accounts, groups, proxies] = await Promise.all([
      client.get('/admin/api/accounts'),
      client.get('/admin/api/groups'),
      client.get('/admin/api/proxies'),
    ]);
    return { accounts: accounts.data || [], groups: groups.data || [], proxies: proxies.data || [] };
  }, []);
  const accounts = (data && data.accounts) || [];
  const groups = (data && data.groups) || [];
  const proxies = (data && data.proxies) || [];
  const [filterGroup, setFilterGroup] = useState(0);
  const [modal, setModal] = useState(null);
  const [editingId, setEditingId] = useState(null);
  const [form, setForm] = useState(emptyAccountForm);
  const [saving, setSaving] = useState(false);
  const set = (k) => (e) => setForm((f) => ({ ...f, [k]: e.target.value }));

  const yesNo = (v) => (v === 'true' || v === true ? true : false);
  const filtered = filterGroup ? accounts.filter((a) => a.group_id === filterGroup) : accounts;

  const openNew = () => {
    setEditingId(null);
    setForm({ ...emptyAccountForm, group_id: (groups[0] || {}).id || 0 });
    setModal('account');
  };
  const openEdit = (a) => {
    setEditingId(a.id);
    setForm({
      name: a.name,
      platform: a.platform,
      group_id: a.group_id,
      proxy_id: a.proxy_id || 0,
      access_token: '',
      refresh_token: '',
      base_url: a.base_url || '',
      wire_api: (a.extra && a.extra.wire_api) || 'responses',
      account_id: a.account_id || '',
      team_user_id: a.team_user_id || '',
      puid: a.puid || '',
      email: a.email || '',
      priority: a.priority || 0,
      status: a.status,
    });
    setModal('account');
  };
  const save = async () => {
    setSaving(true);
    try {
      const body = {
        name: form.name,
        platform: form.platform,
        group_id: Number(form.group_id) || 0,
        proxy_id: Number(form.proxy_id) || 0,
        base_url: form.base_url,
        extra: { wire_api: form.wire_api || 'responses' },
        account_id: form.account_id,
        team_user_id: form.team_user_id,
        puid: form.puid,
        email: form.email,
        priority: Number(form.priority) || 0,
        status: form.status,
      };
      if (form.access_token) body.access_token = form.access_token;
      if (form.refresh_token) body.refresh_token = form.refresh_token;
      if (editingId) await client.put('/admin/api/accounts/' + editingId, body);
      else await client.post('/admin/api/accounts', body);
      setModal(null);
      toast.push('已保存');
      await reload();
    } catch (e) {
      toast.push(e.message, 'err');
    }
    setSaving(false);
  };
  const toggle = async (a) => {
    try {
      await client.put('/admin/api/accounts/' + a.id, { status: a.status === 'active' ? 'disabled' : 'active' });
      await reload();
    } catch (e) {
      toast.push(e.message, 'err');
    }
  };
  const refresh = async (a) => {
    toast.push('刷新 token 中...');
    try {
      await client.post('/admin/api/accounts/' + a.id + '/refresh');
      toast.push('token 已刷新');
      await reload();
    } catch (e) {
      toast.push(e.message, 'err');
    }
  };
  const remove = async (a) => {
    if (!confirm('删除账号 ' + a.name + '？')) return;
    try {
      await client.del('/admin/api/accounts/' + a.id);
      await reload();
    } catch (e) {
      toast.push(e.message, 'err');
    }
  };

  return (
    <div className="card">
      <div className="card-h">
        <h2>上游账号</h2>
        <div className="right">
          <select className="btn sm" value={filterGroup} onChange={(e) => setFilterGroup(Number(e.target.value))}>
            <option value={0}>全部分组</option>
            {groups.map((g) => (
              <option key={g.id} value={g.id}>
                {g.name}
              </option>
            ))}
          </select>
          <button className="btn primary sm" onClick={openNew}>
            新建账号
          </button>
        </div>
      </div>
      <div className="table-wrap">
        <table>
          <thead>
            <tr>
              <th>ID</th>
              <th>名称</th>
              <th>平台</th>
              <th>分组</th>
              <th>代理绑定</th>
              <th>凭证</th>
              <th>优先级</th>
              <th>状态</th>
              <th>过期时间</th>
              <th>操作</th>
            </tr>
          </thead>
          <tbody>
            {filtered.map((a) => (
              <tr key={a.id}>
                <td>{a.id}</td>
                <td>
                  <div>{a.name}</div>
                  <div className="muted">{a.email}</div>
                </td>
                <td>
                  <Tag tone="info">{a.platform}</Tag>
                </td>
                <td>{a.group_name || a.group_id}</td>
                <td>{a.proxy_id ? <span className="code">{a.proxy_url}</span> : <span className="muted">全局代理</span>}</td>
                <td>
                  <span className="code">{a.access_token}</span>
                  <div className="muted" style={{ marginTop: 3 }}>
                    {a.has_refresh_token ? 'refresh ✓ ' : ''}
                    {a.base_url}
                  </div>
                </td>
                <td>{a.priority}</td>
                <td>
                  <StatusTag value={a.status} />
                </td>
                <td className="muted">{fmtUnix(a.expires_at)}</td>
                <td>
                  <div className="row-actions">
                    <button className="btn sm" onClick={() => openEdit(a)}>
                      编辑
                    </button>
                    {a.platform === 'chatgpt' && a.has_refresh_token && (
                      <button className="btn sm" onClick={() => refresh(a)}>
                        刷新 token
                      </button>
                    )}
                    <button className="btn sm" onClick={() => toggle(a)}>
                      {a.status === 'active' ? '禁用' : '启用'}
                    </button>
                    <button className="btn sm danger" onClick={() => remove(a)}>
                      删除
                    </button>
                  </div>
                </td>
              </tr>
            ))}
            {!filtered.length && <Empty colSpan={10}>{loading ? '加载中...' : '暂无账号'}</Empty>}
          </tbody>
        </table>
      </div>
      {modal === 'account' && (
        <Modal title={editingId ? '编辑上游账号' : '新建上游账号'} onClose={() => setModal(null)} onSave={save} saving={saving}>
          <div className="form-grid">
            <Field label="名称">
              <input value={form.name} onChange={set('name')} />
            </Field>
            <Field label="分组">
              <select value={form.group_id} onChange={set('group_id')}>
                {groups.map((g) => (
                  <option key={g.id} value={g.id}>
                    {g.name} [{g.platform}]
                  </option>
                ))}
              </select>
            </Field>
            <Field label="平台">
              <select value={form.platform} onChange={set('platform')}>
                {(platforms || []).map((p) => (
                  <option key={p.kind} value={p.kind}>
                    {p.display_name}
                  </option>
                ))}
              </select>
            </Field>
            <Field label="代理绑定">
              <select value={form.proxy_id} onChange={set('proxy_id')}>
                <option value={0}>全局代理</option>
                {proxies.map((p) => (
                  <option key={p.id} value={p.id}>
                    {p.name} · {p.url}
                  </option>
                ))}
              </select>
            </Field>
            <Field label="Access Token" hint={editingId ? '(留空不改)' : ''} wide>
              <input value={form.access_token} placeholder="eyJ... 或 API key" onChange={set('access_token')} />
            </Field>
            <Field label="Refresh Token" hint="(可选)" wide>
              <input value={form.refresh_token} onChange={set('refresh_token')} />
            </Field>
            <Field label="Base URL" hint="(openai/anthropic/gemini 可选)">
              <input value={form.base_url} placeholder="https://api.openai.com/v1" onChange={set('base_url')} />
            </Field>
            <Field label="wire_api">
              <select value={form.wire_api} onChange={set('wire_api')}>
                <option value="responses">responses</option>
                <option value="chat_completions">chat_completions</option>
              </select>
            </Field>
            <Field label="账号 ID">
              <input value={form.account_id} onChange={set('account_id')} />
            </Field>
            <Field label="Team User ID">
              <input value={form.team_user_id} onChange={set('team_user_id')} />
            </Field>
            <Field label="PUID">
              <input value={form.puid} onChange={set('puid')} />
            </Field>
            <Field label="邮箱">
              <input value={form.email} onChange={set('email')} />
            </Field>
            <Field label="优先级" hint="(小优先)">
              <input type="number" value={form.priority} onChange={set('priority')} />
            </Field>
            <Field label="状态">
              <select value={form.status} onChange={set('status')}>
                <option value="active">active</option>
                <option value="disabled">disabled</option>
              </select>
            </Field>
          </div>
        </Modal>
      )}
    </div>
  );
}

export function ProxiesPage({ client }) {
  const toast = useToast();
  const { data, loading, reload } = useLoader(async () => (await client.get('/admin/api/proxies')).data || [], []);
  const proxies = data || [];
  const [modal, setModal] = useState(null);
  const [editingId, setEditingId] = useState(null);
  const [form, setForm] = useState({ name: '', url: '', status: 'active' });
  const [saving, setSaving] = useState(false);
  const set = (k) => (e) => setForm((f) => ({ ...f, [k]: e.target.value }));

  const openNew = () => {
    setEditingId(null);
    setForm({ name: '', url: '', status: 'active' });
    setModal('proxy');
  };
  const openEdit = (p) => {
    setEditingId(p.id);
    setForm({ name: p.name, url: p.url, status: p.status });
    setModal('proxy');
  };
  const save = async () => {
    setSaving(true);
    try {
      if (editingId) await client.put('/admin/api/proxies/' + editingId, form);
      else await client.post('/admin/api/proxies', form);
      setModal(null);
      toast.push('已保存');
      await reload();
    } catch (e) {
      toast.push(e.message, 'err');
    }
    setSaving(false);
  };
  const test = async (p) => {
    toast.push('检测中...');
    try {
      const r = await client.post('/admin/api/proxies/' + p.id + '/test');
      toast.push(r.last_ok ? '代理可用 · ' + r.latency_ms + ' ms' : '代理失败: ' + (r.last_error || '未知错误'), r.last_ok ? 'ok' : 'err');
      await reload();
    } catch (e) {
      toast.push(e.message, 'err');
    }
  };
  const remove = async (p) => {
    if (!confirm('删除代理 ' + p.name + '？绑定账号将回退到全局代理')) return;
    try {
      await client.del('/admin/api/proxies/' + p.id);
      await reload();
    } catch (e) {
      toast.push(e.message, 'err');
    }
  };

  return (
    <div className="card">
      <div className="card-h">
        <h2>代理管理</h2>
        <div className="right">
          <button className="btn primary sm" onClick={openNew}>
            新建代理
          </button>
        </div>
      </div>
      <div className="table-wrap">
        <table>
          <thead>
            <tr>
              <th>ID</th>
              <th>名称</th>
              <th>URL</th>
              <th>状态</th>
              <th>绑定账号</th>
              <th>最近检测</th>
              <th>延迟</th>
              <th>操作</th>
            </tr>
          </thead>
          <tbody>
            {proxies.map((p) => (
              <tr key={p.id}>
                <td>{p.id}</td>
                <td>{p.name}</td>
                <td>
                  <span className="code">{p.url}</span>
                </td>
                <td>
                  <StatusTag value={p.status} />
                </td>
                <td>{p.bound_accounts}</td>
                <td>
                  {p.last_check_at ? (
                    <>
                      <Tag tone={p.last_ok ? 'ok' : 'err'}>{p.last_ok ? '连通' : '失败'}</Tag>{' '}
                      <span className="muted">{fmtTime(p.last_check_at)}</span>
                    </>
                  ) : (
                    <span className="muted">未检测</span>
                  )}
                </td>
                <td>{p.latency_ms ? p.latency_ms + ' ms' : '-'}</td>
                <td>
                  <div className="row-actions">
                    <button className="btn sm" onClick={() => test(p)}>
                      测试
                    </button>
                    <button className="btn sm" onClick={() => openEdit(p)}>
                      编辑
                    </button>
                    <button className="btn sm danger" onClick={() => remove(p)}>
                      删除
                    </button>
                  </div>
                </td>
              </tr>
            ))}
            {!proxies.length && <Empty colSpan={8}>{loading ? '加载中...' : '暂无代理'}</Empty>}
          </tbody>
        </table>
      </div>
      {modal === 'proxy' && (
        <Modal title={editingId ? '编辑代理' : '新建代理'} onClose={() => setModal(null)} onSave={save} saving={saving}>
          <div className="form-grid">
            <Field label="名称">
              <input value={form.name} onChange={set('name')} />
            </Field>
            <Field label="状态">
              <select value={form.status} onChange={set('status')}>
                <option value="active">active</option>
                <option value="disabled">disabled</option>
              </select>
            </Field>
            <Field label="代理 URL" wide>
              <input value={form.url} placeholder="http://user:pass@host:port" onChange={set('url')} />
            </Field>
          </div>
        </Modal>
      )}
    </div>
  );
}

export function KeysPage({ client, me }) {
  const toast = useToast();
  const isAdmin = me.role === 'admin';
  const { data, loading, reload } = useLoader(async () => {
    if (isAdmin) {
      const [keys, users, groups] = await Promise.all([
        client.get('/admin/api/keys'),
        client.get('/admin/api/users'),
        client.get('/admin/api/groups'),
      ]);
      return { keys: keys.data || [], users: users.data || [], groups: groups.data || [] };
    }
    return { keys: (await client.get('/api/keys')).data || [], users: [], groups: [] };
  }, [isAdmin]);
  const keys = (data && data.keys) || [];
  const users = (data && data.users) || [];
  const groups = (data && data.groups) || [];
  const [modal, setModal] = useState(null);
  const [editingId, setEditingId] = useState(null);
  const [saving, setSaving] = useState(false);
  const emptyForm = () => ({
    name: '',
    user_id: isAdmin ? me.id || (users[0] || {}).id || 0 : me.id || 0,
    group_id: (groups[0] || {}).id || 0,
    quota: 0,
    expires_at: '',
    status: 'active',
  });
  const [form, setForm] = useState(emptyForm);
  const set = (k) => (e) => setForm((f) => ({ ...f, [k]: e.target.value }));

  const openNew = () => {
    setEditingId(null);
    setForm(emptyForm());
    setModal('key');
  };
  const openEdit = (k) => {
    setEditingId(k.id);
    setForm({
      name: k.name,
      user_id: k.user_id,
      group_id: k.group_id,
      quota: k.quota_tokens || 0,
      expires_at: toLocalInput(k.expires_at),
      status: k.status,
    });
    setModal('key');
  };
  const save = async () => {
    setSaving(true);
    try {
      const expires = toISO(form.expires_at);
      if (isAdmin) {
        if (editingId) {
          const body = { name: form.name, group_id: Number(form.group_id) || 0, quota_tokens: Number(form.quota) || 0, status: form.status };
          if (expires) body.expires_at = expires;
          else body.clear_expiry = true;
          await client.put('/admin/api/keys/' + editingId, body);
        } else {
          await client.post('/admin/api/keys', {
            name: form.name,
            user_id: Number(form.user_id) || 0,
            group_id: Number(form.group_id) || 0,
            quota_tokens: Number(form.quota) || 0,
            expires_at: expires,
          });
        }
      } else {
        await client.post('/api/keys', { name: form.name, quota_tokens: Number(form.quota) || 0, expires_at: expires });
      }
      setModal(null);
      toast.push('已保存');
      await reload();
    } catch (e) {
      toast.push(e.message, 'err');
    }
    setSaving(false);
  };
  const toggle = async (k) => {
    try {
      await client.put('/admin/api/keys/' + k.id, { status: k.status === 'active' ? 'disabled' : 'active' });
      await reload();
    } catch (e) {
      toast.push(e.message, 'err');
    }
  };
  const reset = async (k) => {
    if (!confirm('重置 Key？旧 Key 立即失效')) return;
    try {
      await client.post('/admin/api/keys/' + k.id + '/reset');
      toast.push('已重置');
      await reload();
    } catch (e) {
      toast.push(e.message, 'err');
    }
  };
  const remove = async (k) => {
    if (!confirm('删除 API Key ' + k.name + '？')) return;
    try {
      await client.del((isAdmin ? '/admin/api/keys/' : '/api/keys/') + k.id);
      await reload();
    } catch (e) {
      toast.push(e.message, 'err');
    }
  };
  const quotaPercent = (k) => (k.quota_tokens ? Math.min(100, Math.round((k.used_tokens / k.quota_tokens) * 100)) : 0);

  return (
    <div className="card">
      <div className="card-h">
        <h2>{isAdmin ? 'API Key 管理' : '我的 API Key'}</h2>
        <div className="right">
          <button className="btn primary sm" onClick={openNew}>
            新建 Key
          </button>
        </div>
      </div>
      <div className="table-wrap">
        <table>
          <thead>
            <tr>
              <th>ID</th>
              <th>名称</th>
              <th>Key</th>
              {isAdmin && <th>用户</th>}
              <th>分组</th>
              <th>状态</th>
              <th>用量 / 配额</th>
              <th>过期</th>
              <th>操作</th>
            </tr>
          </thead>
          <tbody>
            {keys.map((k) => (
              <tr key={k.id}>
                <td>{k.id}</td>
                <td>{k.name}</td>
                <td>
                  <div className="code cell-ellipsis" title={k.key}>{k.key}</div>
                  <span className="link" onClick={() => copyText(k.key, () => toast.push('已复制'))}>
                    复制 Key
                  </span>
                </td>
                {isAdmin && <td>{k.username}</td>}
                <td>
                  <Tag tone="info">{k.group_name}</Tag>
                </td>
                <td>
                  <StatusTag value={k.status} />
                </td>
                <td>
                  <Progress percent={quotaPercent(k)} />
                  <span className="muted">
                    {k.used_tokens} / {k.quota_tokens > 0 ? k.quota_tokens : '∞'}
                  </span>
                </td>
                <td className="muted nowrap">{k.expires_at ? fmtTime(k.expires_at) : '永不过期'}</td>
                <td>
                  <div className="row-actions nowrap">
                    {isAdmin && (
                      <>
                        <button className="btn sm" onClick={() => openEdit(k)}>
                          编辑
                        </button>
                        <button className="btn sm" onClick={() => reset(k)}>
                          重置
                        </button>
                        <button className="btn sm" onClick={() => toggle(k)}>
                          {k.status === 'active' ? '禁用' : '启用'}
                        </button>
                      </>
                    )}
                    <button className="btn sm danger" onClick={() => remove(k)}>
                      删除
                    </button>
                  </div>
                </td>
              </tr>
            ))}
            {!keys.length && <Empty colSpan={isAdmin ? 9 : 8}>{loading ? '加载中...' : '暂无 API Key'}</Empty>}
          </tbody>
        </table>
      </div>
      {modal === 'key' && (
        <Modal title={editingId ? '编辑 API Key' : '新建 API Key'} onClose={() => setModal(null)} onSave={save} saving={saving}>
          <div className="form-grid">
            <Field label="名称">
              <input value={form.name} onChange={set('name')} />
            </Field>
            {isAdmin && !editingId && (
              <Field label="归属用户">
                <select value={form.user_id} onChange={set('user_id')}>
                  {users.map((u) => (
                    <option key={u.id} value={u.id}>
                      {u.username}
                    </option>
                  ))}
                </select>
              </Field>
            )}
            {isAdmin && (
              <Field label="分组">
                <select value={form.group_id} onChange={set('group_id')}>
                  {groups.map((g) => (
                    <option key={g.id} value={g.id}>
                      {g.name} [{g.platform}]
                    </option>
                  ))}
                </select>
              </Field>
            )}
            {isAdmin && editingId && (
              <Field label="状态">
                <select value={form.status} onChange={set('status')}>
                  <option value="active">active</option>
                  <option value="disabled">disabled</option>
                </select>
              </Field>
            )}
            <Field label="配额 tokens" hint="(0=不限)">
              <input type="number" min="0" value={form.quota} onChange={set('quota')} />
            </Field>
            <Field label="过期时间" hint="(可选，留空=永不过期)">
              <input type="datetime-local" value={form.expires_at} onChange={set('expires_at')} />
            </Field>
          </div>
        </Modal>
      )}
    </div>
  );
}
