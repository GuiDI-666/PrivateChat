#!/usr/bin/env node
/**
 * PrivateChat 开放平台机器人示例（Node.js 22+ 零依赖 /ws/bot 双向长连接模式）
 *
 * 演示如何免公网穿透接入 /ws/bot?welcome=1，并利用互动卡片通用原语实现：
 * - /task [任务标题] -> 下发带进度条与徽章的「任务协作进度卡」
 * - 点击按钮推进进度 / 管理员完成归档 -> 通过 WS update_card 实时刷新卡片
 *
 * 运行方式：
 *   PC_SERVER=http://127.0.0.1:8090 PC_BOT_TOKEN=你的BotToken node examples/bot/moderation_bot.mjs
 */

const SERVER = (process.env.PC_SERVER || 'http://127.0.0.1:8090').replace(/\/+$/, '');
const BOT_TOKEN = process.env.PC_BOT_TOKEN || '';

if (!BOT_TOKEN) {
  console.error('请先设置环境变量 PC_BOT_TOKEN');
  process.exit(1);
}

async function botAPI(method, path, body) {
  const res = await fetch(`${SERVER}${path}`, {
    method,
    headers: {
      Authorization: `Bearer ${BOT_TOKEN}`,
      'Content-Type': 'application/json',
    },
    body: body !== undefined ? JSON.stringify(body) : undefined,
  });
  const data = await res.json().catch(() => ({}));
  if (!res.ok) throw new Error(data.message || `HTTP ${res.status}`);
  return data;
}

function buildTaskCard(task, statusText = '') {
  const done = Boolean(task.done) || task.step >= task.total;
  return {
    title: task.title || '协作任务进度卡',
    subtitle: '由 Node.js /ws/bot 双向长连接实时驱动（无需公网 Webhook）',
    theme: done ? 'success' : 'brand',
    header_tag: 'WS 任务助手',
    badges: [
      { text: done ? '已完成' : '进行中', tone: done ? 'success' : 'info' },
      { text: `步骤 ${task.step}/${task.total}`, tone: 'brand' },
    ],
    progress: {
      label: '任务完成度',
      value: task.step,
      max: task.total,
      tone: done ? 'success' : 'brand',
      show_percent: true,
    },
    fields: [
      { label: '任务编号', value: task.id, short: true },
      { label: '最近跟进人', value: task.last_actor || '待认领', short: true },
      { label: '最新进展备注', value: task.note || '暂无备注', short: false },
    ],
    inputs: done
      ? []
      : [
          {
            name: 'progress_note',
            label: '进展备注（选填）',
            type: 'text',
            placeholder: '例如：已完成接口联调…',
            max_length: 80,
          },
        ],
    actions: done
      ? []
      : [
          { id: 'task_advance', label: '推进进度 (+1)', style: 'primary', type: 'callback', value: task.id },
          {
            id: 'task_finish',
            label: '管理员标记完成',
            style: 'success',
            type: 'callback',
            value: task.id,
            role_limit: 'admin',
            confirm: '确认标记该任务已完成并锁定卡片？',
          },
        ],
    status_text: statusText,
    disabled: done,
    footer: '开放平台示例：/ws/bot + Bot KV + progress 原语',
  };
}

const taskQueues = new Map();
function runTaskExclusive(taskId, fn) {
  const prev = taskQueues.get(taskId) || Promise.resolve();
  const next = prev.then(fn, fn).finally(() => {
    if (taskQueues.get(taskId) === next) taskQueues.delete(taskId);
  });
  taskQueues.set(taskId, next);
  return next;
}

let reconnectAttempt = 0;

function connect() {
  const wsURL = `${SERVER.replace(/^http/i, 'ws')}/ws/bot?welcome=1&token=${encodeURIComponent(BOT_TOKEN)}`;
  console.log('[BotWS] Connecting:', wsURL.replace(BOT_TOKEN, '***'));
  const ws = new WebSocket(wsURL);
  let pingTimer = null;
  let opened = false;

  ws.addEventListener('open', () => {
    opened = true;
    reconnectAttempt = 0;
    console.log('[BotWS] Connected.');
    pingTimer = setInterval(() => {
      if (ws.readyState === WebSocket.OPEN) {
        ws.send(JSON.stringify({ action: 'ping', echo: `ping_${Date.now()}` }));
      }
    }, 25_000);
  });

  ws.addEventListener('message', async (ev) => {
    let pkt;
    try {
      pkt = JSON.parse(String(ev.data));
    } catch {
      return;
    }

    if (pkt.event === 'bot.welcome') {
      console.log(`[BotWS] Online as "${pkt.name}" (bot_id=${pkt.bot_id}, group_id=${pkt.group_id})`);
      return;
    }

    if (pkt.event === 'group.message' && (pkt.command === '/task' || String(pkt.body || '').trim().startsWith('/task'))) {
      try {
        const taskId = `t_${Date.now()}`;
        const task = {
          id: taskId,
          title: (pkt.args || '').trim() || '新版本联调验收任务',
          step: 1,
          total: 4,
          done: false,
          last_actor: pkt.sender_name || '发起人',
          note: '任务已创建',
        };
        await botAPI('PUT', `/api/bot/v1/kv/task:${taskId}`, { value: task });
        ws.send(JSON.stringify({
          action: 'send_card',
          echo: `task_${Date.now()}`,
          card: buildTaskCard(task),
        }));
      } catch (err) {
        console.error('[BotWS] /task failed:', err.message);
      }
      return;
    }

    if (pkt.event === 'card.action' && (pkt.action_id === 'task_advance' || pkt.action_id === 'task_finish')) {
      const taskId = pkt.action_value || 'default';
      runTaskExclusive(taskId, async () => {
        try {
          let task = { id: taskId, title: '协作任务进度卡', step: 1, total: 4, done: false, last_actor: '', note: '' };
          try {
            const kv = await botAPI('GET', `/api/bot/v1/kv/task:${taskId}`);
            if (kv?.value) task = kv.value;
          } catch {
            // fallback default
          }
          const note = String(pkt.inputs?.progress_note || '').trim();
          task.last_actor = pkt.actor_name || '成员';
          if (note) task.note = note;
          if (pkt.action_id === 'task_finish') {
            task.step = task.total;
            task.done = true;
          } else {
            task.step = Math.min(task.total, Number(task.step || 0) + 1);
            if (task.step >= task.total) task.done = true;
          }
          await botAPI('PUT', `/api/bot/v1/kv/task:${taskId}`, { value: task });
          if (ws.readyState === WebSocket.OPEN) {
            ws.send(JSON.stringify({
              action: 'update_card',
              echo: `upd_${Date.now()}`,
              message_id: pkt.message_id,
              card: buildTaskCard(
                task,
                task.done
                  ? `${task.last_actor} 已将任务标记为完成`
                  : `${task.last_actor} 推进进度至 ${task.step}/${task.total}`,
              ),
            }));
          }
        } catch (err) {
          console.error('[BotWS] card.action failed:', err.message);
        }
      });
    }
  });

  ws.addEventListener('close', async (ev) => {
    if (pingTimer) clearInterval(pingTimer);
    if (!opened) {
      // Check if token was rejected/disabled to avoid infinite tight reconnect loop
      try {
        await botAPI('GET', '/api/bot/v1/me');
      } catch (err) {
        if (/401|无效|停用/.test(String(err.message))) {
          console.error('[BotWS] Bot Token 无效或已停用，停止重连:', err.message);
          process.exit(1);
        }
      }
    }
    const delayMs = Math.min(30_000, 3000 * Math.pow(2, Math.min(reconnectAttempt, 4)));
    reconnectAttempt += 1;
    console.log(`[BotWS] Disconnected (code=${ev.code}), retrying in ${Math.round(delayMs / 1000)}s...`);
    setTimeout(connect, delayMs);
  });

  ws.addEventListener('error', (err) => {
    console.error('[BotWS] Error:', err.message || err);
  });
}

connect();
