import React, { useEffect, useRef, useState } from 'react';
import { Boxes, ExternalLink, Gauge, Plus, RefreshCw, Send, Trash2 } from 'lucide-react';
import { groupService } from '../../services';
import type { Group, GroupModuleItem } from '../../types';
import { useDialogs } from '../Dialogs';

export const GroupModulesTab: React.FC<{
  group: Group;
  isAdmin: boolean;
  modulesVersion?: number;
  onToast: (m: string) => void;
}> = ({ group, isAdmin, modulesVersion = 0, onToast }) => {
  const [modules, setModules] = useState<GroupModuleItem[]>([]);
  const [loading, setLoading] = useState(true);
  const [busyKey, setBusyKey] = useState<string | null>(null);
  const loadSeqRef = useRef(0);
  const dialogs = useDialogs();

  const load = () => {
    const seq = ++loadSeqRef.current;
    setLoading(true);
    groupService
      .listModules(group.id)
      .then((d) => {
        if (loadSeqRef.current !== seq) return;
        setModules(d.modules || []);
      })
      .catch((err: any) => {
        if (loadSeqRef.current === seq) onToast(err?.message || '获取群模块失败');
      })
      .finally(() => {
        if (loadSeqRef.current === seq) setLoading(false);
      });
  };

  useEffect(() => {
    load();
  }, [group.id, modulesVersion]);

  const addModule = async (m: GroupModuleItem) => {
    setBusyKey(m.key);
    try {
      await groupService.addModule(group.id, m.key, { push_prerelease: true, push_official: true });
      onToast(`已为本群添加「${m.name}」模块`);
      load();
    } catch (err: any) {
      onToast(err?.message || '添加模块失败');
    } finally {
      setBusyKey(null);
    }
  };

  const updateModule = async (
    m: GroupModuleItem,
    patch: { enabled?: boolean; config?: { push_prerelease: boolean; push_official: boolean } },
  ) => {
    setBusyKey(m.key);
    try {
      await groupService.updateModule(group.id, m.key, patch);
      load();
    } catch (err: any) {
      onToast(err?.message || '更新模块设置失败');
    } finally {
      setBusyKey(null);
    }
  };

  const removeModule = async (m: GroupModuleItem) => {
    const ok = await dialogs.confirm({
      title: '移除群模块',
      message: `确定从本群移除「${m.name}」？移除后将不再自动向本群推送更新。`,
      confirmText: '确认移除',
      danger: true,
    });
    if (!ok) return;
    setBusyKey(m.key);
    try {
      await groupService.deleteModule(group.id, m.key);
      onToast(`已移除「${m.name}」`);
      load();
    } catch (err: any) {
      onToast(err?.message || '移除失败');
    } finally {
      setBusyKey(null);
    }
  };

  const pushLatest = async (m: GroupModuleItem) => {
    setBusyKey(`push:${m.key}`);
    try {
      await groupService.pushLatestModule(group.id, m.key);
      onToast('已推送当前最新补丁至群聊');
    } catch (err: any) {
      onToast(err?.message || '推送失败');
    } finally {
      setBusyKey(null);
    }
  };

  const installedList = modules.filter((m) => m.installed);
  const availableList = modules.filter((m) => !m.installed);

  return (
    <div className="space-y-4 text-xs">
      <div
        className="rounded-xl p-3 border flex items-center justify-between gap-2"
        style={{ background: 'var(--bg-elevated)', borderColor: 'var(--border-subtle)' }}
      >
        <div className="min-w-0">
          <div className="font-semibold flex items-center gap-1.5">
            <Boxes size={14} style={{ color: 'var(--brand)' }} />
            <span>群功能模块</span>
          </div>
          <div className="text-[11px] mt-0.5" style={{ color: 'var(--text-muted)' }}>
            按群按需添加自动监测与推送能力，群主和管理员可管理
          </div>
        </div>
        <button type="button" className="btn-ghost p-1.5" onClick={load} disabled={loading} title="刷新模块状态">
          <RefreshCw size={13} className={loading ? 'animate-spin' : ''} />
        </button>
      </div>

      {loading && modules.length === 0 ? (
        <div className="text-center py-8" style={{ color: 'var(--text-muted)' }}>
          正在加载群模块…
        </div>
      ) : (
        <>
          {installedList.length > 0 && (
            <div className="space-y-2.5">
              <div className="text-[11px] font-semibold" style={{ color: 'var(--text-secondary)' }}>
                本群已添加（{installedList.length}）
              </div>
              {installedList.map((m) => {
                const s = m.summary;
                const lp = s?.latest_patch;
                const busy = busyKey === m.key;
                const pushing = busyKey === `push:${m.key}`;
                return (
                  <div
                    key={m.key}
                    className="rounded-xl p-3 border space-y-2.5"
                    style={{ background: 'var(--bg-elevated)', borderColor: 'var(--border-subtle)' }}
                  >
                    <div className="flex items-start justify-between gap-2">
                      <div className="flex items-start gap-2 min-w-0">
                        <span
                          className="w-7 h-7 rounded-lg flex items-center justify-center shrink-0"
                          style={{ background: 'var(--brand-soft)', color: 'var(--brand)' }}
                        >
                          <Gauge size={14} />
                        </span>
                        <div className="min-w-0">
                          <div className="font-semibold flex items-center gap-1.5 flex-wrap">
                            <span>{m.name}</span>
                            <span
                              className="px-1.5 py-0.5 rounded text-[10px]"
                              style={{
                                background: m.enabled ? 'rgba(34,197,94,0.14)' : 'var(--bg-input)',
                                color: m.enabled ? 'var(--ok)' : 'var(--text-muted)',
                              }}
                            >
                              {m.enabled ? '自动推送中' : '已暂停'}
                            </span>
                          </div>
                          <div className="text-[11px] mt-0.5 leading-relaxed" style={{ color: 'var(--text-muted)' }}>
                            {m.description}
                          </div>
                        </div>
                      </div>
                      {isAdmin && (
                        <input
                          type="checkbox"
                          checked={m.enabled}
                          disabled={busy}
                          onChange={() => updateModule(m, { enabled: !m.enabled })}
                          title={m.enabled ? '暂停自动推送' : '恢复自动推送'}
                        />
                      )}
                    </div>

                    {s && (
                      <div className="rounded-lg p-2.5 text-[11px] space-y-1" style={{ background: 'var(--bg-panel)' }}>
                        <div className="flex items-center justify-between gap-2 font-mono">
                          <span>官网基线 Ver {s.official_baseline_version ?? '—'}</span>
                          <span style={{ color: 'var(--brand)' }}>最新 Ver {s.latest_detected_version ?? '—'}</span>
                        </div>
                        {lp && (
                          <div className="truncate" style={{ color: 'var(--text-secondary)' }}>
                            最新包：{lp.fromVersion} → {lp.toVersion}
                            {lp.sizeText ? ` · ${lp.sizeText}` : ''}
                            {lp.isPrerelease ? '（抢先探测）' : '（官网正式）'}
                          </div>
                        )}
                      </div>
                    )}

                    {m.last_error && !s && (
                      <div className="text-[11px]" style={{ color: 'var(--warn)' }}>
                        探测源暂不可用：{m.last_error}
                      </div>
                    )}

                    {isAdmin && (
                      <div className="flex flex-wrap gap-3 text-[11px] pt-0.5">
                        <label className="flex items-center gap-1.5 cursor-pointer">
                          <input
                            type="checkbox"
                            checked={m.config.push_prerelease}
                            disabled={busy}
                            onChange={() =>
                              updateModule(m, {
                                config: { ...m.config, push_prerelease: !m.config.push_prerelease },
                              })
                            }
                          />
                          <span>推送抢先包</span>
                        </label>
                        <label className="flex items-center gap-1.5 cursor-pointer">
                          <input
                            type="checkbox"
                            checked={m.config.push_official}
                            disabled={busy}
                            onChange={() =>
                              updateModule(m, {
                                config: { ...m.config, push_official: !m.config.push_official },
                              })
                            }
                          />
                          <span>推送官网正式版</span>
                        </label>
                      </div>
                    )}

                    <div className="flex items-center justify-between gap-1.5 pt-1 flex-wrap">
                      <div className="flex items-center gap-1.5 flex-wrap">
                        {isAdmin && m.enabled && (
                          <button type="button" className="btn-primary py-1 px-2 text-[11px] flex items-center gap-1" disabled={pushing} onClick={() => pushLatest(m)}>
                            <Send size={11} />
                            <span>{pushing ? '推送中…' : '推送最新到群'}</span>
                          </button>
                        )}
                        {m.monitor_url && (
                          <a href={m.monitor_url} target="_blank" rel="noreferrer" className="btn-ghost py-1 px-2 text-[11px] inline-flex items-center gap-1 no-underline">
                            <span>日历看板</span>
                            <ExternalLink size={10} />
                          </a>
                        )}
                      </div>
                      {isAdmin && (
                        <button
                          type="button"
                          className="p-1.5 rounded-md border-0 bg-transparent cursor-pointer hover:bg-black/5 dark:hover:bg-white/10"
                          style={{ color: 'var(--danger)' }}
                          disabled={busy}
                          onClick={() => removeModule(m)}
                          title="移除该群模块"
                        >
                          <Trash2 size={13} />
                        </button>
                      )}
                    </div>
                  </div>
                );
              })}
            </div>
          )}

          {availableList.length > 0 && (
            <div className="space-y-2.5">
              <div className="text-[11px] font-semibold" style={{ color: 'var(--text-secondary)' }}>
                可添加模块（{availableList.length}）
              </div>
              {availableList.map((m) => {
                const busy = busyKey === m.key;
                return (
                  <div
                    key={m.key}
                    className="rounded-xl p-3 border space-y-2"
                    style={{ background: 'var(--bg-elevated)', borderColor: 'var(--border-subtle)' }}
                  >
                    <div className="flex items-start gap-2">
                      <span
                        className="w-7 h-7 rounded-lg flex items-center justify-center shrink-0"
                        style={{ background: 'var(--brand-soft)', color: 'var(--brand)' }}
                      >
                        <Gauge size={14} />
                      </span>
                      <div className="min-w-0 flex-1">
                        <div className="font-semibold flex items-center gap-1.5">
                          <span>{m.name}</span>
                          <span className="px-1.5 py-0.5 rounded text-[10px]" style={{ background: 'var(--bg-input)', color: 'var(--text-muted)' }}>
                            {m.category}
                          </span>
                        </div>
                        <div className="text-[11px] mt-0.5 leading-relaxed" style={{ color: 'var(--text-muted)' }}>
                          {m.description}
                        </div>
                      </div>
                    </div>
                    {isAdmin ? (
                      <button type="button" className="btn-primary w-full py-1.5 text-[11px] flex items-center justify-center gap-1" disabled={busy} onClick={() => addModule(m)}>
                        <Plus size={12} />
                        <span>{busy ? '正在添加…' : '添加到本群'}</span>
                      </button>
                    ) : (
                      <div className="text-[11px]" style={{ color: 'var(--text-muted)' }}>
                        请联系群主或管理员添加此模块
                      </div>
                    )}
                  </div>
                );
              })}
            </div>
          )}
        </>
      )}
    </div>
  );
};
