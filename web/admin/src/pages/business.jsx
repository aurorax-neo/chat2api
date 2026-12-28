import { useState } from 'react';
import { Empty, Field, Modal, Progress, StatusTag, Tag, useLoader, useToast } from '../ui.jsx';
import { copyText, fmtMoney, fmtNumber, fmtTime, fmtUnix, toISO, toLocalInput } from '../util.js';

export function PlansPage({ client, me, onNavigate }) {
  const toast = useToast();
  const isAdmin = me.role === 'admin';
  const { data, loading, reload } = useLoader(async () => {
    const url = isAdmin ? '/admin/api/plans' : '/api/plans';
    return (await client.get(url)).data || [];
  }, [isAdmin]);
  const plans = data || [];
  const [modal, setModal] = useState(null);
  const [editingId, setEditingId] = useState(null);
  const [saving, setSaving] = useState(false);
  const emptyForm = { name: '', price_cents: 0, token_quota: 0, duration_days: 30, status: 'active', description: '' };
  const [form, setForm] = useState(emptyForm);
  const set = (k) => (e) => setForm((f) => ({ ...f, [k]: e.target.value }));

  const openNew = () => {
    setEditingId(null);
    setForm(emptyForm);
    setModal('plan');
  };
  const openEdit = (p) => {
    setEditingId(p.id);
    setForm({
      name: p.name,
      price_cents: p.price_cents,
      token_quota: p.token_quota,
      duration_days: p.duration_days,
      status: p.status,
      description: p.description || '',
    });
    setModal('plan');
  };
  const save = async () => {
    setSaving(true);
    try {
      const body = {
        name: form.name,
        price_cents: Number(form.price_cents) || 0,
        token_quota: Number(form.token_quota) || 0,
        duration_days: Number(form.duration_days) || 30,
        status: form.status,
        description: form.description,
      };
      if (editingId) await client.put('/admin/api/plans/' + editingId, body);
      else await client.post('/admin/api/plans', body);
      setModal(null);
      toast.push('已保存');
      await reload();
    } catch (e) {
      toast.push(e.message, 'err');
    }
    setSaving(false);
  };
  const remove = async (p) => {
    if (!confirm('删除套餐 ' + p.name + '？')) return;
    try {
      await client.del('/admin/api/plans/' + p.id);
      await reload();
    } catch (e) {
      toast.push(e.message, 'err');
    }
  };
  const buy = async (p) => {
    try {
      const o = await client.post('/api/orders', { plan_id: p.id });
      toast.push('下单成功：' + o.order_no);
      onNavigate && onNavigate('orders');
    } catch (e) {
      toast.push(e.message, 'err');
    }
  };

  if (!isAdmin) {
    const active = plans.filter((p) => p.status === 'active');
    return (
      <div className="card">
        <div className="card-h">
          <h2>订阅套餐</h2>
        </div>
        <div className="card-b">
          <div className="platform-grid">
            {active.map((p) => (
              <div className="platform-card" key={p.id}>
                <h3>{p.name}</h3>
                <div style={{ fontSize: 22, fontWeight: 700, margin: '6px 0' }}>{fmtMoney(p.price_cents)}</div>
                <div className="muted">{p.description}</div>
                <div style={{ margin: '10px 0', fontSize: 13 }}>
                  Token 额度：<b>{fmtNumber(p.token_quota)}</b> · 有效期 {p.duration_days} 天
                </div>
                <button className="btn primary" onClick={() => buy(p)}>
                  立即购买
                </button>
              </div>
            ))}
            {!active.length && <div className="empty">{loading ? '加载中...' : '暂无可购买套餐'}</div>}
          </div>
        </div>
      </div>
    );
  }

  return (
    <div className="card">
      <div className="card-h">
        <h2>套餐管理</h2>
        <div className="right">
          <button className="btn primary sm" onClick={openNew}>
            新建套餐
          </button>
        </div>
      </div>
      <div className="table-wrap">
        <table>
          <thead>
            <tr>
              <th>ID</th>
              <th>套餐</th>
              <th>价格</th>
              <th>Token 额度</th>
              <th>有效天数</th>
              <th>状态</th>
              <th>说明</th>
              <th>操作</th>
            </tr>
          </thead>
          <tbody>
            {plans.map((p) => (
              <tr key={p.id}>
                <td>{p.id}</td>
                <td>{p.name}</td>
                <td>{fmtMoney(p.price_cents)}</td>
                <td>{fmtNumber(p.token_quota)}</td>
                <td>{p.duration_days}</td>
                <td>
                  <StatusTag value={p.status} />
                </td>
                <td className="muted">{p.description}</td>
                <td>
                  <div className="row-actions">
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
            {!plans.length && <Empty colSpan={8}>{loading ? '加载中...' : '暂无套餐'}</Empty>}
          </tbody>
        </table>
      </div>
      {modal === 'plan' && (
        <Modal title={editingId ? '编辑套餐' : '新建套餐'} onClose={() => setModal(null)} onSave={save} saving={saving}>
          <div className="form-grid">
            <Field label="套餐名">
              <input value={form.name} onChange={set('name')} />
            </Field>
            <Field label="价格 (分)">
              <input type="number" min="0" value={form.price_cents} onChange={set('price_cents')} />
            </Field>
            <Field label="Token 额度">
              <input type="number" min="0" value={form.token_quota} onChange={set('token_quota')} />
            </Field>
            <Field label="有效天数">
              <input type="number" min="1" value={form.duration_days} onChange={set('duration_days')} />
            </Field>
            <Field label="状态">
              <select value={form.status} onChange={set('status')}>
                <option value="active">active</option>
                <option value="disabled">disabled</option>
              </select>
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

export function OrdersPage({ client, me }) {
  const toast = useToast();
  const isAdmin = me.role === 'admin';
  const { data, loading, reload } = useLoader(async () => {
    const [orders, plans] = await Promise.all([
      client.get(isAdmin ? '/admin/api/orders' : '/api/orders'),
      client.get(isAdmin ? '/admin/api/plans' : '/api/plans'),
    ]);
    return { orders: orders.data || [], plans: plans.data || [] };
  }, [isAdmin]);
  const orders = (data && data.orders) || [];
  const plans = (data && data.plans) || [];
  const planName = (id) => {
    const p = plans.find((x) => x.id === id);
    return p ? p.name : id || '-';
  };
  const pay = async (o) => {
    const msg = isAdmin ? '标记订单已支付？' : '确认模拟支付并激活套餐？';
    if (!confirm(msg)) return;
    try {
      await client.post((isAdmin ? '/admin/api/orders/' : '/api/orders/') + o.id + '/pay');
      toast.push('支付成功，套餐已激活');
      await reload();
    } catch (e) {
      toast.push(e.message, 'err');
    }
  };
  const cancel = async (o) => {
    try {
      await client.put('/admin/api/orders/' + o.id, { status: 'cancelled' });
      await reload();
    } catch (e) {
      toast.push(e.message, 'err');
    }
  };

  return (
    <div className="card">
      <div className="card-h">
        <h2>{isAdmin ? '订单管理' : '我的订单'}</h2>
      </div>
      <div className="table-wrap">
        <table>
          <thead>
            <tr>
              <th>ID</th>
              <th>订单号</th>
              {isAdmin && <th>用户</th>}
              <th>套餐</th>
              <th>金额</th>
              <th>状态</th>
              <th>支付方式</th>
              <th>创建时间</th>
              <th>操作</th>
            </tr>
          </thead>
          <tbody>
            {orders.map((o) => (
              <tr key={o.id}>
                <td>{o.id}</td>
                <td>
                  <span className="code">{o.order_no}</span>
                </td>
                {isAdmin && <td>{o.user_id}</td>}
                <td>{planName(o.plan_id)}</td>
                <td>{fmtMoney(o.amount_cents)}</td>
                <td>
                  <StatusTag value={o.status} />
                </td>
                <td>{o.payment_method}</td>
                <td className="muted">{fmtTime(o.created_at)}</td>
                <td>
                  <div className="row-actions">
                    {o.status === 'pending' && (
                      <button className="btn sm primary" onClick={() => pay(o)}>
                        {isAdmin ? '标记已支付' : '去支付(模拟)'}
                      </button>
                    )}
                    {isAdmin && o.status === 'pending' && (
                      <button className="btn sm" onClick={() => cancel(o)}>
                        取消
                      </button>
                    )}
                  </div>
                </td>
              </tr>
            ))}
            {!orders.length && <Empty colSpan={isAdmin ? 9 : 8}>{loading ? '加载中...' : '暂无订单'}</Empty>}
          </tbody>
        </table>
      </div>
    </div>
  );
}

export function SubscriptionsPage({ client }) {
  const { data, loading } = useLoader(async () => {
    const [subs, plans, users] = await Promise.all([
      client.get('/admin/api/subscriptions'),
      client.get('/admin/api/plans'),
      client.get('/admin/api/users'),
    ]);
    return { subs: subs.data || [], plans: plans.data || [], users: users.data || [] };
  }, []);
  const subs = (data && data.subs) || [];
  const plans = (data && data.plans) || [];
  const users = (data && data.users) || [];
  const planName = (id) => {
    const p = plans.find((x) => x.id === id);
    return p ? p.name : id || '-';
  };
  const userName = (id) => {
    const u = users.find((x) => x.id === id);
    return u ? u.username : id || '-';
  };

  return (
    <div className="card">
      <div className="card-h">
        <h2>订阅管理</h2>
        <div className="right">
          <span className="muted">共 {subs.length} 条</span>
        </div>
      </div>
      <div className="table-wrap">
        <table>
          <thead>
            <tr>
              <th>ID</th>
              <th>用户</th>
              <th>套餐</th>
              <th>总额度</th>
              <th>已用</th>
              <th>剩余</th>
              <th>开始</th>
              <th>到期</th>
              <th>状态</th>
            </tr>
          </thead>
          <tbody>
            {subs.map((s) => (
              <tr key={s.id}>
                <td>{s.id}</td>
                <td>{userName(s.user_id)}</td>
                <td>{planName(s.plan_id)}</td>
                <td>{fmtNumber(s.token_quota)}</td>
                <td>{fmtNumber(s.used_tokens)}</td>
                <td>{fmtNumber(Math.max(0, s.token_quota - s.used_tokens))}</td>
                <td className="muted">{fmtUnix(s.start_at)}</td>
                <td className="muted">{fmtUnix(s.end_at)}</td>
                <td>
                  <StatusTag value={s.status} />
                </td>
              </tr>
            ))}
            {!subs.length && <Empty colSpan={9}>{loading ? '加载中...' : '暂无订阅'}</Empty>}
          </tbody>
        </table>
      </div>
    </div>
  );
}

export function RedeemPage({ client, me }) {
  const toast = useToast();
  const isAdmin = me.role === 'admin';
  const [code, setCode] = useState('');
  const { data, loading, reload } = useLoader(async () => {
    if (!isAdmin) return [];
    const [codes, plans] = await Promise.all([client.get('/admin/api/redeem-codes'), client.get('/admin/api/plans')]);
    return { codes: codes.data || [], plans: plans.data || [] };
  }, [isAdmin]);
  const codes = isAdmin ? (data && data.codes) || [] : [];
  const plans = isAdmin ? (data && data.plans) || [] : [];
  const [form, setForm] = useState({ plan_id: 0, tokens: 0, days: 0, count: 1, batch: '' });
  const set = (k) => (e) => setForm((f) => ({ ...f, [k]: e.target.value }));

  const redeem = async () => {
    if (!code.trim()) return;
    try {
      const r = await client.post('/api/redeem', { code: code.trim() });
      toast.push('兑换成功，额度 +' + r.subscription.token_quota);
      setCode('');
    } catch (e) {
      toast.push(e.message, 'err');
    }
  };
  const create = async () => {
    try {
      const r = await client.post('/admin/api/redeem-codes', {
        plan_id: Number(form.plan_id) || 0,
        tokens: Number(form.tokens) || 0,
        days: Number(form.days) || 0,
        count: Number(form.count) || 1,
        batch: form.batch,
      });
      toast.push('已生成 ' + (r.data || []).length + ' 个兑换码');
      await reload();
    } catch (e) {
      toast.push(e.message, 'err');
    }
  };
  const disable = async (c) => {
    try {
      await client.put('/admin/api/redeem-codes/' + c.id, { status: 'disabled' });
      await reload();
    } catch (e) {
      toast.push(e.message, 'err');
    }
  };
  const remove = async (c) => {
    if (!confirm('删除兑换码？')) return;
    try {
      await client.del('/admin/api/redeem-codes/' + c.id);
      await reload();
    } catch (e) {
      toast.push(e.message, 'err');
    }
  };
  const planName = (id) => {
    const p = plans.find((x) => x.id === id);
    return p ? p.name : id || '-';
  };

  if (!isAdmin) {
    return (
      <div className="card">
        <div className="card-h">
          <h2>兑换码</h2>
        </div>
        <div className="card-b">
          <div className="form-grid">
            <Field label="输入兑换码" wide>
              <input value={code} placeholder="RC-..." onChange={(e) => setCode(e.target.value)} onKeyUp={(e) => e.key === 'Enter' && redeem()} />
            </Field>
          </div>
          <div className="form-actions">
            <button className="btn primary" onClick={redeem}>
              立即兑换
            </button>
          </div>
        </div>
      </div>
    );
  }

  return (
    <>
      <div className="card">
        <div className="card-h">
          <h2>生成兑换码</h2>
        </div>
        <div className="card-b">
          <div className="form-grid">
            <Field label="绑定套餐">
              <select value={form.plan_id} onChange={set('plan_id')}>
                <option value={0}>不绑定（按 tokens/days）</option>
                {plans.map((p) => (
                  <option key={p.id} value={p.id}>
                    {p.name}
                  </option>
                ))}
              </select>
            </Field>
            <Field label="Tokens" hint="(可选)">
              <input type="number" min="0" value={form.tokens} onChange={set('tokens')} />
            </Field>
            <Field label="有效天数" hint="(可选)">
              <input type="number" min="0" value={form.days} onChange={set('days')} />
            </Field>
            <Field label="数量" hint="(≤200)">
              <input type="number" min="1" max="200" value={form.count} onChange={set('count')} />
            </Field>
            <Field label="批次名">
              <input value={form.batch} placeholder="batch-1" onChange={set('batch')} />
            </Field>
          </div>
          <div className="form-actions">
            <button className="btn primary" onClick={create}>
              批量生成
            </button>
          </div>
        </div>
      </div>
      <div className="card">
        <div className="card-h">
          <h2>兑换码列表</h2>
          <div className="right">
            <span className="muted">共 {codes.length} 个</span>
          </div>
        </div>
        <div className="table-wrap">
          <table>
            <thead>
              <tr>
                <th>ID</th>
                <th>兑换码</th>
                <th>套餐</th>
                <th>Tokens</th>
                <th>天数</th>
                <th>批次</th>
                <th>状态</th>
                <th>使用用户</th>
                <th>操作</th>
              </tr>
            </thead>
            <tbody>
              {codes.map((c) => (
                <tr key={c.id}>
                  <td>{c.id}</td>
                  <td>
                    <span className="code">{c.code}</span>{' '}
                    <span className="link" onClick={() => copyText(c.code, () => toast.push('已复制'))}>
                      复制
                    </span>
                  </td>
                  <td>{planName(c.plan_id)}</td>
                  <td>{c.tokens}</td>
                  <td>{c.days}</td>
                  <td>{c.batch || '-'}</td>
                  <td>
                    <StatusTag value={c.status} />
                  </td>
                  <td>{c.used_by_user_id || '-'}</td>
                  <td>
                    <div className="row-actions">
                      {c.status === 'unused' && (
                        <button className="btn sm" onClick={() => disable(c)}>
                          禁用
                        </button>
                      )}
                      <button className="btn sm danger" onClick={() => remove(c)}>
                        删除
                      </button>
                    </div>
                  </td>
                </tr>
              ))}
              {!codes.length && <Empty colSpan={9}>{loading ? '加载中...' : '暂无兑换码'}</Empty>}
            </tbody>
          </table>
        </div>
      </div>
    </>
  );
}

export function MonitorsPage({ client, platforms }) {
  const toast = useToast();
  const { data, loading, reload } = useLoader(async () => {
    const [monitors, groups] = await Promise.all([client.get('/admin/api/monitors'), client.get('/admin/api/groups')]);
    return { monitors: monitors.data || [], groups: groups.data || [] };
  }, []);
  const monitors = (data && data.monitors) || [];
  const groups = (data && data.groups) || [];
  const [modal, setModal] = useState(null);
  const [editingId, setEditingId] = useState(null);
  const [saving, setSaving] = useState(false);
  const emptyForm = { name: '', platform: 'chatgpt', group_id: 0, interval_sec: 300, status: 'active' };
  const [form, setForm] = useState(emptyForm);
  const set = (k) => (e) => setForm((f) => ({ ...f, [k]: e.target.value }));
  const groupName = (id) => {
    const g = groups.find((x) => x.id === id);
    return g ? g.name : id || '-';
  };

  const openNew = () => {
    setEditingId(null);
    setForm(emptyForm);
    setModal('monitor');
  };
  const openEdit = (m) => {
    setEditingId(m.id);
    setForm({ name: m.name, platform: m.platform, group_id: m.group_id || 0, interval_sec: m.interval_sec, status: m.status });
    setModal('monitor');
  };
  const save = async () => {
    setSaving(true);
    try {
      const body = {
        name: form.name,
        platform: form.platform,
        group_id: Number(form.group_id) || 0,
        interval_sec: Number(form.interval_sec) || 300,
        status: form.status,
      };
      if (editingId) await client.put('/admin/api/monitors/' + editingId, body);
      else await client.post('/admin/api/monitors', body);
      setModal(null);
      toast.push('已保存');
      await reload();
    } catch (e) {
      toast.push(e.message, 'err');
    }
    setSaving(false);
  };
  const check = async (m) => {
    toast.push('检查中...');
    try {
      const r = await client.post('/admin/api/monitors/' + m.id + '/check');
      toast.push(r.last_ok ? '监控正常 · ' + r.last_latency_ms + ' ms' : '监控异常: ' + (r.last_error || '未知错误'), r.last_ok ? 'ok' : 'err');
      await reload();
    } catch (e) {
      toast.push(e.message, 'err');
    }
  };
  const toggle = async (m) => {
    try {
      await client.put('/admin/api/monitors/' + m.id, { status: m.status === 'active' ? 'disabled' : 'active' });
      await reload();
    } catch (e) {
      toast.push(e.message, 'err');
    }
  };
  const remove = async (m) => {
    if (!confirm('删除监控 ' + m.name + '？')) return;
    try {
      await client.del('/admin/api/monitors/' + m.id);
      await reload();
    } catch (e) {
      toast.push(e.message, 'err');
    }
  };

  return (
    <div className="card">
      <div className="card-h">
        <h2>渠道监控</h2>
        <div className="right">
          <button className="btn primary sm" onClick={openNew}>
            新建监控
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
              <th>间隔</th>
              <th>状态</th>
              <th>最近检查</th>
              <th>结果</th>
              <th>操作</th>
            </tr>
          </thead>
          <tbody>
            {monitors.map((m) => (
              <tr key={m.id}>
                <td>{m.id}</td>
                <td>{m.name}</td>
                <td>
                  <Tag tone="info">{m.platform}</Tag>
                </td>
                <td>{groupName(m.group_id)}</td>
                <td>{m.interval_sec}s</td>
                <td>
                  <StatusTag value={m.status} />
                </td>
                <td className="muted">{m.last_checked_at ? fmtUnix(m.last_checked_at) : '-'}</td>
                <td>
                  {m.last_checked_at ? (
                    <>
                      <Tag tone={m.last_ok ? 'ok' : 'err'}>{m.last_ok ? '正常' : '异常'}</Tag>{' '}
                      <span className="muted">
                        {m.last_latency_ms} ms {m.last_error}
                      </span>
                    </>
                  ) : (
                    <span className="muted">未检查</span>
                  )}
                </td>
                <td>
                  <div className="row-actions">
                    <button className="btn sm" onClick={() => check(m)}>
                      立即检查
                    </button>
                    <button className="btn sm" onClick={() => openEdit(m)}>
                      编辑
                    </button>
                    <button className="btn sm" onClick={() => toggle(m)}>
                      {m.status === 'active' ? '暂停' : '启用'}
                    </button>
                    <button className="btn sm danger" onClick={() => remove(m)}>
                      删除
                    </button>
                  </div>
                </td>
              </tr>
            ))}
            {!monitors.length && <Empty colSpan={9}>{loading ? '加载中...' : '暂无监控'}</Empty>}
          </tbody>
        </table>
      </div>
      {modal === 'monitor' && (
        <Modal title={editingId ? '编辑监控' : '新建监控'} onClose={() => setModal(null)} onSave={save} saving={saving}>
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
            <Field label="分组" hint="(0=不限)">
              <select value={form.group_id} onChange={set('group_id')}>
                <option value={0}>不限</option>
                {groups.map((g) => (
                  <option key={g.id} value={g.id}>
                    {g.name}
                  </option>
                ))}
              </select>
            </Field>
            <Field label="检查间隔 (秒)">
              <input type="number" min="10" value={form.interval_sec} onChange={set('interval_sec')} />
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

export function ModerationPage({ client }) {
  const toast = useToast();
  const { data, loading, reload } = useLoader(async () => (await client.get('/admin/api/moderation')).data || [], []);
  const rules = data || [];
  const [modal, setModal] = useState(null);
  const [editingId, setEditingId] = useState(null);
  const [saving, setSaving] = useState(false);
  const emptyForm = { name: '', pattern: '', is_regex: 'false', action: 'block', scope: 'request', enabled: 'true' };
  const [form, setForm] = useState(emptyForm);
  const set = (k) => (e) => setForm((f) => ({ ...f, [k]: e.target.value }));

  const openNew = () => {
    setEditingId(null);
    setForm(emptyForm);
    setModal('moderation');
  };
  const openEdit = (r) => {
    setEditingId(r.id);
    setForm({
      name: r.name,
      pattern: r.pattern,
      is_regex: String(!!r.is_regex),
      action: r.action,
      scope: r.scope,
      enabled: String(!!r.enabled),
    });
    setModal('moderation');
  };
  const save = async () => {
    setSaving(true);
    try {
      const body = {
        name: form.name,
        pattern: form.pattern,
        is_regex: form.is_regex === 'true',
        action: form.action,
        scope: form.scope,
        enabled: form.enabled === 'true',
      };
      if (editingId) await client.put('/admin/api/moderation/' + editingId, body);
      else await client.post('/admin/api/moderation', body);
      setModal(null);
      toast.push('已保存');
      await reload();
    } catch (e) {
      toast.push(e.message, 'err');
    }
    setSaving(false);
  };
  const toggle = async (r) => {
    try {
      await client.put('/admin/api/moderation/' + r.id, { enabled: !r.enabled });
      await reload();
    } catch (e) {
      toast.push(e.message, 'err');
    }
  };
  const remove = async (r) => {
    if (!confirm('删除规则 ' + r.name + '？')) return;
    try {
      await client.del('/admin/api/moderation/' + r.id);
      await reload();
    } catch (e) {
      toast.push(e.message, 'err');
    }
  };

  return (
    <div className="card">
      <div className="card-h">
        <h2>内容审核规则</h2>
        <div className="right">
          <button className="btn primary sm" onClick={openNew}>
            新建规则
          </button>
        </div>
      </div>
      <div className="table-wrap">
        <table>
          <thead>
            <tr>
              <th>ID</th>
              <th>名称</th>
              <th>匹配内容</th>
              <th>正则</th>
              <th>动作</th>
              <th>范围</th>
              <th>启用</th>
              <th>操作</th>
            </tr>
          </thead>
          <tbody>
            {rules.map((r) => (
              <tr key={r.id}>
                <td>{r.id}</td>
                <td>{r.name}</td>
                <td>
                  <span className="code">{r.pattern}</span>
                </td>
                <td>{r.is_regex ? '是' : '否'}</td>
                <td>
                  <Tag tone={r.action === 'block' ? 'err' : r.action === 'mask' ? 'warn' : 'info'}>{r.action}</Tag>
                </td>
                <td>{r.scope}</td>
                <td>
                  <Tag tone={r.enabled ? 'ok' : 'err'}>{r.enabled ? '启用' : '停用'}</Tag>
                </td>
                <td>
                  <div className="row-actions">
                    <button className="btn sm" onClick={() => openEdit(r)}>
                      编辑
                    </button>
                    <button className="btn sm" onClick={() => toggle(r)}>
                      {r.enabled ? '停用' : '启用'}
                    </button>
                    <button className="btn sm danger" onClick={() => remove(r)}>
                      删除
                    </button>
                  </div>
                </td>
              </tr>
            ))}
            {!rules.length && <Empty colSpan={8}>{loading ? '加载中...' : '暂无规则'}</Empty>}
          </tbody>
        </table>
      </div>
      {modal === 'moderation' && (
        <Modal title={editingId ? '编辑审核规则' : '新建审核规则'} onClose={() => setModal(null)} onSave={save} saving={saving}>
          <div className="form-grid">
            <Field label="规则名称">
              <input value={form.name} onChange={set('name')} />
            </Field>
            <Field label="动作">
              <select value={form.action} onChange={set('action')}>
                <option value="block">block 拒绝</option>
                <option value="mask">mask 替换 ***</option>
                <option value="flag">flag 仅标记</option>
              </select>
            </Field>
            <Field label="匹配内容 / 正则" wide>
              <input value={form.pattern} onChange={set('pattern')} />
            </Field>
            <Field label="使用正则">
              <select value={form.is_regex} onChange={set('is_regex')}>
                <option value="false">普通文本</option>
                <option value="true">正则 (RE2)</option>
              </select>
            </Field>
            <Field label="范围">
              <select value={form.scope} onChange={set('scope')}>
                <option value="request">request</option>
                <option value="response">response</option>
                <option value="both">both</option>
              </select>
            </Field>
            <Field label="启用">
              <select value={form.enabled} onChange={set('enabled')}>
                <option value="true">启用</option>
                <option value="false">停用</option>
              </select>
            </Field>
          </div>
        </Modal>
      )}
    </div>
  );
}

export function UsagePage({ client, me }) {
  const isAdmin = me.role === 'admin';
  const { data, loading, reload } = useLoader(async () => {
    const url = isAdmin ? '/admin/api/usage?limit=200' : '/api/usage';
    return (await client.get(url)).data || [];
  }, [isAdmin]);
  const usage = data || [];

  return (
    <div className="card">
      <div className="card-h">
        <h2>用量日志</h2>
        <div className="right">
          <button className="btn sm" onClick={reload}>
            刷新
          </button>
        </div>
      </div>
      <div className="table-wrap">
        <table>
          <thead>
            <tr>
              <th>时间</th>
              {isAdmin && <th>用户</th>}
              <th>Key ID</th>
              <th>模型</th>
              <th>路径</th>
              <th>Prompt</th>
              <th>Completion</th>
              <th>Total</th>
            </tr>
          </thead>
          <tbody>
            {usage.map((u) => (
              <tr key={u.id}>
                <td className="muted">{fmtUnix(u.time)}</td>
                {isAdmin && <td>{u.user_id}</td>}
                <td>{u.api_key_id}</td>
                <td>{u.model || '-'}</td>
                <td>
                  <span className="code">{u.path}</span>
                </td>
                <td>{u.prompt_tokens}</td>
                <td>{u.completion_tokens}</td>
                <td>
                  <b>{u.total_tokens}</b>
                </td>
              </tr>
            ))}
            {!usage.length && <Empty colSpan={isAdmin ? 8 : 7}>{loading ? '加载中...' : '暂无用量'}</Empty>}
          </tbody>
        </table>
      </div>
    </div>
  );
}

export function AuditsPage({ client }) {
  const { data, loading } = useLoader(async () => (await client.get('/admin/api/audits')).data || [], []);
  const audits = data || [];
  return (
    <div className="card">
      <div className="card-h">
        <h2>审计日志</h2>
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
            {audits.map((a) => (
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
  );
}

export function PlatformsPage({ platforms }) {
  return (
    <div className="card">
      <div className="card-h">
        <h2>平台适配</h2>
        <span className="sub">所有平台统一以标准 Responses API 接入</span>
      </div>
      <div className="card-b">
        <div className="platform-grid">
          {(platforms || []).map((p) => (
            <div className="platform-card" key={p.kind}>
              <h3>
                {p.display_name}{' '}
                <Tag tone={p.enabled ? 'ok' : 'warn'}>{p.enabled ? '已启用' : '未启用'}</Tag>
              </h3>
              <div className="muted" style={{ marginBottom: 6 }}>
                <span className="code">{p.kind}</span>
              </div>
              <p className="muted" style={{ margin: 0 }}>
                {p.description}
              </p>
            </div>
          ))}
        </div>
      </div>
    </div>
  );
}

export function ProfilePage({ client, me, onMeUpdate }) {
  const toast = useToast();
  const [form, setForm] = useState({ old_password: '', new_password: '' });
  const set = (k) => (e) => setForm((f) => ({ ...f, [k]: e.target.value }));
  const change = async () => {
    if (!form.old_password || !form.new_password) return toast.push('请填写旧密码和新密码', 'err');
    try {
      await client.post('/api/auth/password', form);
      setForm({ old_password: '', new_password: '' });
      toast.push('密码已更新');
    } catch (e) {
      toast.push(e.message, 'err');
    }
  };
  return (
    <>
      <div className="card" style={{ maxWidth: 520 }}>
        <div className="card-h">
          <h2>账号信息</h2>
        </div>
        <div className="card-b">
          <div className="kv">
            <span className="k">用户名</span>
            <span>{me.username}</span>
            <span className="k">角色</span>
            <span>{me.role}</span>
            <span className="k">邮箱</span>
            <span>{me.email || '-'}</span>
            <span className="k">状态</span>
            <span>{me.status}</span>
            <span className="k">余额 Token</span>
            <span>{me.balance_tokens ?? 0}</span>
            <span className="k">已用 Token</span>
            <span>{me.used_tokens ?? 0}</span>
            <span className="k">创建时间</span>
            <span>{fmtTime(me.created_at)}</span>
          </div>
        </div>
      </div>
      <div className="card" style={{ maxWidth: 520 }}>
        <div className="card-h">
          <h2>修改密码</h2>
        </div>
        <div className="card-b">
          <div className="form-grid">
            <Field label="旧密码" wide>
              <input type="password" value={form.old_password} onChange={set('old_password')} />
            </Field>
            <Field label="新密码" wide>
              <input type="password" value={form.new_password} onChange={set('new_password')} />
            </Field>
          </div>
          <div className="form-actions">
            <button className="btn primary" onClick={change}>
              保存密码
            </button>
          </div>
        </div>
      </div>
    </>
  );
}

export function OverviewPage({ client, me }) {
  const { data, loading } = useLoader(async () => {
    const b = await client.get('/api/billing');
    return b;
  }, []);
  const billing = data;
  const subscriptions = (billing && billing.subscriptions) || [];
  const activeSub =
    subscriptions.find(
      (s) => s.status === 'active' && (s.end_at === 0 || s.end_at * 1000 > Date.now()) && (s.token_quota === 0 || s.used_tokens < s.token_quota)
    ) || null;
  const planName = (id) => {
    const sub = subscriptions.find((x) => x.plan_id === id);
    return sub ? '套餐 #' + id : id || '-';
  };

  return (
    <>
      <div className="stats">
        <div className="stat">
          <div className="k">剩余 Token</div>
          <div className="v">{billing && billing.has_quota ? fmtNumber(billing.remaining_tokens) : '∞'}</div>
          <div className="d">{billing && billing.has_quota ? '受订阅/余额约束' : '未订阅，不受用户级额度限制'}</div>
        </div>
        <div className="stat">
          <div className="k">余额 Token</div>
          <div className="v">{fmtNumber(billing && billing.balance_tokens)}</div>
          <div className="d">兑换码/充值</div>
        </div>
        <div className="stat">
          <div className="k">累计已用</div>
          <div className="v">{fmtNumber(billing && billing.used_tokens)}</div>
          <div className="d">全部请求累计</div>
        </div>
        <div className="stat">
          <div className="k">有效订阅</div>
          <div className="v">{activeSub ? 1 : 0}</div>
          <div className="d">
            {activeSub ? fmtNumber(activeSub.token_quota) + ' token · ' + fmtUnix(activeSub.end_at) + ' 到期' : '暂无'}
          </div>
        </div>
      </div>
      <div className="card">
        <div className="card-h">
          <h2>我的订阅</h2>
        </div>
        <div className="table-wrap">
          <table>
            <thead>
              <tr>
                <th>ID</th>
                <th>套餐</th>
                <th>总额度</th>
                <th>已用</th>
                <th>剩余</th>
                <th>开始</th>
                <th>到期</th>
                <th>状态</th>
              </tr>
            </thead>
            <tbody>
              {subscriptions.map((s) => (
                <tr key={s.id}>
                  <td>{s.id}</td>
                  <td>{planName(s.plan_id)}</td>
                  <td>{fmtNumber(s.token_quota)}</td>
                  <td>{fmtNumber(s.used_tokens)}</td>
                  <td>{fmtNumber(Math.max(0, s.token_quota - s.used_tokens))}</td>
                  <td className="muted">{fmtUnix(s.start_at)}</td>
                  <td className="muted">{fmtUnix(s.end_at)}</td>
                  <td>
                    <StatusTag value={s.status} />
                  </td>
                </tr>
              ))}
              {!subscriptions.length && <Empty colSpan={8}>{loading ? '加载中...' : '暂无订阅，去「套餐」购买或使用兑换码'}</Empty>}
            </tbody>
          </table>
        </div>
      </div>
    </>
  );
}
