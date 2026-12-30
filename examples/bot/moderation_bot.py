#!/usr/bin/env python3
"""
PrivateChat 开放平台机器人示例（Python 3 · 零依赖 Webhook 模式）

定位说明：
互动卡片是开放平台提供给开发者的通用 UI 原语，用于快速搭建聊天软件原生之外的扩展业务功能，
而非重复包装软件已有能力。本示例演示 4 个典型开发者场景：
1. /team   -> 组队开黑报名进度卡（badges + progress 进度条 + Bot KV 状态存储 + 实时刷新）
2. /reward -> 管理员选人赏罚积分单（member_select 精确指定目标成员 + number + textarea + checkbox + 统一积分 API）
3. 违禁词自动拦截（group.message 自动撤回 + Bot KV 累计警告 + 管理员风控处置确认单）
4. 入群审批流（join_request.created 自动推送入群审批确认卡）

运行方式：
  PC_SERVER=http://127.0.0.1:8090 \
  PC_BOT_TOKEN=你的BotToken \
  PC_BOT_SECRET=你的WebhookSecret \
  BOT_PORT=18999 \
  python3 examples/bot/moderation_bot.py
"""

from collections import deque
import hashlib
import hmac
import json
import os
import threading
import time
import urllib.error
import urllib.request
from http.server import BaseHTTPRequestHandler, ThreadingHTTPServer

SERVER = os.environ.get("PC_SERVER", "http://127.0.0.1:8090").rstrip("/")
BOT_TOKEN = os.environ.get("PC_BOT_TOKEN", "")
BOT_SECRET = os.environ.get("PC_BOT_SECRET", "")
ALLOW_UNSIGNED_DEV = os.environ.get("ALLOW_UNSIGNED_DEV", "") in ("1", "true", "TRUE")
LISTEN_HOST = os.environ.get("BOT_HOST", "127.0.0.1")
LISTEN_PORT = int(os.environ.get("BOT_PORT", "9100"))
BANNED_WORDS = [w.strip() for w in os.environ.get("BANNED_WORDS", "加vx,刷单,代充诈骗").split(",") if w.strip()]

_STATE_LOCK = threading.Lock()
_SEEN_DELIVERIES_SET = set()
_SEEN_DELIVERIES_Q = deque()
_MAX_SEEN_DELIVERIES = 1000


def mark_delivery_seen(delivery_id: str) -> bool:
    """Returns True if this delivery_id was already processed (idempotency guard against retries/replays)."""
    if not delivery_id:
        return False
    with _STATE_LOCK:
        if delivery_id in _SEEN_DELIVERIES_SET:
            return True
        _SEEN_DELIVERIES_SET.add(delivery_id)
        _SEEN_DELIVERIES_Q.append(delivery_id)
        while len(_SEEN_DELIVERIES_Q) > _MAX_SEEN_DELIVERIES:
            old = _SEEN_DELIVERIES_Q.popleft()
            _SEEN_DELIVERIES_SET.discard(old)
        return False


def api_call(method: str, path: str, payload=None):
    data = json.dumps(payload).encode("utf-8") if payload is not None else None
    req = urllib.request.Request(
        f"{SERVER}{path}",
        data=data,
        method=method,
        headers={
            "Authorization": f"Bearer {BOT_TOKEN}",
            "Content-Type": "application/json",
        },
    )
    try:
        with urllib.request.urlopen(req, timeout=8) as resp:
            raw = resp.read().decode("utf-8")
            return resp.status, json.loads(raw) if raw else {}
    except urllib.error.HTTPError as exc:
        raw = exc.read().decode("utf-8", errors="ignore")
        try:
            return exc.code, json.loads(raw)
        except Exception:
            return exc.code, {"raw": raw}


def verify_signature(headers, raw_body: bytes) -> bool:
    if not BOT_SECRET:
        return ALLOW_UNSIGNED_DEV
    ts_str = headers.get("X-PrivateChat-Timestamp", "")
    sig_v2 = headers.get("X-PrivateChat-Signature-V2", "")
    if ts_str and sig_v2.startswith("sha256="):
        try:
            if abs(time.time() - int(ts_str)) > 300:
                return False
        except ValueError:
            return False
        expected = hmac.new(
            BOT_SECRET.encode("utf-8"),
            ts_str.encode("utf-8") + b"." + raw_body,
            hashlib.sha256,
        ).hexdigest()
        return hmac.compare_digest(expected, sig_v2[7:])
    sig_v1 = headers.get("X-PrivateChat-Signature", "")
    if sig_v1.startswith("sha256="):
        expected = hmac.new(BOT_SECRET.encode("utf-8"), raw_body, hashlib.sha256).hexdigest()
        return hmac.compare_digest(expected, sig_v1[7:])
    return False


def bump_user_warn_count(user_id: int) -> int:
    key = f"warn:u_{user_id}"
    st, cur = api_call("GET", f"/api/bot/v1/kv/{key}")
    count = int(cur.get("value", {}).get("count", 0)) if st == 200 else 0
    count += 1
    api_call("PUT", f"/api/bot/v1/kv/{key}", {"value": {"count": count, "updated_at": int(time.time())}})
    return count


def build_team_card(lobby: dict, status_text: str = "") -> dict:
    title = lobby.get("title") or "周末排位开黑车队"
    max_slots = int(lobby.get("max_slots", 5))
    members = lobby.get("members") or []
    locked = bool(lobby.get("locked"))
    cnt = len(members)
    remain = max(0, max_slots - cnt)
    roster = "、".join(f"{m['name']}({m.get('role', '竞速')})" for m in members) if members else "暂无报名成员，点击下方上车！"
    badges = [
        {"text": "已发车锁定" if locked else ("已满员" if remain == 0 else "招募中"), "tone": "success" if locked else ("info" if remain == 0 else "brand")},
        {"text": f"{cnt}/{max_slots} 人", "tone": "warn" if remain > 0 and not locked else "success"},
    ]
    return {
        "title": title,
        "subtitle": "由外部机器人结合 Bot KV 与进度条原语驱动 · 支持实时报名与退队",
        "theme": "success" if locked else "brand",
        "header_tag": "组队插件",
        "badges": badges,
        "markdown": "选择擅长位置后点击 **我要上车**，名单将持久化保存在当前机器人的 Bot KV 中并实时更新进度条。",
        "progress": {
            "label": "车队满员进度",
            "value": cnt,
            "max": max_slots,
            "tone": "success" if cnt >= max_slots else "brand",
            "show_percent": True,
        },
        "fields": [
            {"label": "发起人", "value": lobby.get("host_name", "群成员"), "short": True},
            {"label": "剩余空位", "value": f"{remain} 位" if not locked else "已结束", "short": True},
            {"label": "当前上车名单", "value": roster, "short": False},
        ],
        "inputs": [] if locked else [
            {
                "name": "role",
                "label": "选择擅长位置",
                "type": "select",
                "default_value": "竞速主跑",
                "options": [
                    {"label": "竞速主跑", "value": "竞速主跑"},
                    {"label": "道具辅助", "value": "道具辅助"},
                    {"label": "全能替补", "value": "全能替补"},
                ],
            },
        ],
        "actions": [] if locked else [
            {"id": "team_join", "label": "我要上车", "style": "primary", "type": "callback", "value": lobby.get("id", "default"), "disabled": cnt >= max_slots},
            {"id": "team_leave", "label": "取消报名", "style": "default", "type": "callback", "value": lobby.get("id", "default")},
            {"id": "team_lock", "label": "管理员锁定发车", "style": "success", "type": "callback", "value": lobby.get("id", "default"), "role_limit": "admin", "confirm": "确认锁定车队名单并结束报名？"},
        ],
        "status_text": status_text,
        "disabled": locked,
        "footer": "开放平台示例：Bot KV + badges + progress + card.action",
    }


def build_reward_card(status_text: str = "", last_summary: str = "") -> dict:
    fields = [{"label": "账本模式", "value": "统一群积分账本（与每日签到共用）", "short": False}]
    if last_summary:
        fields.append({"label": "最近一笔执行", "value": last_summary, "short": False})
    return {
        "title": "管理员选人赏罚积分单",
        "subtitle": "通过 member_select 精确指定目标成员，调用 Points Open API v1 实时入账",
        "theme": "info",
        "header_tag": "积分赏罚",
        "badges": [
            {"text": "统一积分账本", "tone": "info"},
            {"text": "仅管理员操作", "tone": "warn"},
        ],
        "markdown": "请选择**目标群成员**并填写变动分值（正数奖励、负数扣除），支持防扣负校验与群内播报。",
        "fields": fields,
        "inputs": [
            {"name": "target_uid", "label": "目标群成员（必填）", "type": "member_select", "placeholder": "选择接收积分变动的群成员…", "required": True},
            {"name": "delta", "label": "积分变动值（-500 ~ 500）", "type": "number", "default_value": "20", "min": -500, "max": 500, "step": 5, "required": True},
            {"name": "reason", "label": "赏罚事由", "type": "textarea", "placeholder": "例如：周末水友赛冠军奖励 / 帮助新人解答", "max_length": 120, "required": True},
            {"name": "notify", "label": "执行后在群聊发送系统播报", "type": "checkbox", "default_value": "true"},
        ],
        "actions": [
            {"id": "reward_apply", "label": "确认执行赏罚", "style": "primary", "type": "callback", "value": "apply", "role_limit": "admin", "confirm": "确认对所选成员执行本次积分变动？"},
        ],
        "status_text": status_text,
        "footer": "接口：POST /api/bot/v1/points/{target_user_id}/adjust",
    }


class BotWebhookHandler(BaseHTTPRequestHandler):
    def _send_json(self, code: int, obj: dict):
        body = json.dumps(obj, ensure_ascii=False).encode("utf-8")
        self.send_response(code)
        self.send_header("Content-Type", "application/json; charset=utf-8")
        self.send_header("Content-Length", str(len(body)))
        self.end_headers()
        self.wfile.write(body)

    def do_POST(self):
        length = int(self.headers.get("Content-Length", "0"))
        raw = self.rfile.read(min(length, 256 * 1024))
        if not verify_signature(self.headers, raw):
            self._send_json(401, {"error": "invalid signature"})
            return
        try:
            event = json.loads(raw.decode("utf-8"))
        except Exception:
            self._send_json(400, {"error": "bad json"})
            return

        ev_name = event.get("event", "")
        delivery_id = (self.headers.get("X-PrivateChat-Delivery") or event.get("delivery_id") or "").strip()
        if ev_name == "bot.ping":
            self._send_json(200, {"ok": True, "pong": True, "ts": int(time.time())})
            return

        if ev_name != "card.action" and mark_delivery_seen(delivery_id):
            self._send_json(200, {"ok": True, "deduplicated": True})
            return

        if ev_name == "join_request.created":
            self._handle_join_request(event)
            self._send_json(200, {"ok": True})
            return

        if ev_name == "group.message":
            self._handle_message(event)
            self._send_json(200, {"ok": True})
            return

        if ev_name == "card.action":
            reply = self._handle_card_action(event, delivery_id)
            self._send_json(200, reply)
            return

        self._send_json(200, {"ok": True})

    def _handle_join_request(self, ev: dict):
        st, data = api_call("GET", "/api/bot/v1/join_requests")
        req_id = 0
        if st == 200:
            for r in data.get("requests", []):
                if r.get("user_id") == ev.get("applicant_id"):
                    req_id = r.get("id", 0)
                    break
        if not req_id:
            return
        applicant = ev.get("applicant_name", "新用户")
        reason = ev.get("reason") or "未填写理由"
        api_call("POST", "/api/bot/v1/send_card", {
            "title": "收到新的入群申请",
            "subtitle": "管理员可直接在卡片内一键审批",
            "theme": "info",
            "header_tag": "入群审核",
            "fields": [
                {"label": "申请人", "value": applicant, "short": True},
                {"label": "申请编号", "value": f"#{req_id}", "short": True},
                {"label": "申请理由", "value": reason, "short": False},
            ],
            "actions": [
                {"id": "join_approve", "label": "同意入群", "style": "success", "type": "callback", "value": f"{req_id}:{applicant}", "role_limit": "admin"},
                {"id": "join_reject", "label": "拒绝申请", "style": "danger", "type": "callback", "value": f"{req_id}:{applicant}", "role_limit": "admin", "confirm": f"确认拒绝 {applicant} 的入群申请？"},
            ],
            "footer": "仅群主/管理员可操作",
        })

    def _handle_message(self, ev: dict):
        if ev.get("kind") != "text":
            return
        body = (ev.get("body") or "").strip()
        cmd = (ev.get("command") or "").strip().lower()
        args = (ev.get("args") or "").strip()
        sender_id = int(ev.get("sender_id", 0))
        sender_name = ev.get("sender_name", "成员")
        msg_id = int(ev.get("message_id", 0))

        # 场景 1：/team [主题] -> 组队报名进度卡片（Bot KV 持久化）
        if cmd == "/team" or body.startswith("/team"):
            lobby_id = f"lobby_{int(time.time())}"
            lobby = {
                "id": lobby_id,
                "title": args or "周末排位开黑车队",
                "host_id": sender_id,
                "host_name": sender_name,
                "max_slots": 5,
                "locked": False,
                "members": [{"id": sender_id, "name": sender_name, "role": "队长"}],
            }
            api_call("PUT", f"/api/bot/v1/kv/team:{lobby_id}", {"value": lobby})
            api_call("POST", "/api/bot/v1/send_card", build_team_card(lobby))
            return

        # 场景 2：/reward -> 管理员选人赏罚积分单（member_select 指定真实目标成员）
        if cmd == "/reward" or body == "/reward":
            api_call("POST", "/api/bot/v1/send_card", build_reward_card())
            return

        # 场景 3：自动关键词风控撤回 + 处置确认单
        hit = next((w for w in BANNED_WORDS if w in body.lower()), None)
        if not hit:
            return
        api_call("POST", "/api/bot/v1/recall_msg", {"message_id": msg_id})
        warns = bump_user_warn_count(sender_id)
        api_call("POST", "/api/bot/v1/send_card", {
            "title": "已拦截疑似违规消息",
            "subtitle": f"命中风控关键词：{hit}",
            "theme": "warn",
            "header_tag": "自动风控",
            "badges": [{"text": f"累计第 {warns} 次警告", "tone": "danger"}],
            "fields": [
                {"label": "触发成员", "value": f"{sender_name} (UID:{sender_id})", "short": True},
                {"label": "处置动作", "value": "原消息已自动撤回", "short": True},
            ],
            "inputs": [
                {
                    "name": "mute_mins",
                    "label": "追加禁言时长",
                    "type": "select",
                    "default_value": "10",
                    "options": [
                        {"label": "仅警告不禁言", "value": "0"},
                        {"label": "禁言 10 分钟", "value": "10"},
                        {"label": "禁言 1 小时", "value": "60"},
                        {"label": "禁言 1 天", "value": "1440"},
                    ],
                },
                {"name": "remark", "label": "处置备注（选填）", "type": "text", "placeholder": "如：二次发广告"},
            ],
            "actions": [
                {"id": "mod_mute", "label": "执行禁言并结单", "style": "danger", "type": "callback", "value": f"{sender_id}:{sender_name}", "role_limit": "admin", "confirm": f"确认对 {sender_name} 执行禁言处置？"},
                {"id": "mod_dismiss", "label": "忽略并结单", "style": "default", "type": "callback", "value": f"{sender_id}:{sender_name}", "role_limit": "admin"},
            ],
            "footer": "仅群主/管理员可操作 · 严禁对管理员生效",
        })

    def _handle_card_action(self, ev: dict, delivery_id: str = "") -> dict:
        action_id = ev.get("action_id", "")
        val = ev.get("action_value", "")
        inputs = ev.get("inputs") or {}
        actor = ev.get("actor_name", "成员")
        actor_id = int((ev.get("user") or {}).get("id", 0))

        # 组队报名进度卡回调（加锁防止并发点击覆盖 KV 名单）
        if action_id in ("team_join", "team_leave", "team_lock"):
            kv_key = f"team:{val or 'default'}"
            with _STATE_LOCK:
                st, cur = api_call("GET", f"/api/bot/v1/kv/{kv_key}")
                lobby = cur.get("value") if st == 200 and isinstance(cur.get("value"), dict) else {
                    "id": val or "default",
                    "title": "周末排位开黑车队",
                    "host_name": actor,
                    "max_slots": 5,
                    "locked": False,
                    "members": [],
                }
                members = list(lobby.get("members") or [])
                if action_id == "team_join":
                    if any(int(m.get("id", 0)) == actor_id for m in members):
                        return {"toast": "你已经在车队名单里啦！"}
                    if len(members) >= int(lobby.get("max_slots", 5)):
                        return {"toast": "车队已满员，下次赶早哦"}
                    members.append({"id": actor_id, "name": actor, "role": inputs.get("role") or "竞速主跑"})
                    lobby["members"] = members
                    api_call("PUT", f"/api/bot/v1/kv/{kv_key}", {"value": lobby})
                    return {
                        "toast": f"上车成功！当前 {len(members)}/{lobby['max_slots']} 人",
                        "card": build_team_card(lobby, f"{actor} 加入了车队（{inputs.get('role') or '竞速主跑'}）"),
                    }
                if action_id == "team_leave":
                    next_members = [m for m in members if int(m.get("id", 0)) != actor_id]
                    if len(next_members) == len(members):
                        return {"toast": "你尚未报名该车队"}
                    lobby["members"] = next_members
                    api_call("PUT", f"/api/bot/v1/kv/{kv_key}", {"value": lobby})
                    return {
                        "toast": "已取消报名",
                        "card": build_team_card(lobby, f"{actor} 退出了车队报名"),
                    }
                lobby["locked"] = True
                api_call("PUT", f"/api/bot/v1/kv/{kv_key}", {"value": lobby})
                return {
                    "toast": "车队已锁定发车",
                    "card": build_team_card(lobby, f"管理员 {actor} 已锁定名单并宣布发车"),
                }

        # 管理员选人赏罚积分卡回调（携带基于 delivery_id 的幂等键，防止重放/重试重复入账）
        if action_id in ("reward_apply", "pts_submit"):
            target_uid_str = (inputs.get("target_uid") or "").strip()
            if not target_uid_str.isdigit():
                return {"toast": "请先在下拉框中选择目标群成员"}
            target_uid = int(target_uid_str)
            try:
                delta = int(inputs.get("delta") or "0")
            except ValueError:
                return {"toast": "积分变动值必须为整数"}
            if delta == 0:
                return {"toast": "积分变动值不能为 0"}
            reason = (inputs.get("reason") or "管理员卡片赏罚").strip()
            notify = inputs.get("notify") == "true"
            orig_delivery = (ev.get("replayed_from") or delivery_id or "").strip()
            idem_key = f"card_reward:{orig_delivery}"[:96] if orig_delivery else ""
            st, res = api_call("POST", f"/api/bot/v1/points/{target_uid}/adjust", {
                "delta": delta,
                "reason": reason,
                "allow_negative": False,
                "idempotency_key": idem_key,
                "notify": notify,
            })
            if st == 409:
                return {"toast": "目标成员当前积分不足，无法扣除"}
            if st != 200:
                return {"toast": f"积分调整失败 (HTTP {st})"}
            if res.get("deduplicated"):
                return {"toast": "该笔赏罚记录已入账，幂等防重跳过重复执行"}
            entry = res.get("entry") or {}
            target_name = entry.get("nickname") or f"UID:{target_uid}"
            sign = f"+{delta}" if delta > 0 else str(delta)
            summary = f"{actor} -> {target_name} {sign} 分（余额 {res.get('points')} 分 · {reason}）"
            return {
                "toast": f"已为 {target_name} 调整 {sign} 积分（当前余额 {res.get('points')} 分）",
                "card": build_reward_card(f"执行成功：{summary}", summary),
            }

        # 协议诊断测试卡片回调（来自 /bot-console 或“发协议诊断卡”）
        if action_id in ("test:ping", "test:resolve"):
            note = (inputs.get("remark") or "").strip()
            target = (inputs.get("target_uid") or "").strip()
            if action_id == "test:resolve":
                return {
                    "toast": "Webhook 已确认结单并锁定诊断卡",
                    "card": {
                        "title": "协议诊断卡片（已结单锁定）",
                        "theme": "success",
                        "header_tag": "Webhook 已响应",
                        "status_text": f"管理员 {actor} 结单锁定" + (f" · 备注：{note}" if note else ""),
                        "disabled": True,
                    },
                }
            return {
                "toast": f"Webhook 协议回调正常（收到 inputs: target_uid={target or '无'}, remark={note or '无'}）",
            }

        # 入群审批回调
        if action_id in ("join_approve", "join_reject"):
            req_id_str, _, applicant = val.partition(":")
            accept = action_id == "join_approve"
            st, _ = api_call("POST", f"/api/bot/v1/join_requests/{req_id_str}/handle", {"accept": accept})
            if st != 200:
                return {"toast": f"审批失败 (HTTP {st})"}
            label = "已同意入群" if accept else "已拒绝申请"
            return {
                "toast": f"{label}：{applicant}",
                "card": {
                    "title": f"入群申请（{label}）",
                    "theme": "success" if accept else "neutral",
                    "header_tag": "入群审核",
                    "fields": [{"label": "申请人", "value": applicant, "short": True}, {"label": "审批人", "value": actor, "short": True}],
                    "status_text": f"管理员 {actor} {label}",
                    "disabled": True,
                },
            }

        # 风控拦截处置回调
        if action_id in ("mod_mute", "mod_dismiss"):
            uid_str, _, target_name = val.partition(":")
            if action_id == "mod_mute":
                mins = int(inputs.get("mute_mins", "10") or "0")
                remark = inputs.get("remark", "")
                if mins > 0:
                    st, res = api_call("POST", "/api/bot/v1/mute", {"user_id": int(uid_str), "mute_mins": mins, "reason": remark})
                    if st != 200:
                        return {"toast": res.get("message") or f"禁言失败 (HTTP {st})，未锁定卡片"}
                status = f"管理员 {actor} 已禁言 {target_name} {mins} 分钟" if mins > 0 else f"管理员 {actor} 已口头警告"
            else:
                status = f"管理员 {actor} 已标记误报放行"
            return {
                "toast": "处置已完成",
                "card": {
                    "title": "违规拦截单（已结单）",
                    "theme": "success",
                    "header_tag": "自动风控",
                    "status_text": status,
                    "disabled": True,
                },
            }

        return {"toast": f"Webhook 已收到回调事件：{action_id}"}


if __name__ == "__main__":
    if not BOT_TOKEN:
        print("请先设置环境变量 PC_BOT_TOKEN")
        raise SystemExit(1)
    if not BOT_SECRET and not ALLOW_UNSIGNED_DEV:
        print("请先设置环境变量 PC_BOT_SECRET（仅本地调试可显式设置 ALLOW_UNSIGNED_DEV=1）")
        raise SystemExit(1)
    print(f"[PrivateChat Open Platform Example Bot] Listening on {LISTEN_HOST}:{LISTEN_PORT} -> {SERVER}")
    ThreadingHTTPServer((LISTEN_HOST, LISTEN_PORT), BotWebhookHandler).serve_forever()
