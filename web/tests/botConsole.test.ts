import { describe, it } from 'node:test';
import assert from 'node:assert/strict';
import {
  buildBotCodeSnippet,
  clearPrefixedStorageKeys,
  encodeBotKVKey,
  resolveBotPrivateModalView,
} from '../src/utils.ts';

function createMemoryStorage(): Storage {
  const store = new Map<string, string>();
  return {
    get length() {
      return store.size;
    },
    key(index: number) {
      return Array.from(store.keys())[index] ?? null;
    },
    getItem(k: string) {
      return store.has(k) ? store.get(k)! : null;
    },
    setItem(k: string, v: string) {
      store.set(k, String(v));
    },
    removeItem(k: string) {
      store.delete(k);
    },
    clear() {
      store.clear();
    },
  };
}

describe('botConsole helpers security & snippet hygiene', () => {
  it('clears all cached per-bot API tokens while preserving unrelated keys', () => {
    const ss = createMemoryStorage();
    ss.setItem('pc_bot_console_tok_42', 'pcbot_secret_42');
    ss.setItem('pc_bot_console_tok_99', 'pcbot_secret_99');
    ss.setItem('pc_theme', 'dark');

    const removed = clearPrefixedStorageKeys(ss, 'pc_bot_console_tok_');
    assert.equal(removed, 2);
    assert.equal(ss.getItem('pc_bot_console_tok_42'), null);
    assert.equal(ss.getItem('pc_bot_console_tok_99'), null);
    assert.equal(ss.getItem('pc_theme'), 'dark');
  });

  it('preserves multi-segment slashes when encoding KV keys', () => {
    assert.equal(encodeBotKVKey('team/lobby_1'), 'team/lobby_1');
    assert.equal(encodeBotKVKey('warn:u_2'), 'warn%3Au_2');
  });

  it('generates valid Python 3 snippet when JSON payload contains false/true/null', () => {
    const py = buildBotCodeSnippet({
      lang: 'python',
      method: 'POST',
      fullUrl: 'http://127.0.0.1:8090/api/bot/v1/points/2/adjust',
      body: JSON.stringify({ delta: 20, allow_negative: false, notify: true, extra: null }),
    });

    assert.ok(!py.includes('json.dumps({'), 'must not embed JS JSON booleans inside Python expression');
    assert.ok(py.includes('payload = "'), 'must serialize JSON as a valid Python string literal');
    assert.ok(py.includes('.encode("utf-8")'));
  });

  it('normalizes private_modal tone and guards empty content/copy payloads', () => {
    const dangerView = resolveBotPrivateModalView({
      title: '修改失败',
      content: '数据库繁忙',
      tone: 'danger',
    });
    assert.equal(dangerView.tone, 'danger');
    assert.equal(dangerView.hasContent, true);
    assert.equal(dangerView.copyPayload, '数据库繁忙');
    assert.equal(dangerView.copyButtonLabel, '复制全部');

    const pwdView = resolveBotPrivateModalView({
      title: '我的飞车账号信息',
      content: '账号：pc1001\n密码：Ab123456',
      copy_text: 'Ab123456',
      tone: 'success',
    });
    assert.equal(pwdView.tone, 'success');
    assert.equal(pwdView.copyPayload, 'Ab123456');
    assert.equal(pwdView.copyButtonLabel, '复制关键信息');

    const emptyBodyView = resolveBotPrivateModalView({
      title: '仅标题提示',
      content: '   ',
      tone: 'unknown-tone',
    });
    assert.equal(emptyBodyView.tone, 'brand');
    assert.equal(emptyBodyView.hasContent, false);
    assert.equal(emptyBodyView.copyPayload, '');
  });
});
