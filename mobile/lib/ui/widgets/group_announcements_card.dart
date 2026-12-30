import 'package:flutter/services.dart';
import 'package:material_ui/material_ui.dart';
import '../../core/theme.dart';
import '../../core/utils.dart';
import '../../models/models.dart';
import '../../state/app_state.dart';
import 'common_widgets.dart';

class GroupAnnouncementsCard extends StatelessWidget {
  final GroupInfo group;
  final List<GroupAnnouncement> announcements;
  final Future<void> Function() onReload;

  const GroupAnnouncementsCard({
    super.key,
    required this.group,
    required this.announcements,
    required this.onReload,
  });

  Future<void> _showEditorDialog(
    BuildContext context, {
    GroupAnnouncement? existing,
  }) async {
    final app = AppStateScope.of(context);
    final titleCtrl = TextEditingController(text: existing?.title ?? '');
    final contentCtrl = TextEditingController(text: existing?.content ?? '');
    bool pinned = existing?.pinned ?? announcements.isEmpty;
    bool busy = false;
    String errMsg = '';

    await showDialog<void>(
      context: context,
      builder: (ctx) => StatefulBuilder(
        builder: (ctx, setDlg) => AlertDialog(
          title: Text(existing == null ? '发布新群公告' : '编辑群公告'),
          content: SingleChildScrollView(
            child: Column(
              mainAxisSize: MainAxisSize.min,
              crossAxisAlignment: CrossAxisAlignment.stretch,
              children: [
                InlineBanner(text: errMsg, isError: true),
                TextField(
                  controller: titleCtrl,
                  maxLength: 60,
                  decoration: const InputDecoration(
                    labelText: '公告标题（可选）',
                    hintText: '例如：活动通知 / 群规说明',
                  ),
                ),
                const SizedBox(height: 8),
                TextField(
                  controller: contentCtrl,
                  maxLines: 6,
                  maxLength: 2000,
                  decoration: const InputDecoration(
                    labelText: '公告内容',
                    hintText: '支持多行分段排版…',
                  ),
                ),
                CheckboxListTile(
                  contentPadding: EdgeInsets.zero,
                  value: pinned,
                  onChanged: (v) => setDlg(() => pinned = v == true),
                  title: const Text('置顶显示在最前', style: TextStyle(fontSize: 13)),
                ),
              ],
            ),
          ),
          actions: [
            TextButton(
              onPressed: busy ? null : () => Navigator.pop(ctx),
              child: const Text('取消'),
            ),
            FilledButton(
              onPressed: busy
                  ? null
                  : () async {
                      final content = contentCtrl.text.trim();
                      final title = titleCtrl.text.trim();
                      if (content.isEmpty) {
                        setDlg(() => errMsg = '请输入群公告内容');
                        return;
                      }
                      setDlg(() {
                        busy = true;
                        errMsg = '';
                      });
                      try {
                        if (existing == null) {
                          await app.groupRepo.createAnnouncement(
                            group.id,
                            title: title,
                            content: content,
                            pinned: pinned,
                          );
                          app.showToast('新群公告已发布');
                        } else {
                          await app.groupRepo.updateAnnouncement(group.id, existing.id, {
                            'title': title,
                            'content': content,
                            'pinned': pinned,
                          });
                          app.showToast('群公告已更新');
                        }
                        if (ctx.mounted) Navigator.pop(ctx);
                        await app.loadGroupDetail(group.id);
                        await app.refreshAll();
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
              child: Text(busy ? '保存中…' : (existing == null ? '立即发布' : '保存修改')),
            ),
          ],
        ),
      ),
    );
    titleCtrl.dispose();
    contentCtrl.dispose();
  }

  Future<void> _togglePin(BuildContext context, GroupAnnouncement ann) async {
    final app = AppStateScope.of(context);
    try {
      await app.groupRepo.updateAnnouncement(group.id, ann.id, {'pinned': !ann.pinned});
      app.showToast(!ann.pinned ? '已置顶该公告' : '已取消置顶');
      await app.loadGroupDetail(group.id);
      await onReload();
    } catch (e) {
      app.showToast(e.toString());
    }
  }

  Future<void> _deleteAnnouncement(BuildContext context, GroupAnnouncement ann) async {
    final app = AppStateScope.of(context);
    final ok = await showConfirmDialog(
      context,
      title: '删除群公告',
      message: '确定删除${ann.title.isNotEmpty ? '「${ann.title}」' : '这条群公告'}？删除后无法恢复。',
      confirmText: '确认删除',
      danger: true,
    );
    if (!ok) return;
    try {
      await app.groupRepo.deleteAnnouncement(group.id, ann.id);
      app.showToast('已删除群公告');
      await app.loadGroupDetail(group.id);
      await app.refreshAll();
      await onReload();
    } catch (e) {
      app.showToast(e.toString());
    }
  }

  @override
  Widget build(BuildContext context) {
    final app = AppStateScope.of(context);
    return Card(
      child: Padding(
        padding: const EdgeInsets.all(14),
        child: Column(
          crossAxisAlignment: CrossAxisAlignment.start,
          children: [
            Row(
              children: [
                const Icon(Icons.campaign_rounded, size: 19, color: AppTheme.brand),
                const SizedBox(width: 6),
                Text(
                  '群公告（${announcements.length}）',
                  style: const TextStyle(fontSize: 15, fontWeight: FontWeight.w700),
                ),
                const Spacer(),
                if (group.isAdmin)
                  FilledButton.tonalIcon(
                    onPressed: () => _showEditorDialog(context),
                    icon: const Icon(Icons.add_rounded, size: 16),
                    label: const Text('发布新公告', style: TextStyle(fontSize: 12)),
                  ),
              ],
            ),
            const SizedBox(height: 10),
            if (announcements.isEmpty)
              const Padding(
                padding: EdgeInsets.symmetric(vertical: 12),
                child: Center(
                  child: Text('暂无群公告，支持发布多条公告并按需置顶', style: TextStyle(fontSize: 12.5, color: Colors.grey)),
                ),
              )
            else
              ...announcements.map((ann) {
                return Container(
                  margin: const EdgeInsets.only(bottom: 10),
                  padding: const EdgeInsets.all(12),
                  decoration: BoxDecoration(
                    borderRadius: BorderRadius.circular(12),
                    color: ann.pinned
                        ? AppTheme.brand.withValues(alpha: 0.09)
                        : Theme.of(context).colorScheme.surfaceContainerHighest.withValues(alpha: 0.45),
                    border: ann.pinned
                        ? Border.all(color: AppTheme.brand.withValues(alpha: 0.4))
                        : null,
                  ),
                  child: Column(
                    crossAxisAlignment: CrossAxisAlignment.start,
                    children: [
                      Row(
                        children: [
                          if (ann.pinned) ...[
                            Container(
                              padding: const EdgeInsets.symmetric(horizontal: 6, vertical: 2),
                              decoration: BoxDecoration(
                                color: AppTheme.brand,
                                borderRadius: BorderRadius.circular(5),
                              ),
                              child: const Text(
                                '置顶',
                                style: TextStyle(fontSize: 10, color: Colors.white, fontWeight: FontWeight.w700),
                              ),
                            ),
                            const SizedBox(width: 6),
                          ],
                          Expanded(
                            child: Text(
                              ann.title.isNotEmpty ? ann.title : '群公告',
                              maxLines: 1,
                              overflow: TextOverflow.ellipsis,
                              style: const TextStyle(fontSize: 13.5, fontWeight: FontWeight.w700),
                            ),
                          ),
                          IconButton(
                            tooltip: '复制',
                            visualDensity: VisualDensity.compact,
                            onPressed: () {
                              final txt = ann.title.isNotEmpty ? '【${ann.title}】\n${ann.content}' : ann.content;
                              Clipboard.setData(ClipboardData(text: txt));
                              app.showToast('已复制公告内容');
                            },
                            icon: const Icon(Icons.copy_rounded, size: 16),
                          ),
                          if (group.isAdmin) ...[
                            IconButton(
                              tooltip: ann.pinned ? '取消置顶' : '置顶公告',
                              visualDensity: VisualDensity.compact,
                              onPressed: () => _togglePin(context, ann),
                              icon: Icon(
                                ann.pinned ? Icons.push_pin_rounded : Icons.push_pin_outlined,
                                size: 17,
                                color: ann.pinned ? AppTheme.brand : Colors.grey,
                              ),
                            ),
                            IconButton(
                              tooltip: '编辑',
                              visualDensity: VisualDensity.compact,
                              onPressed: () => _showEditorDialog(context, existing: ann),
                              icon: const Icon(Icons.edit_outlined, size: 17),
                            ),
                            IconButton(
                              tooltip: '删除',
                              visualDensity: VisualDensity.compact,
                              onPressed: () => _deleteAnnouncement(context, ann),
                              icon: const Icon(Icons.delete_outline_rounded, size: 17, color: AppTheme.danger),
                            ),
                          ],
                        ],
                      ),
                      const SizedBox(height: 6),
                      SelectableText(
                        ann.content,
                        style: const TextStyle(fontSize: 13.5, height: 1.5),
                      ),
                      const SizedBox(height: 8),
                      Row(
                        children: [
                          Text(
                            '发布人：${ann.creatorName}',
                            style: const TextStyle(fontSize: 11, color: Colors.grey),
                          ),
                          const Spacer(),
                          Text(
                            formatTime(ann.updatedAt),
                            style: const TextStyle(fontSize: 11, color: Colors.grey),
                          ),
                        ],
                      ),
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

Future<void> showGroupAnnouncementsDialog(
  BuildContext context, {
  required GroupInfo group,
  VoidCallback? onManage,
}) async {
  final app = AppStateScope.of(context);
  List<GroupAnnouncement> list = [];
  try {
    list = await app.groupRepo.listAnnouncements(group.id);
  } catch (_) {}
  if (!context.mounted) return;
  await showDialog<void>(
    context: context,
    builder: (ctx) => AlertDialog(
      title: Text('群公告${list.isNotEmpty ? '（共 ${list.length} 条）' : ''}'),
      content: SizedBox(
        width: double.maxFinite,
        child: SingleChildScrollView(
          child: list.isEmpty
              ? Column(
                  crossAxisAlignment: CrossAxisAlignment.start,
                  mainAxisSize: MainAxisSize.min,
                  children: [
                    if (group.announcementUpdatedAt != null && group.announcementUpdatedAt! > 0)
                      Padding(
                        padding: const EdgeInsets.only(bottom: 8),
                        child: Text(
                          '更新时间：${formatTime(group.announcementUpdatedAt!)}',
                          style: const TextStyle(fontSize: 11, color: Colors.grey),
                        ),
                      ),
                    SelectableText(
                      group.announcement.isEmpty ? '暂无群公告' : group.announcement,
                      style: const TextStyle(fontSize: 14, height: 1.55),
                    ),
                  ],
                )
              : Column(
                  crossAxisAlignment: CrossAxisAlignment.stretch,
                  mainAxisSize: MainAxisSize.min,
                  children: list.map((ann) {
                    return Container(
                      margin: const EdgeInsets.only(bottom: 10),
                      padding: const EdgeInsets.all(10),
                      decoration: BoxDecoration(
                        borderRadius: BorderRadius.circular(10),
                        color: ann.pinned
                            ? AppTheme.brand.withValues(alpha: 0.09)
                            : Theme.of(ctx).colorScheme.surfaceContainerHighest.withValues(alpha: 0.45),
                        border: ann.pinned
                            ? Border.all(color: AppTheme.brand.withValues(alpha: 0.35))
                            : null,
                      ),
                      child: Column(
                        crossAxisAlignment: CrossAxisAlignment.start,
                        children: [
                          Row(
                            children: [
                              if (ann.pinned) ...[
                                Container(
                                  padding: const EdgeInsets.symmetric(horizontal: 5, vertical: 1),
                                  decoration: BoxDecoration(
                                    color: AppTheme.brand,
                                    borderRadius: BorderRadius.circular(4),
                                  ),
                                  child: const Text(
                                    '置顶',
                                    style: TextStyle(fontSize: 10, color: Colors.white, fontWeight: FontWeight.w700),
                                  ),
                                ),
                                const SizedBox(width: 6),
                              ],
                              Expanded(
                                child: Text(
                                  ann.title.isNotEmpty ? ann.title : '群公告',
                                  style: const TextStyle(fontSize: 13.5, fontWeight: FontWeight.w700),
                                ),
                              ),
                              IconButton(
                                visualDensity: VisualDensity.compact,
                                tooltip: '复制',
                                onPressed: () {
                                  final txt = ann.title.isNotEmpty ? '【${ann.title}】\n${ann.content}' : ann.content;
                                  Clipboard.setData(ClipboardData(text: txt));
                                  app.showToast('已复制群公告');
                                },
                                icon: const Icon(Icons.copy_rounded, size: 15),
                              ),
                            ],
                          ),
                          const SizedBox(height: 4),
                          SelectableText(ann.content, style: const TextStyle(fontSize: 13.5, height: 1.5)),
                          const SizedBox(height: 6),
                          Text(
                            '${ann.creatorName} · ${formatTime(ann.updatedAt)}',
                            style: const TextStyle(fontSize: 11, color: Colors.grey),
                          ),
                        ],
                      ),
                    );
                  }).toList(),
                ),
        ),
      ),
      actions: [
        if (group.isAdmin && onManage != null)
          TextButton(
            onPressed: () {
              Navigator.pop(ctx);
              onManage();
            },
            child: const Text('管理公告'),
          ),
        FilledButton(onPressed: () => Navigator.pop(ctx), child: const Text('知道了')),
      ],
    ),
  );
}
