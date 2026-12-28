import { createContext, useCallback, useContext, useEffect, useRef, useState } from 'react';

const ToastCtx = createContext({ push: () => {} });

export function ToastProvider({ children }) {
  const [toasts, setToasts] = useState([]);
  const seq = useRef(0);
  const push = useCallback((text, type = 'ok') => {
    const id = ++seq.current;
    setToasts((list) => [...list, { id, text, type }]);
    setTimeout(() => setToasts((list) => list.filter((t) => t.id !== id)), 3400);
  }, []);
  return (
    <ToastCtx.Provider value={{ push }}>
      {children}
      <div className="toast">
        {toasts.map((t) => (
          <div key={t.id} className={'item ' + t.type}>
            {t.text}
          </div>
        ))}
      </div>
    </ToastCtx.Provider>
  );
}

export function useToast() {
  return useContext(ToastCtx);
}

export function useLoader(loader, deps = []) {
  const toast = useToast();
  const [data, setData] = useState(null);
  const [loading, setLoading] = useState(true);
  const loaderRef = useRef(loader);
  loaderRef.current = loader;
  const run = useCallback(async () => {
    setLoading(true);
    try {
      const v = await loaderRef.current();
      setData(v);
      return v;
    } catch (e) {
      toast.push(e.message || '加载失败', 'err');
      return null;
    } finally {
      setLoading(false);
    }
  }, [toast]);
  useEffect(() => {
    run();
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, deps);
  return { data, setData, loading, reload: run };
}

export function Tag({ children, tone }) {
  const cls = 'tag' + (tone ? ' ' + tone : '');
  return <span className={cls}>{children}</span>;
}

export function StatusTag({ value }) {
  const map = {
    active: 'ok',
    disabled: 'err',
    unused: 'ok',
    used: 'info',
    paid: 'ok',
    pending: 'warn',
    cancelled: 'err',
    refunded: 'warn',
  };
  return <Tag tone={map[value] || ''}>{value}</Tag>;
}

export function Empty({ colSpan, children }) {
  return (
    <tr>
      <td colSpan={colSpan} className="empty">
        {children}
      </td>
    </tr>
  );
}

export function Modal({ title, children, onClose, onSave, saving, saveLabel = '保存' }) {
  return (
    <div className="modal-mask" onMouseDown={(e) => e.target === e.currentTarget && onClose()}>
      <div className="modal">
        <div className="modal-h">
          {title}
          <button className="btn sm ghost" onClick={onClose}>
            ✕
          </button>
        </div>
        <div className="modal-b">
          {children}
          <div className="form-actions">
            <button className="btn" onClick={onClose}>
              取消
            </button>
            {onSave && (
              <button className="btn primary" disabled={saving} onClick={onSave}>
                {saving ? '保存中...' : saveLabel}
              </button>
            )}
          </div>
        </div>
      </div>
    </div>
  );
}

export function Field({ label, hint, wide, children }) {
  return (
    <div className={'field' + (wide ? ' wide' : '')}>
      <label>
        {label}
        {hint ? <span className="muted"> {hint}</span> : null}
      </label>
      {children}
    </div>
  );
}

export function Progress({ percent }) {
  return (
    <div className="progress">
      <i style={{ width: Math.min(100, Math.max(0, percent)) + '%' }} />
    </div>
  );
}
