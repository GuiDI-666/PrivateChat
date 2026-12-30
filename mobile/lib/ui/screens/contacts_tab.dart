import 'package:material_ui/material_ui.dart';
import '../../core/theme.dart';
import '../../core/utils.dart';
import '../../models/models.dart';
import '../../state/app_state.dart';
import '../widgets/avatar_widget.dart';
import '../widgets/common_widgets.dart';
import 'chat_screen.dart';

class ContactsTab extends StatefulWidget {
  const ContactsTab({super.key});

  @override
  State<ContactsTab> createState() => _ContactsTabState();
}

class _ContactsTabState extends State<ContactsTab> {
  bool _onlineOnly = false;
  String _query = '';
  final _searchCtrl = TextEditingController();

  @override
  void dispose() {
    _searchCtrl.dispose();
    super.dispose();
  }

  void _openChat(String type, int id) {
    final app = AppStateScope.of(context);
    app.openConversation(type, id);
    Navigator.of(context).push(
      MaterialPageRoute(builder: (_) => ChatScreen(targetType: type, targetId: id)),
    );
  }

  Future<void> _manageFriend(FriendEntry f) async {
    final app = AppStateScope.of(context);
    final remarkCtrl = TextEditingController(text: f.remark);
    final groupCtrl = TextEditingController(text: f.groupName);

    await showModalBottomSheet(
      context: context,
      isScrollControlled: true,
      useSafeArea: true,
      builder: (ctx) => Padding(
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
                AvatarWidget(
                  name: f.nickname,
                  url: f.avatarUrl,
                  size: 44,
                  seed: f.userId.toString(),
                  status: f.status,
                  showStatus: true,
                ),
                const SizedBox(width: 12),
                Expanded(
                  child: Column(
                    crossAxisAlignment: CrossAxisAlignment.start,
                    children: [
                      Text(f.nickname, style: const TextStyle(fontSize: 16, fontWeight: FontWeight.w700)),
                      Text(
                        '${statusLabel(f.status)}${f.signature.isNotEmpty ? ' · ${f.signature}' : ''}',
                        maxLines: 1,
                        overflow: TextOverflow.ellipsis,
                        style: const TextStyle(fontSize: 12),
                      ),
                    ],
                  ),
                ),
              ],
            ),
            const SizedBox(height: 14),
            TextField(controller: remarkCtrl, decoration: const InputDecoration(labelText: '备注名（留空用原昵称）')),
            const SizedBox(height: 10),
            TextField(controller: groupCtrl, decoration: const InputDecoration(labelText: '好友分组')),
            const SizedBox(height: 14),
            Row(
              children: [
                Expanded(
                  child: FilledButton(
                    onPressed: () async {
                      try {
                        await app.chatRepo.updateFriend(f.userId, {
                          'remark': remarkCtrl.text.trim(),
                          'group_name': groupCtrl.text.trim().isEmpty ? '默认好友' : groupCtrl.text.trim(),
                        });
                        await app.refreshAll();
                        if (ctx.mounted) Navigator.pop(ctx);
                        app.showToast('好友信息已更新');
                      } catch (e) {
                        app.showToast(e.toString());
                      }
                    },
                    child: const Text('保存'),
                  ),
                ),
                const SizedBox(width: 8),
                OutlinedButton(
                  onPressed: () async {
                    try {
                      await app.chatRepo.updateFriend(f.userId, {'is_blocked': !f.isBlocked});
                      await app.refreshAll();
                      if (ctx.mounted) Navigator.pop(ctx);
                      app.showToast(f.isBlocked ? '已解除拉黑' : '已拉黑该好友');
                    } catch (e) {
                      app.showToast(e.toString());
                    }
                  },
                  child: Text(f.isBlocked ? '解拉黑' : '拉黑'),
                ),
                const SizedBox(width: 8),
                OutlinedButton(
                  style: OutlinedButton.styleFrom(foregroundColor: AppTheme.danger),
                  onPressed: () async {
                    final ok = await showConfirmDialog(
                      ctx,
                      title: '删除好友',
                      message: '确定删除好友「${f.displayName}」？',
                      confirmText: '删除',
                      danger: true,
                    );
                    if (!ok) return;
                    try {
                      await app.chatRepo.deleteFriend(f.userId);
                      await app.refreshAll();
                      if (ctx.mounted) Navigator.pop(ctx);
                      app.showToast('已删除好友');
                    } catch (e) {
                      app.showToast(e.toString());
                    }
                  },
                  child: const Text('删除'),
                ),
              ],
            ),
          ],
        ),
      ),
    );
    remarkCtrl.dispose();
    groupCtrl.dispose();
  }

  @override
  Widget build(BuildContext context) {
    final app = AppStateScope.of(context);
    final q = _query.trim().toLowerCase();
    final onlineCount = app.friends.where((f) => f.online).length;

    final filteredGroups = app.groups
        .where((g) => q.isEmpty || g.name.toLowerCase().contains(q) || g.groupNo.contains(q))
        .toList();

    final grouped = <String, List<FriendEntry>>{};
    for (final f in app.friends) {
      if (_onlineOnly && !f.online) continue;
      if (q.isNotEmpty &&
          !f.nickname.toLowerCase().contains(q) &&
          !f.remark.toLowerCase().contains(q)) {
        continue;
      }
      grouped.putIfAbsent(f.groupName.isEmpty ? '默认好友' : f.groupName, () => []).add(f);
    }

    return Scaffold(
      appBar: AppBar(
        title: const Text('联系人与群组'),
        actions: [
          IconButton(
            tooltip: '添加好友',
            onPressed: () => showAddFriendSheet(context),
            icon: const Icon(Icons.person_add_alt_1_rounded),
          ),
          IconButton(
            tooltip: '建群 / 加群',
            onPressed: () => showGroupActionSheet(
              context,
              onJoinedGroup: (gid) {
                if (mounted) _openChat('group', gid);
              },
            ),
            icon: const Icon(Icons.add_circle_outline_rounded),
          ),
        ],
      ),
      body: RefreshIndicator(
        onRefresh: app.refreshAll,
        child: ListView(
          physics: const AlwaysScrollableScrollPhysics(),
          keyboardDismissBehavior: ScrollViewKeyboardDismissBehavior.onDrag,
          padding: const EdgeInsets.fromLTRB(12, 8, 12, 24),
          children: [
            TextField(
              controller: _searchCtrl,
              onChanged: (v) => setState(() => _query = v),
              decoration: InputDecoration(
                hintText: '搜索好友昵称、备注或群聊…',
                prefixIcon: const Icon(Icons.search_rounded, size: 20),
                suffixIcon: _query.isNotEmpty
                    ? IconButton(
                        onPressed: () {
                          _searchCtrl.clear();
                          setState(() => _query = '');
                        },
                        icon: const Icon(Icons.close_rounded, size: 18),
                      )
                    : null,
                isDense: true,
              ),
            ),
            const SizedBox(height: 8),
            Row(
              children: [
                Text(
                  '在线好友 $onlineCount / ${app.friends.length}',
                  style: TextStyle(fontSize: 12, color: Theme.of(context).colorScheme.onSurfaceVariant),
                ),
                const Spacer(),
                ChoiceChip(
                  label: const Text('全部', style: TextStyle(fontSize: 12)),
                  selected: !_onlineOnly,
                  visualDensity: VisualDensity.compact,
                  onSelected: (_) => setState(() => _onlineOnly = false),
                ),
                const SizedBox(width: 6),
                ChoiceChip(
                  label: const Text('仅在线', style: TextStyle(fontSize: 12)),
                  selected: _onlineOnly,
                  visualDensity: VisualDensity.compact,
                  onSelected: (_) => setState(() => _onlineOnly = true),
                ),
              ],
            ),
            if (app.pendingGroupRequests.isNotEmpty) ...[
              const SizedBox(height: 12),
              Text(
                '待处理入群审批（${app.pendingGroupRequests.length}）',
                style: const TextStyle(fontSize: 12.5, fontWeight: FontWeight.w700, color: AppTheme.warn),
              ),
              const SizedBox(height: 6),
              ...app.pendingGroupRequests.map(
                (r) => Card(
                  margin: const EdgeInsets.only(bottom: 8),
                  shape: RoundedRectangleBorder(
                    borderRadius: BorderRadius.circular(14),
                    side: BorderSide(color: AppTheme.warn.withValues(alpha: 0.45)),
                  ),
                  child: Padding(
                    padding: const EdgeInsets.all(12),
                    child: Column(
                      crossAxisAlignment: CrossAxisAlignment.start,
                      children: [
                        Row(
                          children: [
                            AvatarWidget(
                              name: r.user.nickname,
                              url: r.user.avatarUrl,
                              size: 38,
                              seed: r.user.id.toString(),
                            ),
                            const SizedBox(width: 10),
                            Expanded(
                              child: Column(
                                crossAxisAlignment: CrossAxisAlignment.start,
                                children: [
                                  Text(r.user.nickname, style: const TextStyle(fontWeight: FontWeight.w600)),
                                  Text(
                                    '申请加入：${r.groupName.isNotEmpty ? r.groupName : '群聊 #${r.groupId}'}',
                                    style: const TextStyle(fontSize: 12, color: AppTheme.brand, fontWeight: FontWeight.w600),
                                  ),
                                  if (r.reason.isNotEmpty)
                                    Text('理由：${r.reason}', style: const TextStyle(fontSize: 12, color: Colors.grey)),
                                ],
                              ),
                            ),
                          ],
                        ),
                        const SizedBox(height: 10),
                        Row(
                          children: [
                            Expanded(
                              child: FilledButton(
                                onPressed: () async {
                                  try {
                                    await app.groupRepo.handleJoinRequest(r.groupId, r.id, accept: true);
                                    await app.refreshAll();
                                    app.showToast('已同意 ${r.user.nickname} 入群');
                                  } catch (e) {
                                    app.showToast(e.toString());
                                  }
                                },
                                child: const Text('同意'),
                              ),
                            ),
                            const SizedBox(width: 8),
                            Expanded(
                              child: OutlinedButton(
                                onPressed: () async {
                                  try {
                                    await app.groupRepo.handleJoinRequest(r.groupId, r.id, accept: false);
                                    await app.refreshAll();
                                    app.showToast('已拒绝入群申请');
                                  } catch (e) {
                                    app.showToast(e.toString());
                                  }
                                },
                                child: const Text('拒绝'),
                              ),
                            ),
                          ],
                        ),
                      ],
                    ),
                  ),
                ),
              ),
            ],
            if (app.friendRequests.isNotEmpty) ...[
              const SizedBox(height: 12),
              Text(
                '新的好友申请（${app.friendRequests.length}）',
                style: const TextStyle(fontSize: 12.5, fontWeight: FontWeight.w700, color: AppTheme.brand),
              ),
              const SizedBox(height: 6),
              ...app.friendRequests.map(
                (r) => Card(
                  margin: const EdgeInsets.only(bottom: 8),
                  child: Padding(
                    padding: const EdgeInsets.all(12),
                    child: Column(
                      crossAxisAlignment: CrossAxisAlignment.start,
                      children: [
                        Row(
                          children: [
                            AvatarWidget(
                              name: r.fromUser.nickname,
                              url: r.fromUser.avatarUrl,
                              size: 38,
                              seed: r.fromUser.id.toString(),
                            ),
                            const SizedBox(width: 10),
                            Expanded(
                              child: Column(
                                crossAxisAlignment: CrossAxisAlignment.start,
                                children: [
                                  Text(r.fromUser.nickname, style: const TextStyle(fontWeight: FontWeight.w600)),
                                  Text(r.greeting, style: const TextStyle(fontSize: 12)),
                                ],
                              ),
                            ),
                          ],
                        ),
                        const SizedBox(height: 10),
                        Row(
                          children: [
                            Expanded(
                              child: FilledButton(
                                onPressed: () async {
                                  try {
                                    await app.chatRepo.respondFriendRequest(r.id, accept: true);
                                    await app.refreshAll();
                                    app.showToast('已同意好友申请');
                                  } catch (e) {
                                    app.showToast(e.toString());
                                  }
                                },
                                child: const Text('同意'),
                              ),
                            ),
                            const SizedBox(width: 8),
                            Expanded(
                              child: OutlinedButton(
                                onPressed: () async {
                                  try {
                                    await app.chatRepo.respondFriendRequest(r.id, accept: false);
                                    await app.refreshAll();
                                    app.showToast('已拒绝申请');
                                  } catch (e) {
                                    app.showToast(e.toString());
                                  }
                                },
                                child: const Text('拒绝'),
                              ),
                            ),
                          ],
                        ),
                      ],
                    ),
                  ),
                ),
              ),
            ],
            const SizedBox(height: 12),
            Text(
              '我的群聊（${filteredGroups.length}）',
              style: TextStyle(fontSize: 12.5, fontWeight: FontWeight.w700, color: Theme.of(context).colorScheme.onSurfaceVariant),
            ),
            const SizedBox(height: 6),
            Card(
              child: filteredGroups.isEmpty
                  ? const Padding(
                      padding: EdgeInsets.all(16),
                      child: Text('暂无群聊', style: TextStyle(fontSize: 13)),
                    )
                  : Column(
                      children: filteredGroups
                          .map(
                            (g) => ListTile(
                              leading: AvatarWidget(
                                name: g.name,
                                url: g.avatarUrl,
                                size: 40,
                                seed: 'group${g.id}',
                                isGroup: true,
                              ),
                              title: Text(g.name, style: const TextStyle(fontWeight: FontWeight.w600)),
                              subtitle: Text('${g.memberCount} 人 · 群号 ${g.groupNo}', style: const TextStyle(fontSize: 12)),
                              trailing: const Icon(Icons.chevron_right_rounded),
                              onTap: () => _openChat('group', g.id),
                            ),
                          )
                          .toList(),
                    ),
            ),
            const SizedBox(height: 14),
            ...grouped.entries.map((entry) {
              final onCnt = entry.value.where((f) => f.online).length;
              return Card(
                margin: const EdgeInsets.only(bottom: 10),
                child: ExpansionTile(
                  initiallyExpanded: true,
                  title: Text('${entry.key}（$onCnt/${entry.value.length}）', style: const TextStyle(fontSize: 13.5, fontWeight: FontWeight.w600)),
                  children: entry.value
                      .map(
                        (f) => ListTile(
                          leading: AvatarWidget(
                            name: f.displayName,
                            url: f.avatarUrl,
                            size: 38,
                            seed: f.userId.toString(),
                            status: f.status,
                            showStatus: true,
                          ),
                          title: Row(
                            children: [
                              Flexible(
                                child: Text(f.displayName, overflow: TextOverflow.ellipsis, style: const TextStyle(fontWeight: FontWeight.w600)),
                              ),
                              if (f.isBlocked)
                                const Padding(
                                  padding: EdgeInsets.only(left: 6),
                                  child: Text('[拉黑]', style: TextStyle(fontSize: 11, color: AppTheme.danger)),
                                ),
                            ],
                          ),
                          subtitle: Text(
                            '${statusLabel(f.status)}${f.signature.isNotEmpty ? ' · ${f.signature}' : ''}',
                            maxLines: 1,
                            overflow: TextOverflow.ellipsis,
                            style: const TextStyle(fontSize: 12),
                          ),
                          trailing: IconButton(
                            icon: const Icon(Icons.more_horiz_rounded),
                            onPressed: () => _manageFriend(f),
                          ),
                          onTap: () => _openChat('dm', f.userId),
                        ),
                      )
                      .toList(),
                ),
              );
            }),
          ],
        ),
      ),
    );
  }
}
