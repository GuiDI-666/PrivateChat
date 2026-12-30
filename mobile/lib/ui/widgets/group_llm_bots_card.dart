import 'package:material_ui/material_ui.dart';
import '../../core/theme.dart';
import '../../models/models.dart';
import '../../state/app_state.dart';
import 'avatar_widget.dart';
import 'common_widgets.dart';

class _LLMPreset {
  final String label;
  final String provider;
  final String baseUrl;
  final String model;
  final String triggerPrefix;
  final String botName;

  const _LLMPreset({
    required this.label,
    required this.provider,
    required this.baseUrl,
    required this.model,
    required this.triggerPrefix,
    required this.botName,
  });
}

const _kLLMPresets = <_LLMPreset>[
  _LLMPreset(
    label: 'DeepSeek',
    provider: 'openai_compat',
    baseUrl: 'https://api.deepseek.com/v1',
    model: 'deepseek-chat',
    triggerPrefix: '/ds',
    botName: 'DeepSeek 助手',
  ),
  _LLMPreset(
    label: '通义千问',
    provider: 'openai_compat',
    baseUrl: 'https://dashscope.aliyuncs.com/compatible-mode/v1',
    model: 'qwen-plus',
    triggerPrefix: '/qwen',
    botName: '千问助手',
  ),
  _LLMPreset(
    label: '智谱 GLM',
    provider: 'openai_compat',
    baseUrl: 'https://open.bigmodel.cn/api/paas/v4',
    model: 'glm-4-flash',
    triggerPrefix: '/glm',
    botName: '智谱助手',
  ),
  _LLMPreset(
    label: 'Kimi',
    provider: 'openai_compat',
    baseUrl: 'https://api.moonshot.cn/v1',
    model: 'moonshot-v1-8k',
    triggerPrefix: '/kimi',
    botName: 'Kimi 助手',
  ),
  _LLMPreset(
    label: 'OpenAI',
    provider: 'openai_compat',
    baseUrl: 'https://api.openai.com/v1',
    model: 'gpt-4o-mini',
    triggerPrefix: '/ai',
    botName: 'AI 助手',
  ),
  _LLMPreset(
    label: 'Claude',
    provider: 'anthropic',
    baseUrl: 'https://api.anthropic.com',
    model: 'claude-3-5-sonnet-latest',
    triggerPrefix: '/claude',
    botName: 'Claude 助手',
  ),
  _LLMPreset(
    label: 'Gemini',
    provider: 'gemini',
    baseUrl: 'https://generativelanguage.googleapis.com',
    model: 'gemini-2.0-flash',
    triggerPrefix: '/gemini',
    botName: 'Gemini 助手',
  ),
  _LLMPreset(
    label: 'Ollama 本地',
    provider: 'openai_compat',
    baseUrl: 'http://127.0.0.1:11434/v1',
    model: 'qwen2.5:7b',
    triggerPrefix: '/ollama',
    botName: '本地大模型',
  ),
];

String _providerLabel(String provider) {
  switch (provider) {
    case 'anthropic':
      return 'Anthropic Claude';
    case 'gemini':
      return 'Google Gemini';
    default:
      return 'OpenAI 兼容';
  }
}

class GroupLLMBotsCard extends StatelessWidget {
  final GroupInfo group;
  final List<Map<String, dynamic>> llmBots;
  final Future<void> Function() onReload;

  const GroupLLMBotsCard({
    super.key,
    required this.group,
    required this.llmBots,
    required this.onReload,
  });

  Future<void> _openEditor(BuildContext context, {Map<String, dynamic>? editing}) async {
    final app = AppStateScope.of(context);
    final isEdit = editing != null;
    final def = _kLLMPresets.first;

    final nameCtrl = TextEditingController(text: isEdit ? (editing['name'] ?? '').toString() : def.botName);
    final descCtrl = TextEditingController(text: isEdit ? (editing['description'] ?? '').toString() : '');
    final urlCtrl = TextEditingController(text: isEdit ? (editing['base_url'] ?? '').toString() : def.baseUrl);
    final modelCtrl = TextEditingController(text: isEdit ? (editing['model'] ?? '').toString() : def.model);
    final keyCtrl = TextEditingController();
    final sysCtrl = TextEditingController(text: isEdit ? (editing['system_prompt'] ?? '').toString() : '');
    final prefixCtrl = TextEditingController(text: isEdit ? (editing['trigger_prefix'] ?? '').toString() : '/ai');
    final ctxCtrl = TextEditingController(
      text: ((editing?['context_messages'] as num?)?.toInt() ?? 10).toString(),
    );
    final tempCtrl = TextEditingController(
      text: ((editing?['temperature'] as num?)?.toDouble() ?? 0.7).toString(),
    );
    final maxTokCtrl = TextEditingController(
      text: ((editing?['max_tokens'] as num?)?.toInt() ?? 1024).toString(),
    );
    final dailyCtrl = TextEditingController(
      text: ((editing?['daily_limit'] as num?)?.toInt() ?? 200).toString(),
    );
    final rpmCtrl = TextEditingController(
      text: ((editing?['rate_limit_per_min'] as num?)?.toInt() ?? 15).toString(),
    );

    String provider = isEdit ? (editing['provider'] ?? 'openai_compat').toString() : def.provider;
    String triggerMode = isEdit ? (editing['trigger_mode'] ?? 'mention_or_slash').toString() : 'mention_or_slash';
    final hasSavedKey = editing?['has_api_key'] == true;
    final maskedKey = (editing?['api_key_masked'] ?? '').toString();
    final botId = (editing?['bot_id'] as num?)?.toInt() ?? 0;

    bool obscureKey = true;
    bool clearKey = false;
    bool saving = false;
    bool testing = false;
    String? testMsg;
    bool testOk = false;

    try {
      await showDialog<void>(
        context: context,
        builder: (ctx) => StatefulBuilder(
          builder: (ctx, setS) => AlertDialog(
            title: Text(isEdit ? '编辑大模型机器人' : '添加群大模型机器人'),
            content: SizedBox(
              width: 420,
              child: SingleChildScrollView(
                child: Column(
                  mainAxisSize: MainAxisSize.min,
                  crossAxisAlignment: CrossAxisAlignment.stretch,
                  children: [
                    const Text('快捷平台预设', style: TextStyle(fontSize: 12, fontWeight: FontWeight.w600)),
                    const SizedBox(height: 6),
                    Wrap(
                      spacing: 6,
                      runSpacing: 6,
                      children: _kLLMPresets
                          .map(
                            (p) => ActionChip(
                              label: Text(p.label, style: const TextStyle(fontSize: 11.5)),
                              visualDensity: VisualDensity.compact,
                              onPressed: () {
                                setS(() {
                                  provider = p.provider;
                                  urlCtrl.text = p.baseUrl;
                                  modelCtrl.text = p.model;
                                  if (!isEdit) {
                                    nameCtrl.text = p.botName;
                                    prefixCtrl.text = p.triggerPrefix;
                                  }
                                  testMsg = null;
                                });
                              },
                            ),
                          )
                          .toList(),
                    ),
                    const SizedBox(height: 12),
                    TextField(
                      controller: nameCtrl,
                      maxLength: 32,
                      decoration: const InputDecoration(
                        labelText: '机器人名称 *',
                        hintText: '例如：DeepSeek 助手',
                        counterText: '',
                      ),
                    ),
                    const SizedBox(height: 10),
                    DropdownButtonFormField<String>(
                      initialValue: provider,
                      decoration: const InputDecoration(labelText: '接口协议类型'),
                      items: const [
                        DropdownMenuItem(value: 'openai_compat', child: Text('OpenAI 兼容（DeepSeek/千问/智谱/Ollama等）')),
                        DropdownMenuItem(value: 'anthropic', child: Text('Anthropic Claude (/v1/messages)')),
                        DropdownMenuItem(value: 'gemini', child: Text('Google Gemini (generateContent)')),
                      ],
                      onChanged: (v) {
                        if (v != null) setS(() => provider = v);
                      },
                    ),
                    const SizedBox(height: 10),
                    TextField(
                      controller: urlCtrl,
                      keyboardType: TextInputType.url,
                      autocorrect: false,
                      decoration: const InputDecoration(
                        labelText: 'API Base URL *',
                        hintText: 'https://api.deepseek.com/v1',
                      ),
                    ),
                    const SizedBox(height: 10),
                    TextField(
                      controller: modelCtrl,
                      autocorrect: false,
                      decoration: const InputDecoration(
                        labelText: '模型名称 (Model ID) *',
                        hintText: 'deepseek-chat / qwen-plus / gpt-4o-mini',
                      ),
                    ),
                    const SizedBox(height: 10),
                    TextField(
                      controller: keyCtrl,
                      obscureText: obscureKey,
                      autocorrect: false,
                      enableSuggestions: false,
                      onChanged: (v) {
                        if (v.isNotEmpty && clearKey) setS(() => clearKey = false);
                      },
                      decoration: InputDecoration(
                        labelText: 'API Key（加密保存，本地模型可留空）',
                        hintText: hasSavedKey ? '已保存 ($maskedKey)，留空保持不变' : 'sk-...',
                        suffixIcon: IconButton(
                          tooltip: obscureKey ? '显示' : '隐藏',
                          icon: Icon(obscureKey ? Icons.visibility_outlined : Icons.visibility_off_outlined, size: 18),
                          onPressed: () => setS(() => obscureKey = !obscureKey),
                        ),
                      ),
                    ),
                    if (hasSavedKey)
                      CheckboxListTile(
                        contentPadding: EdgeInsets.zero,
                        dense: true,
                        title: const Text('清空已保存的 API Key', style: TextStyle(fontSize: 12)),
                        value: clearKey,
                        onChanged: (v) => setS(() {
                          clearKey = v == true;
                          if (clearKey) keyCtrl.clear();
                        }),
                      ),
                    const SizedBox(height: 8),
                    Row(
                      children: [
                        OutlinedButton.icon(
                          onPressed: testing
                              ? null
                              : () async {
                                  setS(() {
                                    testing = true;
                                    testMsg = null;
                                  });
                                  try {
                                    final res = await app.groupRepo.testLLMBot(group.id, {
                                      'bot_id': botId,
                                      'provider': provider,
                                      'base_url': urlCtrl.text.trim(),
                                      'api_key': keyCtrl.text.trim(),
                                      'model': modelCtrl.text.trim(),
                                      'system_prompt': sysCtrl.text.trim(),
                                    });
                                    final ok = res['ok'] == true;
                                    setS(() {
                                      testOk = ok;
                                      testMsg = ok
                                          ? '连通正常 (${res['latency_ms'] ?? 0}ms)：${res['reply_preview'] ?? 'OK'}'
                                          : (res['error'] ?? '连接测试失败').toString();
                                    });
                                  } catch (e) {
                                    setS(() {
                                      testOk = false;
                                      testMsg = e.toString();
                                    });
                                  } finally {
                                    setS(() => testing = false);
                                  }
                                },
                          icon: const Icon(Icons.cable_rounded, size: 16),
                          label: Text(testing ? '测试中…' : '测试连通性'),
                        ),
                      ],
                    ),
                    if (testMsg != null) ...[
                      const SizedBox(height: 6),
                      Text(
                        testMsg!,
                        style: TextStyle(
                          fontSize: 11.5,
                          color: testOk ? AppTheme.brand : AppTheme.danger,
                        ),
                      ),
                    ],
                    const SizedBox(height: 12),
                    TextField(
                      controller: descCtrl,
                      maxLength: 200,
                      decoration: const InputDecoration(
                        labelText: '简介说明（选填）',
                        hintText: '群内答疑、翻译与总结助手',
                        counterText: '',
                      ),
                    ),
                    const SizedBox(height: 10),
                    TextField(
                      controller: sysCtrl,
                      maxLines: 3,
                      maxLength: 4000,
                      decoration: const InputDecoration(
                        labelText: '系统提示词（System Prompt）',
                        hintText: '留空使用默认简体中文群聊助手提示词',
                      ),
                    ),
                    const SizedBox(height: 10),
                    DropdownButtonFormField<String>(
                      initialValue: triggerMode,
                      decoration: const InputDecoration(labelText: '群聊触发方式'),
                      items: const [
                        DropdownMenuItem(value: 'mention_or_slash', child: Text('@机器人 / 引用回复 / 指令前缀')),
                        DropdownMenuItem(value: 'slash_only', child: Text('仅指令前缀触发')),
                        DropdownMenuItem(value: 'all', child: Text('响应群内全部文本消息')),
                      ],
                      onChanged: (v) {
                        if (v != null) setS(() => triggerMode = v);
                      },
                    ),
                    const SizedBox(height: 10),
                    TextField(
                      controller: prefixCtrl,
                      autocorrect: false,
                      decoration: const InputDecoration(
                        labelText: '快捷触发指令前缀（选填）',
                        hintText: '/ai',
                      ),
                    ),
                    const SizedBox(height: 10),
                    Row(
                      children: [
                        Expanded(
                          child: TextField(
                            controller: ctxCtrl,
                            keyboardType: TextInputType.number,
                            decoration: const InputDecoration(labelText: '上下文(0-30)'),
                          ),
                        ),
                        const SizedBox(width: 8),
                        Expanded(
                          child: TextField(
                            controller: tempCtrl,
                            keyboardType: const TextInputType.numberWithOptions(decimal: true),
                            decoration: const InputDecoration(labelText: 'Temp(0-2)'),
                          ),
                        ),
                        const SizedBox(width: 8),
                        Expanded(
                          child: TextField(
                            controller: maxTokCtrl,
                            keyboardType: TextInputType.number,
                            decoration: const InputDecoration(labelText: 'MaxTokens'),
                          ),
                        ),
                      ],
                    ),
                    const SizedBox(height: 10),
                    Row(
                      children: [
                        Expanded(
                          child: TextField(
                            controller: dailyCtrl,
                            keyboardType: TextInputType.number,
                            decoration: const InputDecoration(labelText: '每日限额(0不限)'),
                          ),
                        ),
                        const SizedBox(width: 8),
                        Expanded(
                          child: TextField(
                            controller: rpmCtrl,
                            keyboardType: TextInputType.number,
                            decoration: const InputDecoration(labelText: '每分限流(1-60)'),
                          ),
                        ),
                      ],
                    ),
                  ],
                ),
              ),
            ),
            actions: [
              TextButton(
                onPressed: saving ? null : () => Navigator.of(ctx).pop(),
                child: const Text('取消'),
              ),
              FilledButton(
                onPressed: saving
                    ? null
                    : () async {
                        if (nameCtrl.text.trim().isEmpty || modelCtrl.text.trim().isEmpty) {
                          app.showToast('请填写机器人名称与模型名称');
                          return;
                        }
                        setS(() => saving = true);
                        try {
                          final payload = <String, dynamic>{
                            'name': nameCtrl.text.trim(),
                            'description': descCtrl.text.trim(),
                            'provider': provider,
                            'base_url': urlCtrl.text.trim(),
                            'model': modelCtrl.text.trim(),
                            'system_prompt': sysCtrl.text.trim(),
                            'trigger_mode': triggerMode,
                            'trigger_prefix': prefixCtrl.text.trim(),
                            'context_messages': int.tryParse(ctxCtrl.text.trim()) ?? 10,
                            'temperature': double.tryParse(tempCtrl.text.trim()) ?? 0.7,
                            'max_tokens': int.tryParse(maxTokCtrl.text.trim()) ?? 1024,
                            'daily_limit': int.tryParse(dailyCtrl.text.trim()) ?? 200,
                            'rate_limit_per_min': int.tryParse(rpmCtrl.text.trim()) ?? 15,
                          };
                          if (isEdit) {
                            if (clearKey) {
                              payload['clear_api_key'] = true;
                            } else if (keyCtrl.text.trim().isNotEmpty) {
                              payload['api_key'] = keyCtrl.text.trim();
                            }
                            await app.groupRepo.updateLLMBot(group.id, botId, payload);
                            app.showToast('大模型机器人配置已更新');
                          } else {
                            payload['api_key'] = keyCtrl.text.trim();
                            await app.groupRepo.createLLMBot(group.id, payload);
                            app.showToast('已添加群大模型机器人');
                          }
                          if (ctx.mounted) Navigator.of(ctx).pop();
                          await onReload();
                        } catch (e) {
                          app.showToast(e.toString());
                        } finally {
                          if (ctx.mounted) setS(() => saving = false);
                        }
                      },
                child: Text(saving ? '保存中…' : (isEdit ? '保存' : '添加')),
              ),
            ],
          ),
        ),
      );
    } finally {
      nameCtrl.dispose();
      descCtrl.dispose();
      urlCtrl.dispose();
      modelCtrl.dispose();
      keyCtrl.dispose();
      sysCtrl.dispose();
      prefixCtrl.dispose();
      ctxCtrl.dispose();
      tempCtrl.dispose();
      maxTokCtrl.dispose();
      dailyCtrl.dispose();
      rpmCtrl.dispose();
    }
  }

  @override
  Widget build(BuildContext context) {
    final app = AppStateScope.of(context);
    if (!group.isOwner && llmBots.isEmpty) {
      return const SizedBox.shrink();
    }

    return Card(
      child: Padding(
        padding: const EdgeInsets.all(14),
        child: Column(
          crossAxisAlignment: CrossAxisAlignment.start,
          children: [
            Row(
              children: [
                const Icon(Icons.smart_toy_outlined, size: 18, color: AppTheme.brand),
                const SizedBox(width: 8),
                Expanded(
                  child: Text(
                    '群大模型聊天机器人${llmBots.isNotEmpty ? ' (${llmBots.length})' : ''}',
                    style: const TextStyle(fontSize: 15, fontWeight: FontWeight.w700),
                  ),
                ),
                if (group.isOwner)
                  FilledButton.tonalIcon(
                    onPressed: () => _openEditor(context),
                    icon: const Icon(Icons.add_rounded, size: 16),
                    label: const Text('添加'),
                    style: FilledButton.styleFrom(
                      visualDensity: VisualDensity.compact,
                      padding: const EdgeInsets.symmetric(horizontal: 10, vertical: 4),
                    ),
                  ),
              ],
            ),
            const SizedBox(height: 6),
            Text(
              group.isOwner
                  ? '群主可接入 OpenAI 兼容 / Claude / Gemini / Ollama 大模型，API Key 加密存储，群成员可通过 @机器人、回复或指令前缀对话。'
                  : '本群已启用大模型聊天助手，可在群聊中 @机器人、回复其消息或使用触发指令提问。',
              style: const TextStyle(fontSize: 12, color: Colors.grey, height: 1.4),
            ),
            const SizedBox(height: 10),
            if (llmBots.isEmpty)
              Container(
                width: double.infinity,
                padding: const EdgeInsets.all(12),
                decoration: BoxDecoration(
                  borderRadius: BorderRadius.circular(10),
                  border: Border.all(color: Colors.grey.withValues(alpha: 0.25)),
                ),
                child: const Text(
                  '尚未接入大模型机器人，点击右上角「添加」即可配置。',
                  textAlign: TextAlign.center,
                  style: TextStyle(fontSize: 12, color: Colors.grey),
                ),
              )
            else
              ...llmBots.map((item) {
                final bid = (item['bot_id'] as num?)?.toInt() ?? 0;
                final name = (item['name'] ?? 'AI 助手').toString();
                final avatar = (item['avatar_url'] ?? '').toString();
                final model = (item['model'] ?? '').toString();
                final provider = (item['provider'] ?? 'openai_compat').toString();
                final prefix = (item['trigger_prefix'] ?? '').toString();
                final enabled = item['enabled'] == true;
                final usedToday = (item['used_today'] as num?)?.toInt() ?? 0;
                final dailyLimit = (item['daily_limit'] as num?)?.toInt() ?? 0;
                final masked = (item['api_key_masked'] ?? '').toString();
                final lastErr = (item['last_error'] ?? '').toString();

                return Container(
                  margin: const EdgeInsets.only(bottom: 8),
                  padding: const EdgeInsets.all(10),
                  decoration: BoxDecoration(
                    borderRadius: BorderRadius.circular(10),
                    border: Border.all(color: Colors.grey.withValues(alpha: 0.2)),
                  ),
                  child: Column(
                    crossAxisAlignment: CrossAxisAlignment.start,
                    children: [
                      Row(
                        children: [
                          AvatarWidget(
                            name: name,
                            url: avatar,
                            size: 36,
                            seed: 'bot-$bid',
                            isBot: true,
                          ),
                          const SizedBox(width: 10),
                          Expanded(
                            child: Column(
                              crossAxisAlignment: CrossAxisAlignment.start,
                              children: [
                                Wrap(
                                  spacing: 6,
                                  crossAxisAlignment: WrapCrossAlignment.center,
                                  children: [
                                    Text(name, style: const TextStyle(fontWeight: FontWeight.w700, fontSize: 13.5)),
                                    Container(
                                      padding: const EdgeInsets.symmetric(horizontal: 6, vertical: 1),
                                      decoration: BoxDecoration(
                                        color: AppTheme.brand.withValues(alpha: 0.12),
                                        borderRadius: BorderRadius.circular(4),
                                      ),
                                      child: Text(
                                        model,
                                        style: const TextStyle(
                                          fontSize: 10.5,
                                          fontFamily: 'monospace',
                                          color: AppTheme.brand,
                                        ),
                                      ),
                                    ),
                                  ],
                                ),
                                const SizedBox(height: 2),
                                Text(
                                  '${_providerLabel(provider)}${prefix.isNotEmpty ? ' · $prefix' : ''} · 今日 $usedToday${dailyLimit > 0 ? '/$dailyLimit' : ' 次'}',
                                  style: const TextStyle(fontSize: 11.5, color: Colors.grey),
                                ),
                              ],
                            ),
                          ),
                          if (group.isOwner) ...[
                            Switch(
                              value: enabled,
                              onChanged: (v) async {
                                try {
                                  await app.groupRepo.updateLLMBot(group.id, bid, {'enabled': v});
                                  await onReload();
                                } catch (e) {
                                  app.showToast(e.toString());
                                }
                              },
                            ),
                            IconButton(
                              tooltip: '编辑',
                              icon: const Icon(Icons.edit_outlined, size: 18),
                              onPressed: () => _openEditor(context, editing: item),
                            ),
                            IconButton(
                              tooltip: '删除',
                              icon: const Icon(Icons.delete_outline, size: 18, color: AppTheme.danger),
                              onPressed: () async {
                                final ok = await showConfirmDialog(
                                  context,
                                  title: '移除大模型机器人',
                                  message: '确定删除「$name」及其已加密保存的 API 配置？',
                                  confirmText: '确认删除',
                                  danger: true,
                                );
                                if (!ok) return;
                                try {
                                  await app.groupRepo.deleteLLMBot(group.id, bid);
                                  app.showToast('已移除大模型机器人');
                                  await onReload();
                                } catch (e) {
                                  app.showToast(e.toString());
                                }
                              },
                            ),
                          ],
                        ],
                      ),
                      const SizedBox(height: 4),
                      Text(
                        '触发：@$name${prefix.isNotEmpty ? ' 或 $prefix' : ''}${group.isOwner && masked.isNotEmpty ? ' · Key: $masked' : ''}',
                        style: const TextStyle(fontSize: 11.5, color: Colors.grey),
                      ),
                      if (group.isOwner && lastErr.isNotEmpty) ...[
                        const SizedBox(height: 4),
                        Text(
                          '最近异常：$lastErr',
                          style: const TextStyle(fontSize: 11, color: Colors.orange),
                        ),
                      ],
                    ],
                  ),
                );
              }),
          ],
        ),
      ),
    );
  }
}
