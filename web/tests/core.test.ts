import { describe, it, beforeEach } from 'node:test';
import assert from 'node:assert/strict';

// Minimal localStorage stub for Node test runner
class MemoryStorage {
  private map = new Map<string, string>();
  getItem(k: string) { return this.map.has(k) ? this.map.get(k)! : null; }
  setItem(k: string, v: string) { this.map.set(k, String(v)); }
  removeItem(k: string) { this.map.delete(k); }
  clear() { this.map.clear(); }
}

const memStorage = new MemoryStorage();
(globalThis as any).localStorage = memStorage;

import {
  auditActionLabel,
  avatarColor,
  buildSafeAuthFileURL,
  compareSemver,
  formatBytes,
  formatCountdown,
  initials,
  mergeAnonymousPollVotes,
  resolveAllowCustomServer,
  roleLabel,
  safeParseJSON,
  statusLabel,
  upsertOrderedMessage,
} from '../src/utils.ts';
import {
  clearSavedAccountToken,
  loadSavedAccounts,
  removeSavedAccount,
  upsertSavedAccount,
} from '../src/accounts.ts';
import {
  b64ToBytes,
  bytesToB64,
  convKeyFor,
  formatConversationMarkdown,
  makeLocalScope,
  scopeStickerId,
} from '../src/db.ts';

describe('utils.ts core helpers', () => {
  it('compareSemver orders versions accurately', () => {
    assert.equal(compareSemver('3.4.0', '3.3.0'), 1);
    assert.equal(compareSemver('3.3.0', '3.4.0'), -1);
    assert.equal(compareSemver('v3.3.0', '3.3.0'), 0);
    assert.equal(compareSemver('3.10.0', '3.2.9'), 1);
    assert.equal(compareSemver('bad', '1.0.0'), -1);
    assert.equal(compareSemver('bad', 'bad2'), 0);
  });

  it('formatBytes formats B / KB / MB / GB', () => {
    assert.equal(formatBytes(512), '512 B');
    assert.equal(formatBytes(2048), '2.0 KB');
    assert.equal(formatBytes(5 * 1024 * 1024), '5.0 MB');
    assert.equal(formatBytes(2 * 1024 * 1024 * 1024), '2.00 GB');
  });

  it('formatCountdown handles permanent, expired, and future timestamps', () => {
    assert.equal(formatCountdown(null), '永久保留');
    const now = Math.floor(Date.now() / 1000);
    assert.equal(formatCountdown(now - 10), '即将清理');
    assert.match(formatCountdown(now + 90000), /1天1小时后删除/);
    assert.match(formatCountdown(now + 3700), /1小时\d+分后删除/);
  });

  it('safeParseJSON, initials, and avatarColor are resilient', () => {
    assert.deepEqual(safeParseJSON('{"a":1}'), { a: 1 });
    assert.equal(safeParseJSON('{bad json'), null);
    assert.equal(safeParseJSON(undefined), null);
    assert.equal(initials('alice'), 'A');
    assert.equal(initials('测试用户'), '测');
    assert.equal(avatarColor('seed1'), avatarColor('seed1'));
    assert.equal(statusLabel('online'), '在线');
    assert.equal(statusLabel('unknown'), '离线');
    assert.equal(roleLabel('owner'), '群主');
    assert.equal(roleLabel('admin'), '管理员');
    assert.equal(roleLabel('member'), '成员');
    assert.equal(auditActionLabel('clear_messages'), '清空了群聊天记录');
    assert.equal(auditActionLabel('create_announcement'), '发布了群公告');
    assert.equal(auditActionLabel('custom_act'), 'custom_act');
  });

  it('buildSafeAuthFileURL enforces strict same-server file path boundaries', () => {
    const base = 'http://203.0.113.10:8090';
    assert.equal(
      buildSafeAuthFileURL('/api/files/f_abc123.png', base, 'tok+1/2'),
      'http://203.0.113.10:8090/api/files/f_abc123.png?token=tok%2B1%2F2',
    );
    assert.equal(
      buildSafeAuthFileURL(`${base}/api/files/f_abc123`, base, 'secret', true, true),
      'http://203.0.113.10:8090/api/files/f_abc123?token=secret&download=1&preview=text',
    );
    const dataPng = 'data:image/png;base64,iVBORw0KGgo=';
    assert.equal(buildSafeAuthFileURL(dataPng, base, 'secret'), dataPng);

    // Must block external URLs, traversal, query injection, and SVG data URIs
    assert.equal(buildSafeAuthFileURL('https://evil.example/api/files/f_1', base, 'secret'), '');
    assert.equal(buildSafeAuthFileURL('/api/files/f_1?download=1&x=2', base, 'secret'), '');
    assert.equal(buildSafeAuthFileURL('/api/files/../secret', base, 'secret'), '');
    assert.equal(buildSafeAuthFileURL('/api/files/sub/dir', base, 'secret'), '');
    assert.equal(buildSafeAuthFileURL('data:image/svg+xml;base64,PHN2Zz4=', base, 'secret'), '');
    assert.equal(buildSafeAuthFileURL('javascript:alert(1)', base, 'secret'), '');
  });

  it('upsertOrderedMessage maintains (created_at, id) order and deduplicates updates', () => {
    const m1 = { id: 10, client_msg_id: 'c10', created_at: 1000, body: '第一条' };
    const m3 = { id: 12, client_msg_id: 'c12', created_at: 1200, body: '最新消息' };
    const lateCheckin = { id: 11, client_msg_id: 'c11', created_at: 1100, body: '每日群签到' };

    const afterLate = upsertOrderedMessage([m1, m3], lateCheckin);
    assert.deepEqual(afterLate.map((m) => m.id), [10, 11, 12]);
    assert.equal(afterLate[afterLate.length - 1].body, '最新消息');

    // Same-second tie-break by id
    const sameSecOlder = { id: 11, client_msg_id: 'c11_tie', created_at: 1200, body: '同秒较早ID' };
    const afterTie = upsertOrderedMessage([m1, m3], sameSecOlder);
    assert.deepEqual(afterTie.map((m) => m.id), [10, 11, 12]);

    // In-place update by id or client_msg_id without duplicates
    const updated = { id: 12, client_msg_id: 'c12', created_at: 1200, body: '最新消息（更新）' };
    const afterUpdate = upsertOrderedMessage(afterLate, updated);
    assert.equal(afterUpdate.length, 3);
    assert.equal(afterUpdate[2].body, '最新消息（更新）');
  });

  it('mergeAnonymousPollVotes preserves self checkmark on peer broadcasts and accepts own updates', () => {
    const prevMeta = JSON.stringify({
      poll: {
        id: 'poll_1',
        anonymous: true,
        options: [
          { index: 0, text: 'A', votes: [42] },
          { index: 1, text: 'B', votes: [-1] },
        ],
      },
    });
    const peerBroadcast = {
      id: 'poll_1',
      anonymous: true,
      options: [
        { index: 0, text: 'A', votes: [-1] },
        { index: 1, text: 'B', votes: [-1, -1] },
      ],
    };
    const merged = mergeAnonymousPollVotes(prevMeta, peerBroadcast, 42);
    assert.deepEqual(merged.options[0].votes, [42]);
    assert.deepEqual(merged.options[1].votes, [-1, -1]);

    const selfChange = {
      id: 'poll_1',
      anonymous: true,
      options: [
        { index: 0, text: 'A', votes: [] },
        { index: 1, text: 'B', votes: [-1, 42] },
      ],
    };
    const mergedSelf = mergeAnonymousPollVotes(prevMeta, selfChange, 42);
    assert.deepEqual(mergedSelf.options[0].votes, []);
    assert.deepEqual(mergedSelf.options[1].votes, [-1, 42]);
  });
});

describe('accounts.ts multi-server account vault isolation', () => {
  beforeEach(() => {
    memStorage.clear();
  });

  it('isolates saved accounts by server_instance_id and manages tokens', () => {
    upsertSavedAccount(
      { id: 1, account: 'alice', nickname: 'Alice', avatar_url: '', role: 'superadmin', is_server_owner: true },
      'tok_srv1_alice',
      'srv_A',
    );
    upsertSavedAccount(
      { id: 2, account: 'bob', nickname: 'Bob', avatar_url: '', role: 'user', is_server_owner: false },
      'tok_srv2_bob',
      'srv_B',
    );

    const listA = loadSavedAccounts('srv_A');
    assert.equal(listA.length, 1);
    assert.equal(listA[0].account, 'alice');
    assert.equal(listA[0].token, 'tok_srv1_alice');

    const listB = loadSavedAccounts('srv_B');
    assert.equal(listB.length, 1);
    assert.equal(listB[0].account, 'bob');

    clearSavedAccountToken('alice', 'srv_A');
    const afterClear = loadSavedAccounts('srv_A');
    assert.equal(afterClear.length, 1);
    assert.equal(afterClear[0].token, undefined);

    removeSavedAccount('alice', 'srv_A');
    assert.equal(loadSavedAccounts('srv_A').length, 0);
  });

  it('prevents cross-server token clearing or removal for identical account names', () => {
    upsertSavedAccount(
      { id: 1, account: 'shared', nickname: 'Shared A', avatar_url: '', role: 'user', is_server_owner: false },
      'tok_A',
      'srv_A',
    );
    upsertSavedAccount(
      { id: 9, account: 'shared', nickname: 'Shared B', avatar_url: '', role: 'user', is_server_owner: false },
      'tok_B',
      'srv_B',
    );
    clearSavedAccountToken('shared', 'srv_A');
    assert.equal(loadSavedAccounts('srv_A')[0].token, undefined);
    assert.equal(loadSavedAccounts('srv_B')[0].token, 'tok_B');

    removeSavedAccount('shared', 'srv_A');
    assert.equal(loadSavedAccounts('srv_A').length, 0);
    assert.equal(loadSavedAccounts('srv_B').length, 1);
    assert.equal(loadSavedAccounts('srv_B')[0].token, 'tok_B');
  });
});

describe('db.ts scoping, base64 chunking, and markdown export', () => {
  it('makeLocalScope and convKeyFor keep conversations strictly isolated', () => {
    assert.equal(makeLocalScope('srv_123', 42), 'srv_123:u42');
    assert.equal(makeLocalScope('', 42), 'default:u42');
    assert.equal(convKeyFor(10, { target_type: 'group', target_id: 7, sender_id: 99 }), 'group:7');
    assert.equal(convKeyFor(10, { target_type: 'dm', target_id: 20, sender_id: 10 }), 'dm:20');
    assert.equal(convKeyFor(10, { target_type: 'dm', target_id: 10, sender_id: 20 }), 'dm:20');
  });

  it('bytesToB64 / b64ToBytes round-trips large buffers across 32KB chunks', () => {
    const src = new Uint8Array(100_000);
    for (let i = 0; i < src.length; i++) src[i] = (i * 31) & 0xff;
    const b64 = bytesToB64(src);
    const dst = b64ToBytes(b64);
    assert.equal(dst.length, src.length);
    assert.deepEqual(dst, src);
  });

  it('formatConversationMarkdown renders all message kinds cleanly', () => {
    const md = formatConversationMarkdown('测试群', [
      {
        id: 1, client_msg_id: 'c1', target_type: 'group', target_id: 1, sender_id: 2,
        sender_kind: 'user', sender_name: 'Alice', kind: 'text', body: 'Hello world',
        meta_json: '{}', recalled: false, created_at: 1700000000, expires_at: 1700086400,
      },
      {
        id: 2, client_msg_id: 'c2', target_type: 'group', target_id: 1, sender_id: 3,
        sender_kind: 'user', sender_name: 'Bob', kind: 'text', body: 'secret',
        meta_json: '{}', recalled: true, created_at: 1700000060, expires_at: 1700086460,
      },
      {
        id: 3, client_msg_id: 'c3', target_type: 'group', target_id: 1, sender_id: 0,
        sender_kind: 'bot', sender_name: '群小助手', kind: 'poll', body: '中午吃啥',
        meta_json: '{}', recalled: false, created_at: 1700000120, expires_at: 1700086520,
      },
      {
        id: 4, client_msg_id: 'c4', target_type: 'group', target_id: 1, sender_id: 2,
        sender_kind: 'user', sender_name: 'Alice', kind: 'image', body: 'photo.png',
        meta_json: '{}', recalled: false, created_at: 1700000180, expires_at: 1700086580,
      },
      {
        id: 5, client_msg_id: 'c5', target_type: 'group', target_id: 1, sender_id: 2,
        sender_kind: 'user', sender_name: 'Alice', kind: 'file', body: 'spec.pdf',
        meta_json: '{}', recalled: false, created_at: 1700000240, expires_at: 1700086640,
      },
      {
        id: 6, client_msg_id: 'c6', target_type: 'group', target_id: 1, sender_id: 0,
        sender_kind: 'system', sender_name: '系统', kind: 'checkin', body: '每日签到',
        meta_json: '{}', recalled: false, created_at: 1700000300, expires_at: 1700086700,
      },
      {
        id: 7, client_msg_id: 'c7', target_type: 'group', target_id: 1, sender_id: 0,
        sender_kind: 'system', sender_name: '系统', kind: 'raffle', body: '周末抽奖',
        meta_json: '{}', recalled: false, created_at: 1700000360, expires_at: 1700086760,
      },
      {
        id: 8, client_msg_id: 'c8', target_type: 'group', target_id: 1, sender_id: 2,
        sender_kind: 'user', sender_name: 'Alice', kind: 'dice', body: '🎲 掷出了 6 点',
        meta_json: '{"game":{"type":"dice","value":6}}', recalled: false, created_at: 1700000420, expires_at: 1700086820,
      },
      {
        id: 9, client_msg_id: 'c9', target_type: 'group', target_id: 1, sender_id: 3,
        sender_kind: 'user', sender_name: 'Bob', kind: 'rps', body: '✊ 出拳：石头',
        meta_json: '{"game":{"type":"rps","choice":"rock"}}', recalled: false, created_at: 1700000480, expires_at: 1700086880,
      },
    ]);
    assert.match(md, /# 测试群 - 聊天记录导出/);
    assert.match(md, /Hello world/);
    assert.match(md, /\*\[消息已撤回\]\*/);
    assert.doesNotMatch(md, /secret/);
    assert.match(md, /\[群投票\] 中午吃啥/);
    assert.match(md, /\[图片\] photo\.png/);
    assert.match(md, /\[文件\] spec\.pdf/);
    assert.match(md, /\[每日群签到\] 每日签到/);
    assert.match(md, /\[群抽奖\] 周末抽奖/);
    assert.match(md, /\[掷骰子\] 🎲 掷出了 6 点/);
    assert.match(md, /\[剪刀石头布\] ✊ 出拳：石头/);
  });

  it('scopeStickerId isolates imported stickers across accounts and servers idempotently', () => {
    const a = scopeStickerId('srv_A:u1', 'stk_1700000_ab12');
    const b = scopeStickerId('srv_A:u2', 'stk_1700000_ab12');
    const c = scopeStickerId('srv_B:u1', a);
    assert.equal(a, 'srv_A:u1:stk_1700000_ab12');
    assert.equal(b, 'srv_A:u2:stk_1700000_ab12');
    assert.notEqual(a, b);
    // Re-importing from another scope strips prior scope prefix instead of double-prefixing
    assert.equal(c, 'srv_B:u1:stk_1700000_ab12');
    // Re-importing into the same scope is idempotent
    assert.equal(scopeStickerId('srv_A:u1', a), a);
  });
});

describe('api.ts custom server lockdown policy', () => {
  it('locks custom server UI/overrides in production builds while preserving local dev testing', () => {
    assert.equal(resolveAllowCustomServer(undefined, false), false);
    assert.equal(resolveAllowCustomServer('', false), false);
    assert.equal(resolveAllowCustomServer(undefined, true), true);
    assert.equal(resolveAllowCustomServer('true', false), true);
    assert.equal(resolveAllowCustomServer('1', false), true);
    assert.equal(resolveAllowCustomServer('false', true), false);
    assert.equal(resolveAllowCustomServer('0', true), false);
  });
});
