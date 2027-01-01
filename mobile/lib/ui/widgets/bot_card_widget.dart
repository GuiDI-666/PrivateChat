import 'package:cached_network_image/cached_network_image.dart';
import 'package:flutter/services.dart';
import 'package:material_ui/material_ui.dart';
import 'package:url_launcher/url_launcher.dart';
import '../../core/theme.dart';
import '../../models/models.dart';
import '../../state/app_state.dart';
import 'common_widgets.dart';

class BotCardWidget extends StatefulWidget {
  final int groupId;
  final int messageId;
  final Map<String, dynamic> card;
  final bool isGroupAdmin;
  final List<GroupMemberInfo> groupMembers;
  final void Function(String cmd)? onRunCommand;

  const BotCardWidget({
    super.key,
    required this.groupId,
    required this.messageId,
    required this.card,
    required this.isGroupAdmin,
    this.groupMembers = const [],
    this.onRunCommand,
  });

  @override
  State<BotCardWidget> createState() => _BotCardWidgetState();
}

class _BotCardWidgetState extends State<BotCardWidget> {
  final Map<String, TextEditingController> _textCtrls = {};
  final Map<String, String> _values = {};
  final Set<String> _revealedPasswords = {};
  String? _busyActionId;

  @override
  void initState() {
    super.initState();
    _syncInputs();
  }

  @override
  void didUpdateWidget(covariant BotCardWidget oldWidget) {
    super.didUpdateWidget(oldWidget);
    if (oldWidget.card['version'] != widget.card['version'] ||
        oldWidget.card['id'] != widget.card['id']) {
      _syncInputs();
    }
  }

  bool _isTextualType(String type) =>
      type == 'text' || type == 'textarea' || type == 'number' || type == 'password';

  void _syncInputs() {
    final inputs = (widget.card['inputs'] as List?)?.whereType<Map<String, dynamic>>().toList() ?? const [];
    final activeNames = <String>{};
    final activeTextualNames = <String>{};
    final activePasswordNames = <String>{};

    for (final inp in inputs) {
      final name = (inp['name'] ?? '').toString();
      if (name.isEmpty) continue;
      activeNames.add(name);
      final type = (inp['type'] ?? 'text').toString();
      final defVal = type == 'password' ? '' : (inp['default_value'] ?? '').toString();
      if (type == 'password') {
        activePasswordNames.add(name);
      }
      if (type == 'select') {
        final opts = (inp['options'] as List?)?.whereType<Map<String, dynamic>>().toList() ?? const [];
        final validVals = opts.map((o) => (o['value'] ?? '').toString()).toSet();
        final cur = _values[name];
        if (cur == null || !validVals.contains(cur)) {
          if (defVal.isNotEmpty && validVals.contains(defVal)) {
            _values[name] = defVal;
          } else {
            _values[name] = opts.isNotEmpty ? (opts.first['value'] ?? '').toString() : '';
          }
        }
      } else if (!_values.containsKey(name)) {
        if (type == 'checkbox') {
          _values[name] = (defVal == 'true' || defVal == '1') ? 'true' : 'false';
        } else {
          _values[name] = defVal;
        }
      }
      if (_isTextualType(type)) {
        activeTextualNames.add(name);
        if (!_textCtrls.containsKey(name)) {
          _textCtrls[name] = TextEditingController(text: _values[name] ?? '');
        }
      }
    }

    // Dispose and remove stale controllers/values when card schema updates in-place
    final staleValues = _values.keys.where((k) => !activeNames.contains(k)).toList();
    for (final k in staleValues) {
      _values.remove(k);
    }
    final staleCtrls = _textCtrls.keys.where((k) => !activeTextualNames.contains(k)).toList();
    for (final k in staleCtrls) {
      _textCtrls.remove(k)?.dispose();
    }
    _revealedPasswords.removeWhere((k) => !activePasswordNames.contains(k));
  }

  @override
  void dispose() {
    for (final c in _textCtrls.values) {
      c.dispose();
    }
    super.dispose();
  }

  Color _accentColor(String theme) {
    switch (theme) {
      case 'info':
        return const Color(0xFF2563EB);
      case 'success':
        return AppTheme.ok;
      case 'warn':
        return AppTheme.warn;
      case 'danger':
        return AppTheme.danger;
      case 'neutral':
        return Colors.blueGrey;
      default:
        return AppTheme.brand;
    }
  }

  IconData _toneIcon(String tone) {
    switch (tone) {
      case 'success':
        return Icons.check_circle_outline_rounded;
      case 'warn':
        return Icons.warning_amber_rounded;
      case 'danger':
        return Icons.error_outline_rounded;
      case 'info':
        return Icons.info_outline_rounded;
      default:
        return Icons.lock_outline_rounded;
    }
  }

  String _toneLabel(String tone) {
    switch (tone) {
      case 'success':
        return '操作成功';
      case 'warn':
        return '注意事项';
      case 'danger':
        return '操作失败';
      case 'info':
        return '提示信息';
      case 'neutral':
        return '系统回执';
      default:
        return '私密回执';
    }
  }

  Future<void> _handleAction(Map<String, dynamic> act) async {
    final app = AppStateScope.of(context);
    final disabled = widget.card['disabled'] == true || act['disabled'] == true;
    final roleLimit = (act['role_limit'] ?? '').toString();
    if (disabled || _busyActionId != null) return;
    if (roleLimit == 'admin' && !widget.isGroupAdmin) return;

    final type = (act['type'] ?? 'callback').toString();
    final label = (act['label'] ?? '操作').toString();
    final confirmMsg = (act['confirm'] ?? '').toString().trim();

    if (confirmMsg.isNotEmpty) {
      final ok = await showConfirmDialog(
        context,
        title: label,
        message: confirmMsg,
        confirmText: '确认执行',
        danger: act['style'] == 'danger',
      );
      if (!ok || !mounted) return;
    }

    if (type == 'link') {
      final rawUrl = (act['url'] ?? '').toString().trim();
      final uri = Uri.tryParse(rawUrl);
      if (uri != null && (uri.scheme == 'http' || uri.scheme == 'https') && uri.host.isNotEmpty) {
        await launchUrl(uri, mode: LaunchMode.externalApplication);
      }
      return;
    }

    if (type == 'command') {
      final cmd = (act['value'] ?? '').toString().trim();
      if (cmd.isNotEmpty) widget.onRunCommand?.call(cmd);
      return;
    }

    final actionId = (act['id'] ?? '').toString();
    if (actionId.isEmpty) return;

    final submitted = <String, String>{};
    final activeInputs = (widget.card['inputs'] as List?)?.whereType<Map<String, dynamic>>() ?? const [];
    for (final inp in activeInputs) {
      final name = (inp['name'] ?? '').toString();
      if (name.isEmpty) continue;
      final type = (inp['type'] ?? 'text').toString();
      if (type == 'password') {
        submitted[name] = _textCtrls[name]?.text ?? _values[name] ?? '';
      } else if (_isTextualType(type)) {
        submitted[name] = (_textCtrls[name]?.text ?? _values[name] ?? '').trim();
      } else {
        submitted[name] = _values[name] ?? '';
      }
    }

    setState(() => _busyActionId = actionId);
    try {
      final res = await app.groupRepo.triggerCardAction(
        widget.groupId,
        widget.messageId,
        actionId,
        submitted,
      );
      // Clear password fields immediately after submission so secrets don't linger
      void clearPasswords() {
        for (final inp in activeInputs) {
          final name = (inp['name'] ?? '').toString();
          if ((inp['type'] ?? '').toString() == 'password' && name.isNotEmpty) {
            _textCtrls[name]?.clear();
            _values[name] = '';
            _revealedPasswords.remove(name);
          }
        }
      }
      if (mounted) {
        setState(clearPasswords);
      } else {
        clearPasswords();
      }
      final pm = res['private_modal'];
      if (pm is Map<String, dynamic> && mounted) {
        final pmTitle = (pm['title'] ?? '仅自己可见').toString();
        final pmContent = (pm['content'] ?? '').toString();
        final pmCopy = (pm['copy_text'] ?? '').toString();
        final pmTone = (pm['tone'] ?? 'brand').toString();
        final pmColor = _accentColor(pmTone);
        final pmIcon = _toneIcon(pmTone);
        final pmLabel = _toneLabel(pmTone);
        final copyPayload = pmCopy.isNotEmpty ? pmCopy : pmContent.trim();
        var copiedInModal = false;
        await showDialog<void>(
          context: context,
          builder: (ctx) => StatefulBuilder(
            builder: (ctx, setModalState) => AlertDialog(
              title: Text(pmTitle, style: const TextStyle(fontSize: 16, fontWeight: FontWeight.w700)),
              content: SingleChildScrollView(
                child: Column(
                  mainAxisSize: MainAxisSize.min,
                  crossAxisAlignment: CrossAxisAlignment.stretch,
                  children: [
                    Container(
                      padding: const EdgeInsets.symmetric(horizontal: 9, vertical: 4),
                      decoration: BoxDecoration(
                        color: pmColor.withValues(alpha: 0.12),
                        borderRadius: BorderRadius.circular(999),
                      ),
                      child: Row(
                        mainAxisSize: MainAxisSize.min,
                        children: [
                          Icon(pmIcon, size: 13, color: pmColor),
                          const SizedBox(width: 5),
                          Flexible(
                            child: Text(
                              '$pmLabel · 仅自己可见 · 不会写入群聊记录',
                              style: TextStyle(fontSize: 11, color: pmColor, fontWeight: FontWeight.w600),
                            ),
                          ),
                        ],
                      ),
                    ),
                    if (pmContent.trim().isNotEmpty) ...[
                      const SizedBox(height: 10),
                      Container(
                        padding: const EdgeInsets.all(10),
                        decoration: BoxDecoration(
                          color: Theme.of(ctx).colorScheme.surfaceContainerHighest.withValues(alpha: 0.6),
                          borderRadius: BorderRadius.circular(10),
                          border: Border.all(color: pmColor.withValues(alpha: 0.3)),
                        ),
                        child: SelectableText(
                          pmContent,
                          style: const TextStyle(fontSize: 13, height: 1.5, fontFamily: 'monospace'),
                        ),
                      ),
                    ],
                  ],
                ),
              ),
              actions: [
                if (copyPayload.isNotEmpty)
                  TextButton.icon(
                    icon: Icon(copiedInModal ? Icons.check_rounded : Icons.copy_rounded, size: 16),
                    label: Text(copiedInModal ? '已复制' : (pmCopy.isNotEmpty ? '复制关键信息' : '复制全部')),
                    onPressed: () async {
                      await Clipboard.setData(ClipboardData(text: copyPayload));
                      if (ctx.mounted) setModalState(() => copiedInModal = true);
                      app.showToast('已复制到剪贴板');
                    },
                  ),
                FilledButton(
                  onPressed: () => Navigator.of(ctx).pop(),
                  child: const Text('我知道了'),
                ),
              ],
            ),
          ),
        );
      } else {
        final toast = (res['toast'] ?? '').toString().trim();
        if (toast.isNotEmpty) app.showToast(toast);
      }
    } catch (e) {
      app.showToast(e.toString());
    } finally {
      if (mounted) setState(() => _busyActionId = null);
    }
  }

  @override
  Widget build(BuildContext context) {
    final app = AppStateScope.of(context);
    final c = widget.card;
    final themeKey = (c['theme'] ?? 'brand').toString();
    final accent = _accentColor(themeKey);
    final title = (c['title'] ?? '机器人卡片').toString();
    final subtitle = (c['subtitle'] ?? '').toString();
    final headerTag = (c['header_tag'] ?? '').toString();
    final badges = (c['badges'] as List?)?.whereType<Map<String, dynamic>>().toList() ?? const [];
    final progress = c['progress'] is Map<String, dynamic> ? c['progress'] as Map<String, dynamic> : null;
    final imageUrl = (c['image_url'] ?? '').toString();
    final markdown = (c['markdown'] ?? '').toString();
    final footer = (c['footer'] ?? '').toString();
    final statusText = (c['status_text'] ?? '').toString();
    final isDisabled = c['disabled'] == true;
    final fields = (c['fields'] as List?)?.whereType<Map<String, dynamic>>().toList() ?? const [];
    final inputs = (c['inputs'] as List?)?.whereType<Map<String, dynamic>>().toList() ?? const [];
    final actions = (c['actions'] as List?)?.whereType<Map<String, dynamic>>().toList() ?? const [];
    final authImg = imageUrl.isNotEmpty ? app.chatRepo.authFileUrl(imageUrl) : '';

    return Container(
      constraints: const BoxConstraints(maxWidth: 308),
      decoration: BoxDecoration(
        color: Theme.of(context).colorScheme.surface,
        borderRadius: BorderRadius.circular(14),
        border: Border.all(color: Theme.of(context).colorScheme.outlineVariant.withValues(alpha: 0.7)),
      ),
      clipBehavior: Clip.antiAlias,
      child: Column(
        crossAxisAlignment: CrossAxisAlignment.stretch,
        children: [
          Container(height: 4, color: accent),
          Padding(
            padding: const EdgeInsets.all(12),
            child: Column(
              crossAxisAlignment: CrossAxisAlignment.start,
              children: [
                if (headerTag.isNotEmpty || badges.isNotEmpty || isDisabled)
                  Padding(
                    padding: const EdgeInsets.only(bottom: 4),
                    child: Wrap(
                      spacing: 6,
                      runSpacing: 4,
                      children: [
                        if (headerTag.isNotEmpty)
                          Container(
                            padding: const EdgeInsets.symmetric(horizontal: 7, vertical: 2),
                            decoration: BoxDecoration(
                              color: accent.withValues(alpha: 0.14),
                              borderRadius: BorderRadius.circular(6),
                            ),
                            child: Text(
                              headerTag,
                              style: TextStyle(fontSize: 10.5, fontWeight: FontWeight.w700, color: accent),
                            ),
                          ),
                        ...badges.map((b) {
                          final bt = _accentColor((b['tone'] ?? 'neutral').toString());
                          return Container(
                            padding: const EdgeInsets.symmetric(horizontal: 7, vertical: 2),
                            decoration: BoxDecoration(
                              color: bt.withValues(alpha: 0.12),
                              borderRadius: BorderRadius.circular(6),
                            ),
                            child: Text(
                              (b['text'] ?? '').toString(),
                              style: TextStyle(fontSize: 10.5, fontWeight: FontWeight.w600, color: bt),
                            ),
                          );
                        }),
                        if (isDisabled)
                          Container(
                            padding: const EdgeInsets.symmetric(horizontal: 7, vertical: 2),
                            decoration: BoxDecoration(
                              color: Colors.grey.withValues(alpha: 0.18),
                              borderRadius: BorderRadius.circular(6),
                            ),
                            child: const Text(
                              '已锁定',
                              style: TextStyle(fontSize: 10.5, color: Colors.grey, fontWeight: FontWeight.w600),
                            ),
                          ),
                      ],
                    ),
                  ),
                Text(title, style: const TextStyle(fontSize: 14.5, fontWeight: FontWeight.w700, height: 1.3)),
                if (subtitle.isNotEmpty) ...[
                  const SizedBox(height: 2),
                  Text(subtitle, style: const TextStyle(fontSize: 12, color: Colors.grey, height: 1.35)),
                ],
                if (authImg.isNotEmpty) ...[
                  const SizedBox(height: 8),
                  GestureDetector(
                    onTap: () => showDialog<void>(
                      context: context,
                      builder: (ctx) => Dialog.fullscreen(
                        backgroundColor: Colors.black,
                        child: Stack(
                          children: [
                            Center(
                              child: InteractiveViewer(
                                minScale: 0.5,
                                maxScale: 4.0,
                                child: CachedNetworkImage(
                                  imageUrl: authImg,
                                  fit: BoxFit.contain,
                                  errorWidget: (_, _, _) => const Icon(Icons.broken_image_outlined, color: Colors.white54, size: 42),
                                ),
                              ),
                            ),
                            Positioned(
                              top: 12,
                              right: 12,
                              child: SafeArea(
                                child: IconButton(
                                  icon: const Icon(Icons.close_rounded, color: Colors.white),
                                  onPressed: () => Navigator.pop(ctx),
                                ),
                              ),
                            ),
                          ],
                        ),
                      ),
                    ),
                    child: ClipRRect(
                      borderRadius: BorderRadius.circular(10),
                      child: CachedNetworkImage(
                        imageUrl: authImg,
                        height: 150,
                        width: double.infinity,
                        fit: BoxFit.cover,
                        errorWidget: (_, _, _) => Container(
                          height: 96,
                          color: Theme.of(context).colorScheme.surfaceContainerHighest,
                          alignment: Alignment.center,
                          child: const Icon(Icons.broken_image_outlined, color: Colors.grey),
                        ),
                      ),
                    ),
                  ),
                ],
                if (markdown.isNotEmpty) ...[
                  const SizedBox(height: 8),
                  Text(
                    markdown.replaceAll('**', ''),
                    style: const TextStyle(fontSize: 13, height: 1.45),
                  ),
                ],
                if (progress != null && (progress['max'] is num) && (progress['max'] as num) > 0) ...[
                  const SizedBox(height: 8),
                  Builder(builder: (_) {
                    final pMax = (progress['max'] as num).toInt();
                    final pVal = ((progress['value'] as num?)?.toInt() ?? 0).clamp(0, pMax);
                    final ratio = pVal / pMax;
                    final pct = (ratio * 100).round();
                    final pColor = _accentColor((progress['tone'] ?? themeKey).toString());
                    final pLabel = (progress['label'] ?? '当前进度').toString();
                    final showPct = progress['show_percent'] == true;
                    return Column(
                      crossAxisAlignment: CrossAxisAlignment.stretch,
                      children: [
                        Row(
                          mainAxisAlignment: MainAxisAlignment.spaceBetween,
                          children: [
                            Expanded(
                              child: Text(pLabel, style: const TextStyle(fontSize: 11.5, fontWeight: FontWeight.w600), overflow: TextOverflow.ellipsis),
                            ),
                            Text(
                              showPct ? '$pVal / $pMax ($pct%)' : '$pVal / $pMax',
                              style: TextStyle(fontSize: 11, fontWeight: FontWeight.w600, color: pColor),
                            ),
                          ],
                        ),
                        const SizedBox(height: 4),
                        ClipRRect(
                          borderRadius: BorderRadius.circular(999),
                          child: LinearProgressIndicator(
                            value: ratio,
                            minHeight: 7,
                            backgroundColor: Theme.of(context).colorScheme.surfaceContainerHighest,
                            valueColor: AlwaysStoppedAnimation<Color>(pColor),
                          ),
                        ),
                      ],
                    );
                  }),
                ],
                if (fields.isNotEmpty) ...[
                  const SizedBox(height: 8),
                  Container(
                    width: double.infinity,
                    padding: const EdgeInsets.all(9),
                    decoration: BoxDecoration(
                      color: Theme.of(context).colorScheme.surfaceContainerHighest.withValues(alpha: 0.5),
                      borderRadius: BorderRadius.circular(10),
                    ),
                    child: Wrap(
                      spacing: 12,
                      runSpacing: 8,
                      children: fields.map((f) {
                        final short = f['short'] == true;
                        return SizedBox(
                          width: short ? 116 : double.infinity,
                          child: Column(
                            crossAxisAlignment: CrossAxisAlignment.start,
                            children: [
                              Text((f['label'] ?? '').toString(), style: const TextStyle(fontSize: 10.5, color: Colors.grey)),
                              const SizedBox(height: 2),
                              Text(
                                (f['value'] ?? '').toString(),
                                style: const TextStyle(fontSize: 12.5, fontWeight: FontWeight.w600),
                              ),
                            ],
                          ),
                        );
                      }).toList(),
                    ),
                  ),
                ],
                if (inputs.isNotEmpty && !isDisabled) ...[
                  const SizedBox(height: 10),
                  ...inputs.map((inp) {
                    final name = (inp['name'] ?? '').toString();
                    final label = (inp['label'] ?? name).toString();
                    final type = (inp['type'] ?? 'text').toString();
                    final req = inp['required'] == true;
                    if (type == 'checkbox') {
                      final checked = _values[name] == 'true';
                      return Padding(
                        padding: const EdgeInsets.only(bottom: 6),
                        child: GestureDetector(
                          behavior: HitTestBehavior.opaque,
                          onTap: () => setState(() => _values[name] = checked ? 'false' : 'true'),
                          child: Row(
                            children: [
                              SizedBox(
                                width: 24,
                                height: 24,
                                child: Checkbox(
                                  value: checked,
                                  visualDensity: VisualDensity.compact,
                                  materialTapTargetSize: MaterialTapTargetSize.shrinkWrap,
                                  onChanged: (v) => setState(() => _values[name] = (v == true) ? 'true' : 'false'),
                                ),
                              ),
                              const SizedBox(width: 6),
                              Expanded(
                                child: Text(req ? '$label *' : label, style: const TextStyle(fontSize: 12.5)),
                              ),
                            ],
                          ),
                        ),
                      );
                    }
                    if (type == 'select') {
                      final rawOpts = (inp['options'] as List?)?.whereType<Map<String, dynamic>>().toList() ?? const [];
                      final seenVals = <String>{};
                      final opts = <Map<String, dynamic>>[];
                      for (final o in rawOpts) {
                        final ov = (o['value'] ?? '').toString();
                        if (seenVals.add(ov)) opts.add(o);
                      }
                      final curVal = seenVals.contains(_values[name])
                          ? _values[name]
                          : (opts.isNotEmpty ? (opts.first['value'] ?? '').toString() : null);
                      return Padding(
                        padding: const EdgeInsets.only(bottom: 8),
                        child: DropdownButtonFormField<String>(
                          key: ValueKey('sel_${name}_${curVal ?? ''}_${opts.length}'),
                          initialValue: curVal,
                          isDense: true,
                          decoration: InputDecoration(
                            labelText: req ? '$label *' : label,
                            contentPadding: const EdgeInsets.symmetric(horizontal: 10, vertical: 8),
                          ),
                          items: opts
                              .map((o) => DropdownMenuItem<String>(
                                    value: (o['value'] ?? '').toString(),
                                    child: Text((o['label'] ?? o['value'] ?? '').toString(), style: const TextStyle(fontSize: 13)),
                                  ))
                              .toList(),
                          onChanged: (v) {
                            if (v != null) setState(() => _values[name] = v);
                          },
                        ),
                      );
                    }
                    if (type == 'member_select') {
                      final curVal = (_values[name] ?? '').isNotEmpty &&
                              widget.groupMembers.any((m) => m.userId.toString() == _values[name])
                          ? _values[name]
                          : null;
                      return Padding(
                        padding: const EdgeInsets.only(bottom: 8),
                        child: DropdownButtonFormField<String>(
                          key: ValueKey('mem_${name}_${widget.groupMembers.length}_${curVal ?? ''}'),
                          initialValue: curVal,
                          isDense: true,
                          decoration: InputDecoration(
                            labelText: req ? '$label *' : label,
                            hintText: (inp['placeholder'] ?? '请选择群成员').toString(),
                            contentPadding: const EdgeInsets.symmetric(horizontal: 10, vertical: 8),
                          ),
                          items: widget.groupMembers
                              .map((m) => DropdownMenuItem<String>(
                                    value: m.userId.toString(),
                                    child: Text('${m.displayName} (UID:${m.userId})', style: const TextStyle(fontSize: 13), overflow: TextOverflow.ellipsis),
                                  ))
                              .toList(),
                          onChanged: (v) => setState(() => _values[name] = v ?? ''),
                        ),
                      );
                    }
                    final ctrl = _textCtrls[name] ??= TextEditingController(text: _values[name] ?? '');
                    final isPwd = type == 'password';
                    final revealed = _revealedPasswords.contains(name);
                    return Padding(
                      padding: const EdgeInsets.only(bottom: 8),
                      child: TextField(
                        controller: ctrl,
                        obscureText: isPwd && !revealed,
                        enableSuggestions: !isPwd,
                        autocorrect: !isPwd,
                        keyboardType: type == 'number'
                            ? const TextInputType.numberWithOptions(signed: true)
                            : (type == 'textarea' ? TextInputType.multiline : TextInputType.text),
                        maxLines: type == 'textarea' ? 3 : 1,
                        minLines: type == 'textarea' ? 2 : 1,
                        maxLength: (inp['max_length'] is num) ? (inp['max_length'] as num).toInt() : (type == 'textarea' ? 300 : 120),
                        style: const TextStyle(fontSize: 13),
                        decoration: InputDecoration(
                          isDense: true,
                          counterText: '',
                          labelText: req ? '$label *' : label,
                          hintText: (inp['placeholder'] ?? '').toString(),
                          contentPadding: const EdgeInsets.symmetric(horizontal: 10, vertical: 9),
                          suffixIcon: isPwd
                              ? IconButton(
                                  icon: Icon(
                                    revealed ? Icons.visibility_off_outlined : Icons.visibility_outlined,
                                    size: 18,
                                  ),
                                  onPressed: () => setState(() {
                                    if (revealed) {
                                      _revealedPasswords.remove(name);
                                    } else {
                                      _revealedPasswords.add(name);
                                    }
                                  }),
                                )
                              : null,
                        ),
                      ),
                    );
                  }),
                ],
                if (statusText.isNotEmpty) ...[
                  const SizedBox(height: 8),
                  Container(
                    width: double.infinity,
                    padding: const EdgeInsets.symmetric(horizontal: 9, vertical: 6),
                    decoration: BoxDecoration(
                      color: accent.withValues(alpha: 0.12),
                      borderRadius: BorderRadius.circular(8),
                    ),
                    child: Text(
                      statusText,
                      style: TextStyle(fontSize: 12, fontWeight: FontWeight.w600, color: accent),
                    ),
                  ),
                ],
                if (actions.isNotEmpty) ...[
                  const SizedBox(height: 10),
                  Wrap(
                    spacing: 8,
                    runSpacing: 6,
                    children: actions.map((act) {
                      final id = (act['id'] ?? '').toString();
                      final label = (act['label'] ?? '按钮').toString();
                      final style = (act['style'] ?? 'default').toString();
                      final type = (act['type'] ?? 'callback').toString();
                      final roleLimit = (act['role_limit'] ?? '').toString();
                      final roleBlocked = roleLimit == 'admin' && !widget.isGroupAdmin;
                      final btnDisabled = isDisabled || act['disabled'] == true || roleBlocked || _busyActionId != null;
                      final busy = _busyActionId == id;

                      Color? bg;
                      Color? fg;
                      if (style == 'primary') {
                        bg = AppTheme.brand;
                        fg = Colors.white;
                      } else if (style == 'success') {
                        bg = AppTheme.ok;
                        fg = Colors.white;
                      } else if (style == 'danger') {
                        bg = AppTheme.danger;
                        fg = Colors.white;
                      }

                      final icon = busy
                          ? const SizedBox(
                              width: 13,
                              height: 13,
                              child: CircularProgressIndicator(strokeWidth: 2, color: Colors.white),
                            )
                          : Icon(
                              type == 'link'
                                  ? Icons.open_in_new_rounded
                                  : roleLimit == 'admin'
                                      ? Icons.shield_outlined
                                      : type == 'command'
                                          ? Icons.terminal_rounded
                                          : Icons.touch_app_outlined,
                              size: 14,
                            );

                      if (bg != null) {
                        return FilledButton.icon(
                          style: FilledButton.styleFrom(
                            backgroundColor: bg,
                            foregroundColor: fg,
                            visualDensity: VisualDensity.compact,
                            padding: const EdgeInsets.symmetric(horizontal: 11, vertical: 6),
                            textStyle: const TextStyle(fontSize: 12, fontWeight: FontWeight.w600),
                          ),
                          onPressed: btnDisabled ? null : () => _handleAction(act),
                          icon: icon,
                          label: Text(label),
                        );
                      }
                      return OutlinedButton.icon(
                        style: OutlinedButton.styleFrom(
                          visualDensity: VisualDensity.compact,
                          padding: const EdgeInsets.symmetric(horizontal: 11, vertical: 6),
                          textStyle: const TextStyle(fontSize: 12, fontWeight: FontWeight.w600),
                        ),
                        onPressed: btnDisabled ? null : () => _handleAction(act),
                        icon: icon,
                        label: Text(label),
                      );
                    }).toList(),
                  ),
                ],
                if (footer.isNotEmpty) ...[
                  const SizedBox(height: 8),
                  const Divider(height: 1),
                  const SizedBox(height: 6),
                  Text(footer, style: const TextStyle(fontSize: 11, color: Colors.grey)),
                ],
              ],
            ),
          ),
        ],
      ),
    );
  }
}
