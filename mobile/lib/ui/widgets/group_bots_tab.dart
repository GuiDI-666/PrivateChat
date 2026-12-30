import 'dart:convert';
import 'package:flutter/services.dart';
import 'package:material_ui/material_ui.dart';
import '../../core/theme.dart';
import '../../core/utils.dart';
import '../../models/models.dart';
import '../../state/app_state.dart';
import 'avatar_widget.dart';
import 'common_widgets.dart';

const _kBotPermItems = <(String, String)>[
  ('send_msg', '发消息与互动卡片'),
  ('read_members', '读成员与在线状态'),
  ('mute', '禁言 / 解禁成员'),
  ('kick', '踢人 / 黑名单管理'),
  ('manage_members', '改名片与头衔'),
  ('recall_msg', '撤回违规消息'),
  ('manage_requests', '自动审批入群'),
  ('manage_group', '改群设置/全员禁言'),
  ('manage_announcements', '发布/删除群公告'),
  ('manage_files', '管理群文件'),
  ('upload_temp_media', '上传图片与媒体'),
  ('read_messages', '读近期 24h 消息'),
  ('manage_activities', '签到/投票/抽奖'),
  ('manage_points', '群积分增减与批量发分'),
  ('use_llm', '调用群大模型对话接口（仅群主可授）'),
];

const _kBotEventItems = <(String, String)>[
  ('group.message', '群消息'),
  ('card.action', '互动卡片回调'),
  ('join_request.created', '新入群申请'),
  ('member.joined', '成员入群'),
  ('member.left', '成员退群/被踢'),
  ('message.recalled', '消息撤回'),
  ('file.uploaded', '新群文件'),
  ('announcement.updated', '公告变更'),
  ('points.updated', '群积分变动'),
];

class GroupBotsTab extends StatelessWidget {
  final GroupInfo group;
  final List<Map<String, dynamic>> bots;
  final Future<void> Function() onReload;
  final void Function(String cmd)? onQuickSendCommand;

  const GroupBotsTab({
    super.key,
    required this.group,
    required this.bots,
    required this.onReload,
    this.onQuickSendCommand,
  });

  List<String> _parseStrList(dynamic raw, List<String> fallback) {
    if (raw is String && raw.isNotEmpty) {
      try {
        final d = jsonDecode(raw);
        if (d is List) return d.map((e) => e.toString()).toList();
      } catch (_) {}
    }
    return List<String>.from(fallback);
  }

  Future<void> _showCredsDialog(
    BuildContext context, {
    required String title,
    String? token,
    String? tokenLabel,
    String? secret,
    String? consoleUrl,
  }) async {
    final app = AppStateScope.of(context);
    await showDialog<void>(
      context: context,
      builder: (ctx) => AlertDialog(
        title: Text(title),
        content: SingleChildScrollView(
          child: Column(
            mainAxisSize: MainAxisSize.min,
            crossAxisAlignment: CrossAxisAlignment.stretch,
            children: [
              if (consoleUrl != null && consoleUrl.isNotEmpty) ...[
                const Text('Web 机器人后台地址（纯密钥登录）：', style: TextStyle(fontSize: 12, color: Colors.grey)),
                const SizedBox(height: 4),
                SelectableText(consoleUrl, style: const TextStyle(fontFamily: 'monospace', fontSize: 12)),
                Align(
                  alignment: Alignment.centerRight,
                  child: TextButton.icon(
                    onPressed: () {
                      Clipboard.setData(ClipboardData(text: consoleUrl));
                      app.showToast('已复制 Web 后台地址');
                    },
                    icon: const Icon(Icons.link_rounded, size: 15),
                    label: const Text('复制地址'),
                  ),
                ),
              ],
              if (token != null && token.isNotEmpty) ...[
                Text(tokenLabel ?? 'Bearer Token（仅显示一次）：', style: const TextStyle(fontSize: 12, color: Colors.grey)),
                const SizedBox(height: 4),
                SelectableText(token, style: const TextStyle(fontFamily: 'monospace', fontSize: 12.5, color: AppTheme.brand)),
                Align(
                  alignment: Alignment.centerRight,
                  child: TextButton.icon(
                    onPressed: () {
                      Clipboard.setData(ClipboardData(text: token));
                      app.showToast('已复制密钥');
                    },
                    icon: const Icon(Icons.copy_rounded, size: 15),
                    label: const Text('复制密钥'),
                  ),
                ),
              ],
              if (secret != null && secret.isNotEmpty) ...[
                const Text('Webhook HMAC 签名密钥：', style: TextStyle(fontSize: 12, color: Colors.grey)),
                const SizedBox(height: 4),
                SelectableText(secret, style: const TextStyle(fontFamily: 'monospace', fontSize: 12.5)),
                Align(
                  alignment: Alignment.centerRight,
                  child: TextButton.icon(
                    onPressed: () {
                      Clipboard.setData(ClipboardData(text: secret));
                      app.showToast('已复制签名密钥');
                    },
                    icon: const Icon(Icons.copy_rounded, size: 15),
                    label: const Text('复制 Secret'),
                  ),
                ),
              ],
            ],
          ),
        ),
        actions: [
          FilledButton(onPressed: () => Navigator.pop(ctx), child: const Text('我已保存')),
        ],
      ),
    );
  }

  Future<void> _showBotEditorDialog(BuildContext context, {Map<String, dynamic>? existing}) async {
    final app = AppStateScope.of(context);
    final isBuiltin = existing?['is_builtin'] == true;
    final nameCtrl = TextEditingController(text: (existing?['name'] ?? '').toString());
    final descCtrl = TextEditingController(text: (existing?['description'] ?? '').toString());
    final hookCtrl = TextEditingController(text: (existing?['webhook_url'] ?? '').toString());
    final rateCtrl = TextEditingController(text: (existing?['rate_limit_per_min'] ?? 30).toString());
    String triggerMode = (existing?['trigger_mode'] ?? 'mention_or_slash').toString();
    final selectedPerms = existing != null
        ? _parseStrList(existing['permissions_json'], ['send_msg']).toSet()
        : <String>{'send_msg', 'read_members', 'mute', 'recall_msg'};
    final selectedEvents = existing != null
        ? _parseStrList(existing['events_json'], ['group.message', 'card.action']).toSet()
        : <String>{'group.message', 'card.action', 'join_request.created', 'member.joined'};
    bool busy = false;
    String errMsg = '';
    Map<String, dynamic>? createdResp;

    await showDialog<void>(
      context: context,
      builder: (ctx) => StatefulBuilder(
        builder: (ctx, setDlg) => AlertDialog(
          title: Text(existing == null ? '添加外部群管理机器人' : '编辑机器人'),
          content: SizedBox(
            width: double.maxFinite,
            child: SingleChildScrollView(
              child: Column(
                mainAxisSize: MainAxisSize.min,
                crossAxisAlignment: CrossAxisAlignment.stretch,
                children: [
                  InlineBanner(text: errMsg, isError: true),
                  TextField(controller: nameCtrl, maxLength: 32, decoration: const InputDecoration(labelText: '机器人名称 *')),
                  TextField(controller: descCtrl, maxLength: 200, decoration: const InputDecoration(labelText: '职责说明（选填）')),
                  if (!isBuiltin) ...[
                    const SizedBox(height: 6),
                    TextField(controller: hookCtrl, decoration: const InputDecoration(labelText: 'Webhook URL（可选）')),
                    const SizedBox(height: 8),
                    DropdownButtonFormField<String>(
                      initialValue: triggerMode,
                      decoration: const InputDecoration(labelText: '触发模式'),
                      items: const [
                        DropdownMenuItem(value: 'mention_or_slash', child: Text('@机器人 或 /指令')),
                        DropdownMenuItem(value: 'slash_only', child: Text('仅 /指令')),
                        DropdownMenuItem(value: 'all', child: Text('全群消息（适合反垃圾审核）')),
                      ],
                      onChanged: (v) => setDlg(() => triggerMode = v ?? 'mention_or_slash'),
                    ),
                    const SizedBox(height: 8),
                    TextField(
                      controller: rateCtrl,
                      keyboardType: TextInputType.number,
                      decoration: const InputDecoration(labelText: '限流（次/分钟，1–120）'),
                    ),
                    const SizedBox(height: 10),
                    const Text('API 权限范围（严禁操作群主与管理员）', style: TextStyle(fontSize: 12, fontWeight: FontWeight.w700)),
                    const SizedBox(height: 6),
                    Wrap(
                      spacing: 6,
                      runSpacing: 4,
                      children: _kBotPermItems.map((it) {
                        final on = selectedPerms.contains(it.$1);
                        return FilterChip(
                          label: Text(it.$2, style: const TextStyle(fontSize: 11.5)),
                          selected: on,
                          onSelected: (v) => setDlg(() => v ? selectedPerms.add(it.$1) : selectedPerms.remove(it.$1)),
                        );
                      }).toList(),
                    ),
                    const SizedBox(height: 10),
                    const Text('订阅群事件', style: TextStyle(fontSize: 12, fontWeight: FontWeight.w700)),
                    const SizedBox(height: 6),
                    Wrap(
                      spacing: 6,
                      runSpacing: 4,
                      children: _kBotEventItems.map((it) {
                        final on = selectedEvents.contains(it.$1);
                        return FilterChip(
                          label: Text(it.$2, style: const TextStyle(fontSize: 11.5)),
                          selected: on,
                          onSelected: (v) => setDlg(() => v ? selectedEvents.add(it.$1) : selectedEvents.remove(it.$1)),
                        );
                      }).toList(),
                    ),
                  ],
                ],
              ),
            ),
          ),
          actions: [
            TextButton(onPressed: busy ? null : () => Navigator.pop(ctx), child: const Text('取消')),
            FilledButton(
              onPressed: busy
                  ? null
                  : () async {
                      final name = nameCtrl.text.trim();
                      if (name.isEmpty) {
                        setDlg(() => errMsg = '请输入机器人名称');
                        return;
                      }
                      setDlg(() {
                        busy = true;
                        errMsg = '';
                      });
                      try {
                        final rl = (int.tryParse(rateCtrl.text.trim()) ?? 20).clamp(1, 120);
                        if (existing == null) {
                          createdResp = await app.groupRepo.createBot(group.id, {
                            'name': name,
                            'description': descCtrl.text.trim(),
                            'webhook_url': hookCtrl.text.trim(),
                            'trigger_mode': triggerMode,
                            'rate_limit_per_min': rl,
                            'permissions': selectedPerms.isEmpty ? ['send_msg'] : selectedPerms.toList(),
                            'events': selectedEvents.toList(),
                          });
                        } else {
                          final patch = <String, dynamic>{
                            'name': name,
                            'description': descCtrl.text.trim(),
                          };
                          if (!isBuiltin) {
                            patch['webhook_url'] = hookCtrl.text.trim();
                            patch['trigger_mode'] = triggerMode;
                            patch['rate_limit_per_min'] = rl;
                            patch['permissions'] = selectedPerms.isEmpty ? ['send_msg'] : selectedPerms.toList();
                            patch['events'] = selectedEvents.toList();
                          }
                          await app.groupRepo.updateBot(group.id, (existing['id'] as num).toInt(), patch);
                        }
                        if (ctx.mounted) Navigator.pop(ctx);
                        await onReload();
                      } catch (e) {
                        if (ctx.mounted) {
                          setDlg(() {
                            busy = false;
                            errMsg = e.toString();
                          });
                        }
                      }
                    },
              child: Text(busy ? '保存中…' : '保存'),
            ),
          ],
        ),
      ),
    );

    nameCtrl.dispose();
    descCtrl.dispose();
    hookCtrl.dispose();
    rateCtrl.dispose();

    if (createdResp != null && context.mounted) {
      await _showCredsDialog(
        context,
        title: '机器人创建成功',
        token: (createdResp!['token'] ?? '').toString(),
        secret: (createdResp!['secret'] ?? '').toString(),
      );
    }
  }

  Future<void> _showDeliveriesSheet(BuildContext context, int botId, String botName) async {
    final app = AppStateScope.of(context);
    List<Map<String, dynamic>> logs = [];
    try {
      logs = await app.groupRepo.listBotDeliveries(group.id, botId);
    } catch (e) {
      app.showToast(e.toString());
      return;
    }
    if (!context.mounted) return;
    await showModalBottomSheet<void>(
      context: context,
      useSafeArea: true,
      builder: (ctx) => Padding(
        padding: const EdgeInsets.all(14),
        child: Column(
          crossAxisAlignment: CrossAxisAlignment.stretch,
          children: [
            Text('Webhook 派发日志 · $botName', style: const TextStyle(fontSize: 16, fontWeight: FontWeight.w700)),
            const SizedBox(height: 10),
            Expanded(
              child: logs.isEmpty
                  ? const Center(child: Text('暂无 Webhook 派发记录', style: TextStyle(color: Colors.grey)))
                  : ListView.separated(
                      itemCount: logs.length,
                      separatorBuilder: (_, _) => const Divider(height: 1),
                      itemBuilder: (_, i) {
                        final d = logs[i];
                        final ok = d['success'] == true;
                        final err = (d['error_msg'] ?? '').toString();
                        return ListTile(
                          dense: true,
                          contentPadding: EdgeInsets.zero,
                          leading: Icon(
                            ok ? Icons.check_circle_outline_rounded : Icons.error_outline_rounded,
                            color: ok ? AppTheme.ok : AppTheme.danger,
                            size: 20,
                          ),
                          title: Text('${d['event']} · HTTP ${d['status_code']} (${d['latency_ms']}ms)'),
                          subtitle: Text(
                            '${formatTime((d['created_at'] as num?)?.toInt() ?? 0)}${err.isNotEmpty ? ' · $err' : ''}',
                            style: const TextStyle(fontSize: 11.5),
                          ),
                        );
                      },
                    ),
            ),
          ],
        ),
      ),
    );
  }

  @override
  Widget build(BuildContext context) {
    final app = AppStateScope.of(context);
    return RefreshIndicator(
      onRefresh: onReload,
      child: ListView(
        padding: const EdgeInsets.all(14),
        children: [
          Card(
            child: Padding(
              padding: const EdgeInsets.all(14),
              child: Column(
                crossAxisAlignment: CrossAxisAlignment.start,
                children: [
                  const Row(
                    children: [
                      Icon(Icons.smart_toy_rounded, size: 18, color: AppTheme.brand),
                      SizedBox(width: 6),
                      Text('机器人专属命令', style: TextStyle(fontSize: 14.5, fontWeight: FontWeight.w700)),
                    ],
                  ),
                  const SizedBox(height: 6),
                  const Text(
                    '群签到、群投票、群抽奖与群模块请直接使用各自入口；机器人聚焦群管理、自动审批与互动卡片：',
                    style: TextStyle(fontSize: 12, color: Colors.grey, height: 1.45),
                  ),
                  const SizedBox(height: 10),
                  Wrap(
                    spacing: 8,
                    runSpacing: 6,
                    children: [
                      for (final cmd in const [
                        '/help',
                        '/ping',
                        '/roll 2d6',
                        '/choose 火锅 | 烧烤',
                        '/remind list',
                      ])
                        ActionChip(
                          label: Text(cmd, style: const TextStyle(fontSize: 12)),
                          onPressed: onQuickSendCommand == null ? null : () => onQuickSendCommand!(cmd),
                        ),
                    ],
                  ),
                ],
              ),
            ),
          ),
          const SizedBox(height: 10),
          Row(
            children: [
              Text('本群机器人（${bots.length}）', style: const TextStyle(fontSize: 13.5, fontWeight: FontWeight.w700)),
              const Spacer(),
              if (group.isAdmin) ...[
                IconButton(
                  tooltip: '生成 Web 后台管理密钥',
                  icon: const Icon(Icons.key_rounded, size: 19, color: AppTheme.brand),
                  onPressed: () async {
                    final ok = await showConfirmDialog(
                      context,
                      title: '生成 / 重置 Web 后台管理密钥',
                      message: '将生成新的 /bot-console 管理密钥（pcck_adm_...），旧管理密钥及会话将立即失效。是否继续？',
                      confirmText: '生成密钥',
                    );
                    if (!ok || !context.mounted) return;
                    try {
                      final key = await app.groupRepo.rotateMyBotConsoleKey();
                      if (context.mounted) {
                        await _showCredsDialog(
                          context,
                          title: 'Web 机器人后台管理密钥（仅显示一次）',
                          token: key,
                          tokenLabel: '管理后台访问密钥（/bot-console 登录专用）：',
                          consoleUrl: app.groupRepo.botConsoleUrl,
                        );
                      }
                    } catch (e) {
                      app.showToast(e.toString());
                    }
                  },
                ),
                FilledButton.tonalIcon(
                  onPressed: () => _showBotEditorDialog(context),
                  icon: const Icon(Icons.add_rounded, size: 16),
                  label: const Text('添加外部 Bot', style: TextStyle(fontSize: 12)),
                ),
              ],
            ],
          ),
          const SizedBox(height: 8),
          if (bots.isEmpty)
            const Card(
              child: Padding(
                padding: EdgeInsets.all(14),
                child: Text('暂无机器人', style: TextStyle(color: Colors.grey)),
              ),
            )
          else
            ...bots.map((b) {
              final bid = (b['id'] as num?)?.toInt() ?? 0;
              final name = (b['name'] ?? '群机器人').toString();
              final desc = (b['description'] ?? '').toString();
              final avatarUrl = (b['avatar_url'] ?? '').toString();
              final isBuiltin = b['is_builtin'] == true;
              final enabled = b['enabled'] == true;
              final wsOnline = (b['ws_online'] as num?)?.toInt() ?? 0;
              final hook = (b['webhook_url'] ?? '').toString();
              final secret = (b['secret'] ?? '').toString();

              return Card(
                margin: const EdgeInsets.only(bottom: 8),
                child: Padding(
                  padding: const EdgeInsets.symmetric(horizontal: 12, vertical: 10),
                  child: Column(
                    crossAxisAlignment: CrossAxisAlignment.start,
                    children: [
                      Row(
                        children: [
                          AvatarWidget(name: name, url: avatarUrl, size: 38, seed: 'bot-$bid', isBot: true),
                          const SizedBox(width: 10),
                          Expanded(
                            child: Column(
                              crossAxisAlignment: CrossAxisAlignment.start,
                              children: [
                                Row(
                                  children: [
                                    Flexible(
                                      child: Text(
                                        '$name${isBuiltin ? '（内置）' : ''}',
                                        overflow: TextOverflow.ellipsis,
                                        style: const TextStyle(fontWeight: FontWeight.w700, fontSize: 14),
                                      ),
                                    ),
                                    if (!isBuiltin && wsOnline > 0) ...[
                                      const SizedBox(width: 6),
                                      Container(
                                        padding: const EdgeInsets.symmetric(horizontal: 6, vertical: 1),
                                        decoration: BoxDecoration(
                                          color: AppTheme.ok.withValues(alpha: 0.14),
                                          borderRadius: BorderRadius.circular(10),
                                        ),
                                        child: Text('WS $wsOnline', style: const TextStyle(fontSize: 10, color: AppTheme.ok, fontWeight: FontWeight.w700)),
                                      ),
                                    ],
                                  ],
                                ),
                                Text(
                                  '${enabled ? '已启用' : '已停用'} · 触发：${b['trigger_mode'] ?? 'slash_only'} · 限流 ${b['rate_limit_per_min'] ?? 20}/分',
                                  style: const TextStyle(fontSize: 11.5, color: Colors.grey),
                                ),
                              ],
                            ),
                          ),
                          if (group.isAdmin) ...[
                            Switch(
                              value: enabled,
                              onChanged: (v) async {
                                try {
                                  await app.groupRepo.updateBot(group.id, bid, {'enabled': v});
                                  await onReload();
                                } catch (e) {
                                  app.showToast(e.toString());
                                }
                              },
                            ),
                            PopupMenuButton<String>(
                              onSelected: (act) async {
                                try {
                                  if (act == 'edit') {
                                    await _showBotEditorDialog(context, existing: b);
                                  } else if (act == 'card') {
                                    await app.groupRepo.sendBotTestCard(group.id, bid);
                                    app.showToast('已发送互动测试卡片');
                                  } else if (act == 'test_hook') {
                                    final res = await app.groupRepo.testBotWebhook(group.id, bid);
                                    final d = (res['delivery'] as Map<String, dynamic>?) ?? const {};
                                    app.showToast(d['success'] == true
                                        ? 'Webhook 正常 (HTTP ${d['status_code']} · ${d['latency_ms']}ms)'
                                        : 'Webhook 失败：${d['error_msg'] ?? d['status_code']}');
                                  } else if (act == 'logs') {
                                    await _showDeliveriesSheet(context, bid, name);
                                  } else if (act == 'secret' && secret.isNotEmpty) {
                                    await Clipboard.setData(ClipboardData(text: secret));
                                    app.showToast('已复制 Webhook 签名密钥');
                                  } else if (act == 'rotate') {
                                    final ok = await showConfirmDialog(
                                      context,
                                      title: '重置机器人 Token',
                                      message: '重置后旧 Token 立即失效，确定继续？',
                                      danger: true,
                                    );
                                    if (!ok) return;
                                    final tok = await app.groupRepo.rotateBotToken(group.id, bid);
                                    if (context.mounted) {
                                      await _showCredsDialog(context, title: '$name · 新 API Token', token: tok);
                                    }
                                  } else if (act == 'delete') {
                                    final ok = await showConfirmDialog(
                                      context,
                                      title: '删除机器人',
                                      message: '确定永久删除「$name」？关联 KV 与日志将清空。',
                                      confirmText: '删除',
                                      danger: true,
                                    );
                                    if (!ok) return;
                                    await app.groupRepo.deleteBot(group.id, bid);
                                    app.showToast('机器人已删除');
                                    await onReload();
                                  }
                                } catch (e) {
                                  app.showToast(e.toString());
                                }
                              },
                              itemBuilder: (_) => [
                                const PopupMenuItem(value: 'edit', child: Text('编辑配置')),
                                const PopupMenuItem(value: 'card', child: Text('发送互动测试卡片')),
                                if (!isBuiltin && hook.isNotEmpty)
                                  const PopupMenuItem(value: 'test_hook', child: Text('测试 Webhook 连通')),
                                if (!isBuiltin) const PopupMenuItem(value: 'logs', child: Text('查看派发日志')),
                                if (!isBuiltin && secret.isNotEmpty)
                                  const PopupMenuItem(value: 'secret', child: Text('复制签名 Secret')),
                                if (!isBuiltin) const PopupMenuItem(value: 'rotate', child: Text('重置 API Token')),
                                if (!isBuiltin)
                                  const PopupMenuItem(
                                    value: 'delete',
                                    child: Text('删除机器人', style: TextStyle(color: AppTheme.danger)),
                                  ),
                              ],
                            ),
                          ],
                        ],
                      ),
                      if (desc.isNotEmpty) ...[
                        const SizedBox(height: 6),
                        Text(desc, style: const TextStyle(fontSize: 12, color: Colors.grey)),
                      ],
                    ],
                  ),
                ),
              );
            }),
        ],
      ),
    );
  }
}
