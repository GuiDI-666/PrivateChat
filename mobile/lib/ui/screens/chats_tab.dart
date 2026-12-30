import 'dart:async';
import 'package:material_ui/material_ui.dart';
import '../../core/theme.dart';
import '../../core/utils.dart';
import '../../models/models.dart';
import '../../state/app_state.dart';
import '../widgets/avatar_widget.dart';
import '../widgets/common_widgets.dart';
import 'chat_screen.dart';

class ChatsTab extends StatefulWidget {
  const ChatsTab({super.key});

  @override
  State<ChatsTab> createState() => _ChatsTabState();
}

class _ChatsTabState extends State<ChatsTab> {
  String _filter = 'all'; // all | unread | group | dm
  final _searchCtrl = TextEditingController();
  String _query = '';
  List<GlobalLocalSearchHit> _msgHits = [];
  Timer? _searchDebounce;

  @override
  void dispose() {
    _searchDebounce?.cancel();
    _searchCtrl.dispose();
    super.dispose();
  }

  void _onSearchChanged(String val) {
    setState(() => _query = val);
    _searchDebounce?.cancel();
    final q = val.trim();
    if (q.isEmpty) {
      setState(() => _msgHits = []);
      return;
    }
    final app = AppStateScope.of(context);
    _searchDebounce = Timer(const Duration(milliseconds: 140), () async {
      final hits = await app.chatRepo.searchAllLocalMessages(app.localScope, q, limit: 15);
      if (mounted && _query.trim() == q) {
        setState(() => _msgHits = hits);
      }
    });
  }

  void _openChat(String type, int id, {int? jumpServerId, String? jumpClientMsgId}) {
    final app = AppStateScope.of(context);
    app.openConversation(type, id);
    Navigator.of(context).push(
      MaterialPageRoute(
        builder: (_) => ChatScreen(
          targetType: type,
          targetId: id,
          initialJumpServerId: jumpServerId,
          initialJumpClientMsgId: jumpClientMsgId,
        ),
      ),
    );
  }

  Future<void> _showAddFriendSheet() => showAddFriendSheet(context);

  Future<void> _showGroupModal({int initialMode = 0, String initialJoinInput = ''}) =>
      showGroupActionSheet(
        context,
        initialMode: initialMode,
        initialJoinInput: initialJoinInput,
        onJoinedGroup: (gid) {
          if (mounted) _openChat('group', gid);
        },
      );

  void _showConvActions(ConversationSummary c) {
    final app = AppStateScope.of(context);
    showModalBottomSheet(
      context: context,
      builder: (ctx) => SafeArea(
        child: Column(
          mainAxisSize: MainAxisSize.min,
          children: [
            ListTile(
              leading: Icon(c.pinned ? Icons.push_pin_outlined : Icons.push_pin_rounded, color: AppTheme.brand),
              title: Text(c.pinned ? '取消置顶' : '置顶会话'),
              onTap: () {
                Navigator.pop(ctx);
                app.toggleConversationMeta(c, pinned: !c.pinned);
              },
            ),
            ListTile(
              leading: Icon(c.muted ? Icons.notifications_active_outlined : Icons.notifications_off_outlined),
              title: Text(c.muted ? '恢复消息提醒' : '开启免打扰'),
              onTap: () {
                Navigator.pop(ctx);
                app.toggleConversationMeta(c, muted: !c.muted);
              },
            ),
            if (c.unreadCount > 0)
              ListTile(
                leading: const Icon(Icons.done_all_rounded, color: AppTheme.brand),
                title: const Text('标记为已读'),
                onTap: () async {
                  Navigator.pop(ctx);
                  final lastId = c.lastMessage?.id ?? 0;
                  if (lastId > 0) {
                    try {
                      await app.chatRepo.markRead(
                        targetType: c.targetType,
                        targetId: c.targetId,
                        lastReadMsgId: lastId,
                      );
                    } catch (_) {}
                  }
                  await app.refreshAll();
                },
              ),
          ],
        ),
      ),
    );
  }

  @override
  Widget build(BuildContext context) {
    final app = AppStateScope.of(context);
    final q = _query.trim().toLowerCase();

    final list = app.conversations.where((c) {
      if (_filter == 'unread' && c.unreadCount <= 0) return false;
      if (_filter == 'group' && c.targetType != 'group') return false;
      if (_filter == 'dm' && c.targetType != 'dm') return false;
      if (q.isEmpty) return true;
      return c.title.toLowerCase().contains(q) ||
          c.groupNo.contains(q);
    }).toList()
      ..sort((a, b) {
        if (a.pinned != b.pinned) return a.pinned ? -1 : 1;
        return (b.lastMessage?.createdAt ?? 0).compareTo(a.lastMessage?.createdAt ?? 0);
      });

    final convTitles = <String, String>{};
    for (final c in app.conversations) {
      convTitles[c.key] = c.title;
    }

    final parsedSearch = parseGroupJoinInput(_query);
    final showQuickJoin = _query.trim().isNotEmpty &&
        looksLikeJoinCode(_query) &&
        !app.groups.any((g) => g.groupNo == parsedSearch.cleaned);

    final totalRows = (showQuickJoin ? 1 : 0) + list.length + (_msgHits.isNotEmpty ? 1 + _msgHits.length : 0);

    return Scaffold(
      appBar: AppBar(
        title: Row(
          children: [
            const Text('消息'),
            const SizedBox(width: 8),
            Container(
              width: 8,
              height: 8,
              decoration: BoxDecoration(
                shape: BoxShape.circle,
                color: app.wsConnected ? AppTheme.ok : AppTheme.danger,
              ),
            ),
          ],
        ),
        actions: [
          if (app.totalUnread > 0)
            IconButton(
              tooltip: '全部标为已读',
              onPressed: app.markAllConversationsRead,
              icon: const Icon(Icons.done_all_rounded),
            ),
          IconButton(
            tooltip: '添加好友',
            onPressed: _showAddFriendSheet,
            icon: const Icon(Icons.person_add_alt_1_rounded),
          ),
          IconButton(
            tooltip: '建群 / 加群',
            onPressed: _showGroupModal,
            icon: const Icon(Icons.add_circle_outline_rounded),
          ),
        ],
      ),
      body: Column(
        children: [
          if (app.showOfflineBanner)
            Container(
              width: double.infinity,
              padding: const EdgeInsets.symmetric(horizontal: 12, vertical: 7),
              color: AppTheme.danger.withValues(alpha: 0.12),
              child: Row(
                children: [
                  const Icon(Icons.wifi_off_rounded, size: 16, color: AppTheme.danger),
                  const SizedBox(width: 8),
                  const Expanded(
                    child: Text('实时消息连接断开，正在重连…', style: TextStyle(fontSize: 12, color: AppTheme.danger)),
                  ),
                  TextButton(
                    style: TextButton.styleFrom(visualDensity: VisualDensity.compact),
                    onPressed: app.reconnectRealtime,
                    child: const Text('立即重连', style: TextStyle(fontSize: 12)),
                  ),
                ],
              ),
            ),
          Padding(
            padding: const EdgeInsets.fromLTRB(12, 8, 12, 6),
            child: TextField(
              controller: _searchCtrl,
              onChanged: _onSearchChanged,
              decoration: InputDecoration(
                hintText: '搜索会话、群号或本机聊天记录…',
                prefixIcon: const Icon(Icons.search_rounded, size: 20),
                suffixIcon: _query.isNotEmpty
                    ? IconButton(
                        onPressed: () {
                          _searchCtrl.clear();
                          _onSearchChanged('');
                        },
                        icon: const Icon(Icons.close_rounded, size: 18),
                      )
                    : null,
                isDense: true,
              ),
            ),
          ),
          Padding(
            padding: const EdgeInsets.fromLTRB(12, 0, 12, 6),
            child: Row(
              children: [
                for (final item in const [
                  ('all', '全部'),
                  ('unread', '未读'),
                  ('group', '群聊'),
                  ('dm', '好友'),
                ])
                  Padding(
                    padding: const EdgeInsets.only(right: 6),
                    child: ChoiceChip(
                      label: Text(item.$2, style: const TextStyle(fontSize: 12)),
                      selected: _filter == item.$1,
                      visualDensity: VisualDensity.compact,
                      onSelected: (_) => setState(() => _filter = item.$1),
                    ),
                  ),
              ],
            ),
          ),
          Expanded(
            child: RefreshIndicator(
              onRefresh: app.refreshAll,
              child: totalRows == 0
                  ? ListView(
                      physics: const AlwaysScrollableScrollPhysics(),
                      children: [
                        SizedBox(
                          height: 360,
                          child: Center(
                            child: Column(
                              mainAxisSize: MainAxisSize.min,
                              children: [
                                Icon(
                                  Icons.chat_bubble_outline_rounded,
                                  size: 46,
                                  color: Theme.of(context).colorScheme.onSurfaceVariant.withValues(alpha: 0.45),
                                ),
                                const SizedBox(height: 10),
                                Text(
                                  _query.isNotEmpty ? '未找到匹配会话或聊天记录' : '暂无会话，点击右上角建群或加好友',
                                  style: TextStyle(
                                    color: Theme.of(context).colorScheme.onSurfaceVariant,
                                    fontSize: 13,
                                  ),
                                ),
                              ],
                            ),
                          ),
                        ),
                      ],
                    )
                  : ListView.builder(
                      physics: const AlwaysScrollableScrollPhysics(),
                      keyboardDismissBehavior: ScrollViewKeyboardDismissBehavior.onDrag,
                      scrollCacheExtent: const ScrollCacheExtent.pixels(400),
                      itemCount: totalRows,
                      itemBuilder: (ctx, index) {
                        int cursor = index;
                        if (showQuickJoin) {
                          if (cursor == 0) {
                            return Card(
                              margin: const EdgeInsets.fromLTRB(12, 4, 12, 8),
                              child: ListTile(
                                leading: Container(
                                  width: 40,
                                  height: 40,
                                  decoration: BoxDecoration(
                                    color: AppTheme.brand.withValues(alpha: 0.14),
                                    borderRadius: BorderRadius.circular(10),
                                  ),
                                  child: const Icon(Icons.group_add_rounded, color: AppTheme.brand),
                                ),
                                title: Text(
                                  parsedSearch.isGroupNo
                                      ? '通过群号 ${parsedSearch.cleaned} 加入群聊'
                                      : '通过邀请码 ${parsedSearch.cleaned} 加入群聊',
                                  style: const TextStyle(fontWeight: FontWeight.w600, fontSize: 14),
                                ),
                                subtitle: const Text('点击打开加群窗口并提交入群', style: TextStyle(fontSize: 12)),
                                trailing: FilledButton.tonal(
                                  onPressed: () {
                                    FocusScope.of(context).unfocus();
                                    _showGroupModal(initialMode: 1, initialJoinInput: parsedSearch.cleaned);
                                  },
                                  child: const Text('去加入'),
                                ),
                                onTap: () {
                                  FocusScope.of(context).unfocus();
                                  _showGroupModal(initialMode: 1, initialJoinInput: parsedSearch.cleaned);
                                },
                              ),
                            );
                          }
                          cursor--;
                        }

                        if (cursor < list.length) {
                          final c = list[cursor];
                          final draft = app.drafts['${app.localScope}:${c.key}'] ?? '';
                          final uid = app.user?.id ?? 0;
                          final convRoomId = c.targetType == 'group'
                              ? 'group:${c.targetId}'
                              : (uid > 0
                                  ? 'dm:${uid < c.targetId ? uid : c.targetId}-${uid > c.targetId ? uid : c.targetId}'
                                  : '');
                          final voicePeerCount = convRoomId.isNotEmpty ? (app.voiceRooms[convRoomId]?.length ?? 0) : 0;
                          final preview = messagePreviewText(
                            c.lastMessage,
                            fallback: c.targetType == 'group' ? '群号 ${c.groupNo}' : (c.subtitle.isNotEmpty ? c.subtitle : '点击开始聊天'),
                          );
                          return ListTile(
                            key: ValueKey('conv_${c.key}'),
                            tileColor: c.pinned ? AppTheme.brand.withValues(alpha: 0.04) : null,
                            leading: AvatarWidget(
                              name: c.title,
                              url: c.avatarUrl,
                              size: 46,
                              seed: '${c.targetType}${c.targetId}',
                              isGroup: c.targetType == 'group',
                              status: c.targetType == 'dm' ? c.status : null,
                              showStatus: c.targetType == 'dm',
                            ),
                            title: Row(
                              children: [
                                if (c.pinned)
                                  const Padding(
                                    padding: EdgeInsets.only(right: 4),
                                    child: Icon(Icons.push_pin_rounded, size: 13, color: AppTheme.brand),
                                  ),
                                Expanded(
                                  child: Row(
                                    children: [
                                      Flexible(
                                        child: Text(
                                          c.title,
                                          maxLines: 1,
                                          overflow: TextOverflow.ellipsis,
                                          style: const TextStyle(fontWeight: FontWeight.w600, fontSize: 15),
                                        ),
                                      ),
                                      if (voicePeerCount > 0) ...[
                                        const SizedBox(width: 6),
                                        Container(
                                          padding: const EdgeInsets.symmetric(horizontal: 5, vertical: 1),
                                          decoration: BoxDecoration(
                                            color: AppTheme.ok.withValues(alpha: 0.14),
                                            borderRadius: BorderRadius.circular(8),
                                          ),
                                          child: Row(
                                            mainAxisSize: MainAxisSize.min,
                                            children: [
                                              const Icon(Icons.call_rounded, size: 10, color: AppTheme.ok),
                                              const SizedBox(width: 2),
                                              Text(
                                                '$voicePeerCount',
                                                style: const TextStyle(
                                                  fontSize: 10,
                                                  color: AppTheme.ok,
                                                  fontWeight: FontWeight.w700,
                                                ),
                                              ),
                                            ],
                                          ),
                                        ),
                                      ],
                                    ],
                                  ),
                                ),
                                if (c.lastMessage != null)
                                  Text(
                                    formatTime(c.lastMessage!.createdAt),
                                    style: TextStyle(
                                      fontSize: 11,
                                      color: Theme.of(context).colorScheme.onSurfaceVariant,
                                    ),
                                  ),
                              ],
                            ),
                            subtitle: Row(
                              children: [
                                if (c.muted)
                                  Padding(
                                    padding: const EdgeInsets.only(right: 4),
                                    child: Icon(
                                      Icons.notifications_off_outlined,
                                      size: 13,
                                      color: Theme.of(context).colorScheme.onSurfaceVariant,
                                    ),
                                  ),
                                Expanded(
                                  child: draft.isNotEmpty
                                      ? RichText(
                                          maxLines: 1,
                                          overflow: TextOverflow.ellipsis,
                                          text: TextSpan(
                                            style: TextStyle(
                                              fontSize: 13,
                                              color: Theme.of(context).colorScheme.onSurfaceVariant,
                                            ),
                                            children: [
                                              const TextSpan(
                                                text: '[草稿] ',
                                                style: TextStyle(color: AppTheme.danger, fontWeight: FontWeight.w600),
                                              ),
                                              TextSpan(text: draft),
                                            ],
                                          ),
                                        )
                                      : Text(
                                          preview,
                                          maxLines: 1,
                                          overflow: TextOverflow.ellipsis,
                                          style: TextStyle(
                                            fontSize: 13,
                                            color: Theme.of(context).colorScheme.onSurfaceVariant,
                                          ),
                                        ),
                                ),
                                if (c.unreadCount > 0)
                                  Container(
                                    margin: const EdgeInsets.only(left: 6),
                                    padding: const EdgeInsets.symmetric(horizontal: 6, vertical: 2),
                                    decoration: BoxDecoration(
                                      color: c.muted ? Colors.grey : AppTheme.danger,
                                      borderRadius: BorderRadius.circular(12),
                                    ),
                                    child: Text(
                                      c.unreadCount > 99 ? '99+' : '${c.unreadCount}',
                                      style: const TextStyle(color: Colors.white, fontSize: 11, fontWeight: FontWeight.w600),
                                    ),
                                  ),
                              ],
                            ),
                            onTap: () => _openChat(c.targetType, c.targetId),
                            onLongPress: () => _showConvActions(c),
                          );
                        }
                        cursor -= list.length;

                        if (cursor == 0) {
                          return Padding(
                            padding: const EdgeInsets.fromLTRB(16, 14, 16, 6),
                            child: Text(
                              '本机聊天记录命中（${_msgHits.length}）',
                              style: const TextStyle(fontSize: 12, fontWeight: FontWeight.w700, color: AppTheme.brand),
                            ),
                          );
                        }
                        final hit = _msgHits[cursor - 1];
                        final title = convTitles[hit.convKey] ??
                            (hit.targetType == 'group' ? '群聊 #${hit.peerId}' : '私聊 #${hit.peerId}');
                        return ListTile(
                          key: ValueKey('hit_${hit.message.stableKey}'),
                          dense: true,
                          leading: const Icon(Icons.history_rounded, color: AppTheme.brand, size: 20),
                          title: Row(
                            children: [
                              Expanded(
                                child: Text(
                                  '$title · ${hit.message.senderName}',
                                  maxLines: 1,
                                  overflow: TextOverflow.ellipsis,
                                  style: const TextStyle(fontSize: 12.5, fontWeight: FontWeight.w600),
                                ),
                              ),
                              Text(formatTime(hit.message.createdAt), style: const TextStyle(fontSize: 11)),
                            ],
                          ),
                          subtitle: HighlightText(
                            text: hit.message.body,
                            query: _query,
                            maxLines: 1,
                            style: TextStyle(
                              fontSize: 13,
                              color: Theme.of(context).colorScheme.onSurfaceVariant,
                            ),
                          ),
                          onTap: () => _openChat(
                            hit.targetType,
                            hit.peerId,
                            jumpServerId: hit.message.id,
                            jumpClientMsgId: hit.message.clientMsgId,
                          ),
                        );
                      },
                    ),
            ),
          ),
        ],
      ),
    );
  }
}
