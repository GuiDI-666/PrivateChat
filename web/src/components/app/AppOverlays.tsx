import React from 'react';
import { Crown, LogOut, Plus, Trash2, Zap } from 'lucide-react';
import type { GlobalLocalSearchHit, SavedAccount } from '../../services';
import type { User } from '../../types';
import { formatTime } from '../../utils';
import { Avatar } from '../Avatar';
import { HighlightText } from '../chat/MessageContent';
import { Modal } from '../Modal';

export interface QuickJumpItem {
  key: string;
  type: 'dm' | 'group';
  id: number;
  title: string;
  sub: string;
  avatar_url: string;
  seed: string | number;
}

export const QuickJumpModal: React.FC<{
  open: boolean;
  query: string;
  selectedIndex: number;
  items: QuickJumpItem[];
  msgHits: GlobalLocalSearchHit[];
  convTitleMap: Map<string, { title: string; avatar_url: string }>;
  onClose: () => void;
  onQueryChange: (q: string) => void;
  onSelectIndex: (idx: number) => void;
  onOpenConversation: (
    type: 'dm' | 'group',
    id: number,
    target?: { serverId?: number; clientMsgId?: string },
  ) => void;
}> = ({
  open,
  query,
  selectedIndex,
  items,
  msgHits,
  convTitleMap,
  onClose,
  onQueryChange,
  onSelectIndex,
  onOpenConversation,
}) => (
  <Modal open={open} onClose={onClose} title="快速跳转与全局消息搜索（Ctrl+K）">
    <div className="space-y-3 text-xs">
      <input
        className="pc-input"
        placeholder="搜好友昵称、群聊 / 群号，或跨会话搜索本机聊天记录…"
        value={query}
        onChange={(e) => {
          onQueryChange(e.target.value);
          onSelectIndex(0);
        }}
        onKeyDown={(e) => {
          if (e.nativeEvent.isComposing || e.keyCode === 229) return;
          const totalCount = items.length + msgHits.length;
          if (e.key === 'ArrowDown') {
            e.preventDefault();
            onSelectIndex(Math.min(Math.max(0, totalCount - 1), selectedIndex + 1));
          } else if (e.key === 'ArrowUp') {
            e.preventDefault();
            onSelectIndex(Math.max(0, selectedIndex - 1));
          } else if (e.key === 'Enter' && totalCount > 0) {
            e.preventDefault();
            if (selectedIndex < items.length) {
              const picked = items[selectedIndex];
              onClose();
              onOpenConversation(picked.type, picked.id);
            } else {
              const hit = msgHits[selectedIndex - items.length];
              if (hit) {
                onClose();
                onOpenConversation(hit.target_type, hit.peer_id, {
                  serverId: hit.message.id,
                  clientMsgId: hit.message.client_msg_id,
                });
              }
            }
          }
        }}
        autoFocus
      />
      <div className="max-h-80 overflow-y-auto scroller space-y-2">
        {items.length === 0 && msgHits.length === 0 ? (
          <div className="text-center py-6" style={{ color: 'var(--text-muted)' }}>
            没有匹配的会话、联系人或本机聊天记录
          </div>
        ) : (
          <>
            {items.length > 0 && (
              <div className="space-y-1">
                {query.trim() && (
                  <div className="px-2 text-[10px] font-semibold" style={{ color: 'var(--text-muted)' }}>
                    会话与联系人（{items.length}）
                  </div>
                )}
                {items.map((it, idx) => (
                  <button
                    key={it.key}
                    type="button"
                    onMouseEnter={() => onSelectIndex(idx)}
                    onClick={() => {
                      onClose();
                      onOpenConversation(it.type, it.id);
                    }}
                    className="w-full text-left flex items-center gap-2.5 p-2 rounded-xl border-0 cursor-pointer transition"
                    style={{
                      background: idx === selectedIndex ? 'var(--bg-active)' : 'transparent',
                      color: 'var(--text-primary)',
                    }}
                  >
                    <Avatar name={it.title} url={it.avatar_url} size={32} seed={it.seed} isGroup={it.type === 'group'} />
                    <div className="min-w-0 flex-1">
                      <div className="font-medium truncate">{it.title}</div>
                      <div className="text-[10px] truncate" style={{ color: 'var(--text-muted)' }}>{it.sub}</div>
                    </div>
                  </button>
                ))}
              </div>
            )}

            {msgHits.length > 0 && (
              <div className="space-y-1 pt-1 border-t" style={{ borderColor: 'var(--border-subtle)' }}>
                <div className="px-2 text-[10px] font-semibold" style={{ color: 'var(--brand)' }}>
                  本机聊天记录命中（{msgHits.length}）
                </div>
                {msgHits.map((hit, i) => {
                  const combinedIdx = items.length + i;
                  const convInfo = convTitleMap.get(hit.conv_key);
                  const convLabel =
                    convInfo?.title || (hit.target_type === 'group' ? `群聊 #${hit.peer_id}` : `私聊 #${hit.peer_id}`);
                  return (
                    <button
                      key={`${hit.conv_key}:${hit.message.client_msg_id || hit.message.id}`}
                      type="button"
                      onMouseEnter={() => onSelectIndex(combinedIdx)}
                      onClick={() => {
                        onClose();
                        onOpenConversation(hit.target_type, hit.peer_id, {
                          serverId: hit.message.id,
                          clientMsgId: hit.message.client_msg_id,
                        });
                      }}
                      className="w-full text-left px-2.5 py-2 rounded-xl border-0 cursor-pointer transition space-y-0.5"
                      style={{
                        background: combinedIdx === selectedIndex ? 'var(--bg-active)' : 'transparent',
                        color: 'var(--text-primary)',
                      }}
                    >
                      <div className="flex items-center justify-between gap-2 text-[10px]" style={{ color: 'var(--text-muted)' }}>
                        <span className="font-medium truncate" style={{ color: 'var(--text-secondary)' }}>
                          {convLabel} · {hit.message.sender_name || '成员'}
                        </span>
                        <span className="shrink-0">{formatTime(hit.message.created_at)}</span>
                      </div>
                      <div className="truncate text-xs">
                        <HighlightText text={hit.message.body} query={query} />
                      </div>
                    </button>
                  );
                })}
              </div>
            )}
          </>
        )}
      </div>
      <div className="text-[10px] flex justify-between" style={{ color: 'var(--text-muted)' }}>
        <span>↑↓ 选择 · Enter 直达消息 · Esc 关闭</span>
        <span>随时按 Ctrl+K 呼出</span>
      </div>
    </div>
  </Modal>
);

export const AccountSwitcherModal: React.FC<{
  open: boolean;
  user: User;
  savedAccounts: SavedAccount[];
  switchingAccount: string;
  onClose: () => void;
  onSwitch: (acc: SavedAccount) => void;
  onRemoveSaved: (account: string) => void;
  onAddAccount: () => void;
  onLogout: () => void;
}> = ({
  open,
  user,
  savedAccounts,
  switchingAccount,
  onClose,
  onSwitch,
  onRemoveSaved,
  onAddAccount,
  onLogout,
}) => (
  <Modal open={open} onClose={onClose} title="快速切换账号">
    <div className="space-y-3 text-xs">
      <p className="m-0 leading-relaxed" style={{ color: 'var(--text-secondary)' }}>
        点击下方已保存的账号即可<strong>一键免密切换</strong>，无需重复输入密码；每个账号的本机聊天记录独立隔离保存。
      </p>

      <div className="space-y-1.5 max-h-72 overflow-y-auto scroller">
        {savedAccounts.map((acc) => {
          const isCurrent = acc.account === user.account;
          const busy = switchingAccount === acc.account;
          return (
            <div
              key={acc.account}
              className="flex items-center justify-between gap-2 p-2.5 rounded-xl border transition"
              style={{
                background: isCurrent ? 'var(--brand-soft)' : 'var(--bg-panel)',
                borderColor: isCurrent ? 'var(--brand)' : 'var(--border-subtle)',
              }}
            >
              <button
                type="button"
                disabled={isCurrent || Boolean(switchingAccount)}
                onClick={() => onSwitch(acc)}
                className="flex items-center gap-2.5 min-w-0 flex-1 text-left border-0 bg-transparent p-0 cursor-pointer text-inherit disabled:cursor-default"
              >
                <Avatar name={acc.nickname} url={acc.avatar_url} size={36} seed={acc.user_id || acc.account} />
                <div className="min-w-0 flex-1">
                  <div className="flex items-center gap-1.5 flex-wrap">
                    <span className="font-semibold truncate">{acc.nickname}</span>
                    {acc.is_server_owner ? (
                      <span
                        className="inline-flex items-center gap-0.5 text-[10px] px-1.5 py-0.5 rounded font-medium"
                        style={{ background: 'rgba(217,119,6,0.16)', color: '#d97706' }}
                      >
                        <Crown size={9} />服主
                      </span>
                    ) : acc.role === 'superadmin' ? (
                      <span className="text-[10px] px-1.5 py-0.5 rounded" style={{ background: 'var(--bg-elevated)', color: 'var(--brand)' }}>
                        管理员
                      </span>
                    ) : null}
                  </div>
                  <div className="text-[11px] truncate" style={{ color: 'var(--text-muted)' }}>
                    @{acc.account}
                  </div>
                </div>
              </button>

              <div className="flex items-center gap-1.5 shrink-0">
                {isCurrent ? (
                  <span className="text-[10px] px-2 py-0.5 rounded-full font-medium" style={{ background: 'var(--brand)', color: '#fff' }}>
                    当前使用
                  </span>
                ) : acc.token ? (
                  <button
                    type="button"
                    disabled={Boolean(switchingAccount)}
                    onClick={() => onSwitch(acc)}
                    className="btn-primary py-1 px-2.5 text-[11px] inline-flex items-center gap-1"
                  >
                    <Zap size={11} />{busy ? '切换中…' : '一键切换'}
                  </button>
                ) : (
                  <button
                    type="button"
                    disabled={Boolean(switchingAccount)}
                    onClick={() => onSwitch(acc)}
                    className="btn-ghost py-1 px-2.5 text-[11px]"
                  >
                    输密码登录
                  </button>
                )}

                {!isCurrent && (
                  <button
                    type="button"
                    onClick={() => onRemoveSaved(acc.account)}
                    className="btn-ghost p-1 text-inherit opacity-60 hover:opacity-100"
                    style={{ color: 'var(--danger)' }}
                    title="从此电脑移除该账号记录"
                  >
                    <Trash2 size={12} />
                  </button>
                )}
              </div>
            </div>
          );
        })}
      </div>

      <div className="flex items-center justify-between gap-2 pt-2 border-t" style={{ borderColor: 'var(--border-subtle)' }}>
        <button type="button" onClick={onAddAccount} className="btn-primary py-1.5 px-3.5 text-xs inline-flex items-center gap-1.5">
          <Plus size={13} />登录 / 添加其他账号
        </button>
        <button type="button" onClick={onLogout} className="btn-ghost py-1.5 px-3 text-xs inline-flex items-center gap-1" style={{ color: 'var(--danger)' }}>
          <LogOut size={13} />退出当前账号
        </button>
      </div>
    </div>
  </Modal>
);

export const ShortcutsModal: React.FC<{ open: boolean; onClose: () => void }> = ({ open, onClose }) => (
  <Modal open={open} onClose={onClose} title="键盘快捷键">
    <div className="space-y-2.5 text-xs">
      {(
        [
          [
            '全局导航',
            [
              ['Ctrl + K', '快速跳转会话或跨会话搜索本机聊天记录'],
              ['Ctrl + /', '打开 / 关闭本快捷键指南'],
              ['Esc', '关闭当前弹窗、右键菜单、搜索栏或右侧面板'],
            ],
          ],
          [
            '消息编辑与看图',
            [
              ['Enter / Ctrl+Enter', '发送消息（可在个人设置中切换）'],
              ['Shift + Enter', '输入换行'],
              ['@ + ↑↓ / Enter / Tab', '群聊快速选择并插入 @提及成员'],
              ['Ctrl + V', '直接粘贴剪贴板截图或批量文件'],
              ['拖拽文件到聊天区', '自动识别图片与文件并批量上传'],
              ['← / → / 滚轮 / 0', '图片预览画廊切换上下张、缩放与还原'],
            ],
          ],
          [
            '语音与布局',
            [
              ['按住 Space', '语音房「按键说话」模式下临时开麦'],
              ['拖拽 / 双击分割线', '自由调节侧栏、面板与输入框尺寸，双击还原默认'],
            ],
          ],
        ] as const
      ).map(([section, items]) => (
        <div
          key={section}
          className="rounded-xl border p-3 space-y-1.5"
          style={{ background: 'var(--bg-panel)', borderColor: 'var(--border-subtle)' }}
        >
          <div className="text-[11px] font-semibold" style={{ color: 'var(--brand)' }}>
            {section}
          </div>
          {items.map(([keys, desc]) => (
            <div key={keys} className="flex items-center justify-between gap-3 py-0.5">
              <span style={{ color: 'var(--text-secondary)' }}>{desc}</span>
              <kbd
                className="px-1.5 py-0.5 rounded border text-[11px] font-mono shrink-0"
                style={{
                  background: 'var(--bg-elevated)',
                  borderColor: 'var(--border-subtle)',
                  color: 'var(--text-primary)',
                }}
              >
                {keys}
              </kbd>
            </div>
          ))}
        </div>
      ))}
    </div>
  </Modal>
);
