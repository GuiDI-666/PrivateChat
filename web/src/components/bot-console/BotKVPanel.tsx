import React, { useEffect, useState } from 'react';
import { Database, Edit3, Plus, RefreshCw, Search, Trash2 } from 'lucide-react';
import { botConsoleService } from '../../services';
import type { BotKVItem, GroupBot } from '../../types';
import { formatTime } from '../../utils';
import { useDialogs } from '../Dialogs';
import { Modal } from '../Modal';

interface BotKVPanelProps {
  groupId: number;
  bot: GroupBot;
  onToast: (msg: string) => void;
}

export const BotKVPanel: React.FC<BotKVPanelProps> = ({ groupId, bot, onToast }) => {
  const dialogs = useDialogs();
  const [items, setItems] = useState<BotKVItem[]>([]);
  const [maxKeys, setMaxKeys] = useState(200);
  const [prefix, setPrefix] = useState('');
  const [loading, setLoading] = useState(false);

  const [editOpen, setEditOpen] = useState(false);
  const [editingKey, setEditingKey] = useState('');
  const [isNewKey, setIsNewKey] = useState(true);
  const [valText, setValText] = useState('{\n  "enabled": true\n}');
  const [saving, setSaving] = useState(false);

  const load = async (q = prefix) => {
    setLoading(true);
    try {
      const res = await botConsoleService.listBotKV(groupId, bot.id, q);
      setItems(res.items || []);
      if (res.max_keys) setMaxKeys(res.max_keys);
    } catch (err: any) {
      onToast(err.message || '读取 KV 列表失败');
    } finally {
      setLoading(false);
    }
  };

  useEffect(() => {
    load('');
    setPrefix('');
  }, [groupId, bot.id]);

  const openCreate = () => {
    setIsNewKey(true);
    setEditingKey('');
    setValText('{\n  "note": "value"\n}');
    setEditOpen(true);
  };

  const openEdit = (it: BotKVItem) => {
    setIsNewKey(false);
    setEditingKey(it.key);
    setValText(JSON.stringify(it.value, null, 2));
    setEditOpen(true);
  };

  const saveKV = async (e: React.FormEvent) => {
    e.preventDefault();
    const k = editingKey.trim();
    if (!k) {
      onToast('请输入合法的 Key');
      return;
    }
    let parsed: unknown;
    try {
      parsed = JSON.parse(valText);
    } catch (err: any) {
      onToast(`JSON 格式有误：${err.message}`);
      return;
    }
    setSaving(true);
    try {
      await botConsoleService.setBotKV(groupId, bot.id, k, parsed);
      onToast(`已保存键 ${k}`);
      setEditOpen(false);
      await load();
    } catch (err: any) {
      onToast(err.message || '保存失败');
    } finally {
      setSaving(false);
    }
  };

  const removeKV = async (key: string) => {
    const ok = await dialogs.confirm({
      title: '删除 KV 键',
      message: `确认删除机器人「${bot.name}」的 KV 键「${key}」？`,
      confirmText: '确认删除',
      danger: true,
    });
    if (!ok) return;
    try {
      await botConsoleService.deleteBotKV(groupId, bot.id, key);
      onToast(`已删除 ${key}`);
      await load();
    } catch (err: any) {
      onToast(err.message);
    }
  };

  return (
    <div className="rounded-2xl border p-4 space-y-3" style={{ background: 'var(--bg-elevated)', borderColor: 'var(--border-subtle)' }}>
      <div className="flex flex-wrap items-center justify-between gap-2">
        <div>
          <h3 className="text-sm font-semibold m-0 flex items-center gap-1.5">
            <Database size={14} style={{ color: 'var(--brand)' }} />
            Bot 持久化 KV 状态存储（{items.length} / {maxKeys}）
          </h3>
          <div className="text-[11px] mt-0.5" style={{ color: 'var(--text-muted)' }}>
            机器人免自建数据库即可存储配置、警告计数、活动报名名单等结构化 JSON（单值上限 16KB）。
          </div>
        </div>
        <div className="flex items-center gap-2">
          <button type="button" className="btn-primary text-xs py-1.5 px-3 inline-flex items-center gap-1" onClick={openCreate}>
            <Plus size={12} />新增键值
          </button>
          <button type="button" className="btn-ghost text-xs py-1.5 px-3 inline-flex items-center gap-1" disabled={loading} onClick={() => load()}>
            <RefreshCw size={12} />刷新
          </button>
        </div>
      </div>

      {/* Prefix Search */}
      <search>
        <form
          className="flex items-center gap-2"
          onSubmit={(e) => {
            e.preventDefault();
            load(prefix);
          }}
        >
          <div className="relative flex-1 max-w-sm">
            <Search size={13} className="absolute left-2.5 top-1/2 -translate-y-1/2 pointer-events-none" style={{ color: 'var(--text-muted)' }} />
            <input
              type="search"
              autoCorrect="off"
              spellCheck={false}
              className="pc-input text-xs py-1.5 pl-8 font-mono"
              placeholder="按前缀筛选，例如 warn: 或 team:"
              value={prefix}
              onChange={(e) => setPrefix(e.target.value)}
            />
          </div>
          <button type="submit" className="btn-ghost text-xs py-1.5 px-3">筛选</button>
        </form>
      </search>

      <div tabIndex={0} role="region" aria-label="Bot KV 键值表" className="overflow-auto max-h-[58vh] rounded-xl border scroller" style={{ borderColor: 'var(--border-subtle)' }}>
        <table className="w-full text-xs border-collapse">
          <thead style={{ position: 'sticky', top: 0, zIndex: 1, background: 'var(--bg-panel)' }}>
            <tr className="text-left border-b" style={{ borderColor: 'var(--border-subtle)', color: 'var(--text-secondary)' }}>
              <th className="py-2 px-3">Key</th>
              <th className="py-2 px-3">JSON Value 预览</th>
              <th className="py-2 px-3">更新时间</th>
              <th className="py-2 px-3 text-right">操作</th>
            </tr>
          </thead>
          <tbody>
            {loading ? (
              <tr>
                <td colSpan={4} className="py-8 text-center" style={{ color: 'var(--text-muted)' }}>正在加载 KV…</td>
              </tr>
            ) : items.length === 0 ? (
              <tr>
                <td colSpan={4} className="py-8 text-center" style={{ color: 'var(--text-muted)' }}>暂无存储的键值对</td>
              </tr>
            ) : (
              items.map((it) => (
                <tr key={it.key} className="border-b" style={{ borderColor: 'var(--border-subtle)' }}>
                  <td className="py-2 px-3 font-mono font-semibold" style={{ color: 'var(--brand)' }}>{it.key}</td>
                  <td className="py-2 px-3 font-mono max-w-[360px] truncate" style={{ color: 'var(--text-secondary)' }} title={JSON.stringify(it.value)}>
                    {JSON.stringify(it.value)}
                  </td>
                  <td className="py-2 px-3" style={{ color: 'var(--text-muted)' }}>{formatTime(it.updated_at)}</td>
                  <td className="py-2 px-3 text-right space-x-1">
                    <button type="button" className="btn-ghost text-[11px] py-1 px-2 inline-flex items-center gap-1" onClick={() => openEdit(it)}>
                      <Edit3 size={11} />编辑
                    </button>
                    <button type="button" className="btn-ghost text-[11px] py-1 px-2 inline-flex items-center gap-1" style={{ color: 'var(--danger)' }} onClick={() => removeKV(it.key)}>
                      <Trash2 size={11} />删除
                    </button>
                  </td>
                </tr>
              ))
            )}
          </tbody>
        </table>
      </div>

      <Modal open={editOpen} onClose={() => setEditOpen(false)} title={isNewKey ? '新增 KV 键值' : `编辑 KV · ${editingKey}`} wide>
        <form onSubmit={saveKV} className="space-y-3 text-xs">
          <div>
            <label htmlFor="kv-key" className="block font-medium mb-1">Key（1–64 位字母、数字或 _ . : / -）</label>
            <input
              id="kv-key"
              className="pc-input text-xs py-1.5 font-mono"
              disabled={!isNewKey}
              autoCorrect="off"
              spellCheck={false}
              required
              placeholder="例如：team:active_lobby"
              value={editingKey}
              onChange={(e) => setEditingKey(e.target.value)}
            />
          </div>
          <div>
            <label htmlFor="kv-val" className="block font-medium mb-1">JSON Value（最大 16KB）</label>
            <textarea
              id="kv-val"
              rows={10}
              spellCheck={false}
              className="pc-input text-xs font-mono resize-y"
              value={valText}
              onChange={(e) => setValText(e.target.value)}
            />
          </div>
          <div className="flex justify-end gap-2 pt-2">
            <button type="button" className="btn-ghost text-xs py-1.5 px-3" onClick={() => setEditOpen(false)}>取消</button>
            <button type="submit" className="btn-primary text-xs py-1.5 px-4" disabled={saving}>{saving ? '保存中…' : '保存'}</button>
          </div>
        </form>
      </Modal>
    </div>
  );
};
