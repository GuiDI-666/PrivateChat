import 'dart:async';
import 'package:material_ui/material_ui.dart';
import '../../core/constants.dart';
import '../../core/theme.dart';
import '../../core/utils.dart';
import '../../models/models.dart';
import '../../repositories/repositories.dart';
import '../../state/app_state.dart';
import 'avatar_widget.dart';

class InlineBanner extends StatelessWidget {
  final String text;
  final bool isError;
  const InlineBanner({super.key, required this.text, this.isError = true});

  @override
  Widget build(BuildContext context) {
    if (text.trim().isEmpty) return const SizedBox.shrink();
    final color = isError ? AppTheme.danger : AppTheme.ok;
    return Container(
      margin: const EdgeInsets.only(bottom: 10),
      padding: const EdgeInsets.symmetric(horizontal: 12, vertical: 9),
      decoration: BoxDecoration(
        color: color.withValues(alpha: 0.11),
        borderRadius: BorderRadius.circular(10),
        border: Border.all(color: color.withValues(alpha: 0.35)),
      ),
      child: Row(
        crossAxisAlignment: CrossAxisAlignment.start,
        children: [
          Icon(
            isError ? Icons.error_outline_rounded : Icons.check_circle_outline_rounded,
            size: 17,
            color: color,
          ),
          const SizedBox(width: 8),
          Expanded(
            child: Text(
              text,
              style: TextStyle(fontSize: 12.5, color: color, height: 1.4),
            ),
          ),
        ],
      ),
    );
  }
}

Future<void> showAddFriendSheet(BuildContext context) async {
  final app = AppStateScope.of(context);
  final ctrl = TextEditingController();
  List<PublicUser> results = [];
  bool loading = true;
  bool initialized = false;
  bool closed = false;
  String bannerMsg = '';
  bool bannerErr = false;
  Timer? debounce;

  Future<void> search(StateSetter setModal, String q) async {
    if (closed) return;
    setModal(() {
      loading = true;
      bannerMsg = '';
    });
    try {
      results = await app.authRepo.searchUsers(q);
    } catch (e) {
      if (!closed) {
        bannerMsg = e.toString();
        bannerErr = true;
      }
    }
    if (!closed) setModal(() => loading = false);
  }

  await showModalBottomSheet(
    context: context,
    isScrollControlled: true,
    useSafeArea: true,
    builder: (ctx) => StatefulBuilder(
      builder: (ctx, setModal) {
        if (!initialized) {
          initialized = true;
          Future.microtask(() => search(setModal, ''));
        }
        return Padding(
          padding: EdgeInsets.only(
            left: 16,
            right: 16,
            top: 16,
            bottom: MediaQuery.of(ctx).viewInsets.bottom + 16,
          ),
          child: SizedBox(
            height: 440,
            child: Column(
              crossAxisAlignment: CrossAxisAlignment.stretch,
              children: [
                Row(
                  children: [
                    const Text('添加好友', style: TextStyle(fontSize: 17, fontWeight: FontWeight.w700)),
                    const Spacer(),
                    IconButton(
                      visualDensity: VisualDensity.compact,
                      onPressed: () => Navigator.pop(ctx),
                      icon: const Icon(Icons.close_rounded, size: 20),
                    ),
                  ],
                ),
                const SizedBox(height: 8),
                InlineBanner(text: bannerMsg, isError: bannerErr),
                TextField(
                  controller: ctrl,
                  textInputAction: TextInputAction.search,
                  decoration: const InputDecoration(
                    hintText: '输入好友昵称搜索…',
                    prefixIcon: Icon(Icons.search_rounded),
                  ),
                  onChanged: (v) {
                    debounce?.cancel();
                    debounce = Timer(const Duration(milliseconds: 240), () => search(setModal, v));
                  },
                  onSubmitted: (v) {
                    debounce?.cancel();
                    search(setModal, v);
                  },
                ),
                const SizedBox(height: 12),
                Expanded(
                  child: loading
                      ? const Center(child: CircularProgressIndicator())
                      : results.isEmpty
                          ? const Center(child: Text('未找到其他用户', style: TextStyle(color: Colors.grey)))
                          : ListView.separated(
                              itemCount: results.length,
                              separatorBuilder: (_, _) => const Divider(height: 1),
                              itemBuilder: (_, i) {
                                final u = results[i];
                                final isFriend = app.friends.any((f) => f.userId == u.id);
                                return ListTile(
                                  contentPadding: EdgeInsets.zero,
                                  leading: AvatarWidget(
                                    name: u.nickname,
                                    url: u.avatarUrl,
                                    size: 40,
                                    seed: u.id.toString(),
                                    status: u.status,
                                    showStatus: true,
                                  ),
                                  title: Text(u.nickname, style: const TextStyle(fontWeight: FontWeight.w600)),
                                  subtitle: Text(u.signature.isNotEmpty ? u.signature : statusLabel(u.status)),
                                  trailing: isFriend
                                      ? const Text('已是好友', style: TextStyle(fontSize: 12, color: Colors.grey))
                                      : FilledButton.tonal(
                                          onPressed: () async {
                                            try {
                                              await app.chatRepo.sendFriendRequest(u.id);
                                              if (!closed) {
                                                setModal(() {
                                                  bannerMsg = '已向 ${u.nickname} 发送好友申请';
                                                  bannerErr = false;
                                                });
                                              }
                                            } catch (e) {
                                              if (!closed) {
                                                setModal(() {
                                                  bannerMsg = e.toString();
                                                  bannerErr = true;
                                                });
                                              }
                                            }
                                          },
                                          child: const Text('加好友'),
                                        ),
                                );
                              },
                            ),
                ),
              ],
            ),
          ),
        );
      },
    ),
  );
  closed = true;
  debounce?.cancel();
  ctrl.dispose();
}

Future<void> showGroupActionSheet(
  BuildContext context, {
  int initialMode = 0,
  String initialJoinInput = '',
  void Function(int groupId)? onJoinedGroup,
}) async {
  final app = AppStateScope.of(context);
  final nameCtrl = TextEditingController();
  final descCtrl = TextEditingController();
  final joinCtrl = TextEditingController(text: initialJoinInput);
  final reasonCtrl = TextEditingController();
  int mode = initialMode;
  bool busy = false;
  bool closed = false;
  String errMsg = '';

  Future<void> doCreate(BuildContext ctx, StateSetter setModal) async {
    final name = nameCtrl.text.trim();
    if (name.isEmpty) {
      setModal(() => errMsg = '请先输入群名称');
      return;
    }
    setModal(() {
      busy = true;
      errMsg = '';
    });
    try {
      final g = await app.groupRepo.createGroup(name: name, description: descCtrl.text.trim());
      await app.refreshAll();
      if (ctx.mounted) Navigator.pop(ctx);
      app.showToast('已创建群聊「${g.name}」（群号 ${g.groupNo}）');
      onJoinedGroup?.call(g.id);
    } catch (e) {
      if (!closed) setModal(() => errMsg = e.toString());
    } finally {
      if (!closed) setModal(() => busy = false);
    }
  }

  Future<void> doJoin(BuildContext ctx, StateSetter setModal) async {
    final parsed = parseGroupJoinInput(joinCtrl.text);
    if (parsed.cleaned.isEmpty) {
      setModal(() => errMsg = '请输入 7 位群号或 8 位入群邀请码');
      return;
    }
    setModal(() {
      busy = true;
      errMsg = '';
    });
    try {
      final payload = <String, dynamic>{
        if (parsed.isGroupNo) 'group_no': parsed.cleaned else 'invite_code': parsed.cleaned,
        if (reasonCtrl.text.trim().isNotEmpty) 'reason': reasonCtrl.text.trim(),
      };
      final res = await app.groupRepo.joinGroup(payload);
      await app.refreshAll();
      if (ctx.mounted) Navigator.pop(ctx);
      final status = (res['status'] ?? '').toString();
      if (res['group'] is Map<String, dynamic> && (status == 'joined' || status == 'already_member')) {
        final g = GroupInfo.fromJson(res['group'] as Map<String, dynamic>);
        app.showToast(status == 'joined' ? '已加入群聊「${g.name}」' : '你已在「${g.name}」中');
        onJoinedGroup?.call(g.id);
      } else {
        app.showToast('入群申请已提交，等待群主或管理员审批');
      }
    } on ApiException catch (e) {
      String friendly = e.message;
      if (e.code == 'INVITE_ONLY') {
        friendly = '该群已设置为「仅限邀请码加入」，请向群主/管理员获取 8 位入群邀请码后再试。';
      } else if (e.code == 'GROUP_NOT_FOUND') {
        friendly = parsed.isGroupNo
            ? '未找到群号「${parsed.cleaned}」对应的群聊，请核对是否输入有误。'
            : '未找到邀请码「${parsed.cleaned}」对应的群聊，请检查大小写或是否已重置。';
      }
      if (!closed) setModal(() => errMsg = friendly);
    } catch (e) {
      if (!closed) setModal(() => errMsg = e.toString());
    } finally {
      if (!closed) setModal(() => busy = false);
    }
  }

  await showModalBottomSheet(
    context: context,
    isScrollControlled: true,
    useSafeArea: true,
    builder: (ctx) => StatefulBuilder(
      builder: (ctx, setModal) => SingleChildScrollView(
        padding: EdgeInsets.only(
          left: 16,
          right: 16,
          top: 16,
          bottom: MediaQuery.of(ctx).viewInsets.bottom + 20,
        ),
        child: Column(
          mainAxisSize: MainAxisSize.min,
          crossAxisAlignment: CrossAxisAlignment.stretch,
          children: [
            Row(
              children: [
                const Text('创建或加入群聊', style: TextStyle(fontSize: 17, fontWeight: FontWeight.w700)),
                const Spacer(),
                IconButton(
                  visualDensity: VisualDensity.compact,
                  onPressed: () => Navigator.pop(ctx),
                  icon: const Icon(Icons.close_rounded, size: 20),
                ),
              ],
            ),
            const SizedBox(height: 8),
            SegmentedButton<int>(
              segments: const [
                ButtonSegment(value: 0, label: Text('创建群聊')),
                ButtonSegment(value: 1, label: Text('群号 / 邀请码加群')),
              ],
              selected: {mode},
              onSelectionChanged: (s) => setModal(() {
                mode = s.first;
                errMsg = '';
              }),
            ),
            const SizedBox(height: 12),
            InlineBanner(text: errMsg, isError: true),
            if (mode == 0) ...[
              TextField(
                controller: nameCtrl,
                maxLength: 32,
                textInputAction: TextInputAction.next,
                decoration: const InputDecoration(labelText: '群名称（如：周末开黑小队）'),
              ),
              const SizedBox(height: 8),
              TextField(
                controller: descCtrl,
                maxLines: 3,
                maxLength: 300,
                decoration: const InputDecoration(labelText: '群简介（选填）'),
              ),
              const SizedBox(height: 10),
              FilledButton(
                onPressed: busy ? null : () => doCreate(ctx, setModal),
                style: FilledButton.styleFrom(padding: const EdgeInsets.symmetric(vertical: 13)),
                child: Text(busy ? '创建中…' : '立即创建'),
              ),
            ] else ...[
              TextField(
                controller: joinCtrl,
                autofocus: initialMode == 1,
                textInputAction: TextInputAction.done,
                decoration: const InputDecoration(
                  labelText: '输入 7 位群号 或 8 位入群邀请码',
                  hintText: '例如：1234567 或 AB12CD34',
                  prefixIcon: Icon(Icons.tag_rounded, size: 20),
                ),
                onChanged: (_) {
                  if (errMsg.isNotEmpty) setModal(() => errMsg = '');
                },
                onSubmitted: (_) => busy ? null : doJoin(ctx, setModal),
              ),
              const SizedBox(height: 10),
              TextField(
                controller: reasonCtrl,
                maxLength: 60,
                textInputAction: TextInputAction.done,
                decoration: const InputDecoration(
                  labelText: '验证消息（需审批的群选填）',
                  counterText: '',
                ),
                onSubmitted: (_) => busy ? null : doJoin(ctx, setModal),
              ),
              const SizedBox(height: 14),
              FilledButton(
                onPressed: busy ? null : () => doJoin(ctx, setModal),
                style: FilledButton.styleFrom(padding: const EdgeInsets.symmetric(vertical: 13)),
                child: Text(busy ? '正在提交…' : '立即加入群聊'),
              ),
            ],
          ],
        ),
      ),
    ),
  );
  closed = true;
  nameCtrl.dispose();
  descCtrl.dispose();
  joinCtrl.dispose();
  reasonCtrl.dispose();
}

class HighlightText extends StatelessWidget {
  final String text;
  final String query;
  final TextStyle? style;
  final int? maxLines;

  const HighlightText({
    super.key,
    required this.text,
    required this.query,
    this.style,
    this.maxLines,
  });

  @override
  Widget build(BuildContext context) {
    final q = query.trim();
    if (q.isEmpty) {
      return Text(text, style: style, maxLines: maxLines, overflow: maxLines != null ? TextOverflow.ellipsis : null);
    }
    final lower = text.toLowerCase();
    final lq = q.toLowerCase();
    final spans = <TextSpan>[];
    int start = 0;
    while (true) {
      final idx = lower.indexOf(lq, start);
      if (idx < 0) {
        if (start < text.length) spans.add(TextSpan(text: text.substring(start)));
        break;
      }
      if (idx > start) spans.add(TextSpan(text: text.substring(start, idx)));
      spans.add(
        TextSpan(
          text: text.substring(idx, idx + q.length),
          style: TextStyle(
            backgroundColor: AppTheme.warn.withValues(alpha: 0.3),
            fontWeight: FontWeight.w600,
          ),
        ),
      );
      start = idx + q.length;
    }
    return RichText(
      maxLines: maxLines,
      overflow: maxLines != null ? TextOverflow.ellipsis : TextOverflow.clip,
      text: TextSpan(
        style: style ?? DefaultTextStyle.of(context).style,
        children: spans,
      ),
    );
  }
}

Future<bool> showConfirmDialog(
  BuildContext context, {
  required String title,
  required String message,
  String confirmText = '确认',
  bool danger = false,
}) async {
  final res = await showDialog<bool>(
    context: context,
    builder: (ctx) => AlertDialog(
      title: Text(title, style: const TextStyle(fontSize: 17, fontWeight: FontWeight.w600)),
      content: Text(message, style: const TextStyle(fontSize: 14, height: 1.5)),
      actions: [
        TextButton(onPressed: () => Navigator.pop(ctx, false), child: const Text('取消')),
        FilledButton(
          style: danger ? FilledButton.styleFrom(backgroundColor: AppTheme.danger) : null,
          onPressed: () => Navigator.pop(ctx, true),
          child: Text(confirmText),
        ),
      ],
    ),
  );
  return res == true;
}

class UpdateDialog extends StatefulWidget {
  final AppRelease release;
  const UpdateDialog({super.key, required this.release});

  @override
  State<UpdateDialog> createState() => _UpdateDialogState();
}

class _UpdateDialogState extends State<UpdateDialog> {
  bool _busy = false;
  String _stage = '';
  int _downloaded = 0;
  int _total = 0;
  String _error = '';

  List<TextSpan> _parseInlineMarkdown(String line, TextStyle base) {
    final re = RegExp(r'(\*\*[^*]+\*\*|`[^`]+`)');
    final spans = <TextSpan>[];
    int last = 0;
    for (final m in re.allMatches(line)) {
      if (m.start > last) spans.add(TextSpan(text: line.substring(last, m.start)));
      final token = m.group(0)!;
      if (token.startsWith('**')) {
        spans.add(TextSpan(
          text: token.substring(2, token.length - 2),
          style: base.copyWith(fontWeight: FontWeight.w700),
        ));
      } else {
        spans.add(TextSpan(
          text: token.substring(1, token.length - 1),
          style: base.copyWith(
            fontFamily: 'monospace',
            backgroundColor: AppTheme.brand.withValues(alpha: 0.12),
          ),
        ));
      }
      last = m.end;
    }
    if (last < line.length) spans.add(TextSpan(text: line.substring(last)));
    return spans;
  }

  Future<void> _startDownload() async {
    final app = AppStateScope.of(context);
    setState(() {
      _busy = true;
      _error = '';
      _stage = 'downloading';
      _downloaded = 0;
      _total = widget.release.sizeBytes;
    });
    try {
      await app.updater.downloadVerifyAndInstall(
        widget.release,
        onProgress: (st, dl, tot) {
          if (!mounted) return;
          setState(() {
            _stage = st;
            _downloaded = dl;
            _total = tot;
          });
        },
      );
      if (mounted) {
        setState(() => _busy = false);
      }
    } catch (e) {
      if (!mounted) return;
      setState(() {
        _busy = false;
        _error = e.toString();
      });
    }
  }

  @override
  Widget build(BuildContext context) {
    final app = AppStateScope.of(context);
    final rel = widget.release;
    final pct = (_total > 0) ? (_downloaded / _total).clamp(0.0, 1.0) : 0.0;
    final baseStyle = Theme.of(context).textTheme.bodySmall!.copyWith(height: 1.55);

    return AlertDialog(
      title: Row(
        children: [
          const Icon(Icons.system_update_rounded, color: AppTheme.brand),
          const SizedBox(width: 8),
          Expanded(
            child: Column(
              crossAxisAlignment: CrossAxisAlignment.start,
              children: [
                Text('发现新版本 V${rel.version}', style: const TextStyle(fontSize: 17, fontWeight: FontWeight.w700)),
                Text(
                  '当前 V${AppConstants.appVersion} · ${formatBytes(rel.sizeBytes)}',
                  style: TextStyle(fontSize: 11, color: Theme.of(context).colorScheme.onSurfaceVariant),
                ),
              ],
            ),
          ),
        ],
      ),
      content: SingleChildScrollView(
        child: Column(
          crossAxisAlignment: CrossAxisAlignment.start,
          mainAxisSize: MainAxisSize.min,
          children: [
            if (rel.title.isNotEmpty)
              Padding(
                padding: const EdgeInsets.only(bottom: 8),
                child: Text(rel.title, style: const TextStyle(fontWeight: FontWeight.w600, fontSize: 14)),
              ),
            if (rel.notes.isNotEmpty)
              Container(
                width: double.infinity,
                padding: const EdgeInsets.all(12),
                decoration: BoxDecoration(
                  color: Theme.of(context).colorScheme.surfaceContainerHighest.withValues(alpha: 0.45),
                  borderRadius: BorderRadius.circular(10),
                ),
                child: Column(
                  crossAxisAlignment: CrossAxisAlignment.start,
                  children: rel.notes
                      .split('\n')
                      .where((l) => l.trim().isNotEmpty)
                      .map(
                        (line) => Padding(
                          padding: const EdgeInsets.only(bottom: 4),
                          child: RichText(
                            text: TextSpan(style: baseStyle, children: _parseInlineMarkdown(line, baseStyle)),
                          ),
                        ),
                      )
                      .toList(),
                ),
              ),
            if (_busy) ...[
              const SizedBox(height: 14),
              LinearProgressIndicator(value: _stage == 'downloading' && _total > 0 ? pct : null),
              const SizedBox(height: 6),
              Text(
                _stage == 'verifying'
                    ? '正在校验 SHA-256 完整性…'
                    : _stage == 'installing'
                        ? '校验通过，正在拉起系统安装器…'
                        : '正在下载 ${(pct * 100).round()}% (${formatBytes(_downloaded)} / ${formatBytes(_total)})',
                style: const TextStyle(fontSize: 12),
              ),
            ],
            if (_error.isNotEmpty) ...[
              const SizedBox(height: 10),
              Text(_error, style: const TextStyle(fontSize: 12, color: AppTheme.danger)),
            ],
          ],
        ),
      ),
      actions: [
        if (!rel.mandatory && !_busy)
          TextButton(
            onPressed: () {
              app.skipUpdateVersion(rel.version);
              Navigator.pop(context);
            },
            child: const Text('跳过此版本'),
          ),
        if (!rel.mandatory && !_busy)
          TextButton(
            onPressed: () {
              app.dismissUpdateDialog();
              Navigator.pop(context);
            },
            child: const Text('稍后'),
          ),
        FilledButton.icon(
          onPressed: _busy ? null : _startDownload,
          icon: const Icon(Icons.download_rounded, size: 18),
          label: Text(_busy ? '更新中…' : '立即下载安装'),
        ),
      ],
    );
  }
}
