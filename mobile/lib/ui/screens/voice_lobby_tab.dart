import 'package:material_ui/material_ui.dart';
import '../../core/theme.dart';
import '../../models/models.dart';
import '../../state/app_state.dart';
import '../widgets/avatar_widget.dart';

class VoiceLobbyTab extends StatelessWidget {
  const VoiceLobbyTab({super.key});

  ({String title, String avatarUrl, String seed}) _resolveDmInfo(AppState app, String rid, List<VoicePeer> peers) {
    final myId = app.user?.id ?? 0;
    final parts = rid.substring(3).split('-');
    if (parts.length == 2) {
      final a = int.tryParse(parts[0]) ?? 0;
      final b = int.tryParse(parts[1]) ?? 0;
      final peerId = a == myId ? b : a;
      final seed = peerId > 0 ? peerId.toString() : rid;
      for (final f in app.friends) {
        if (f.userId == peerId) {
          return (title: f.displayName, avatarUrl: f.avatarUrl, seed: seed);
        }
      }
      for (final c in app.conversations) {
        if (c.targetType == 'dm' && c.targetId == peerId) {
          return (title: c.title, avatarUrl: c.avatarUrl, seed: seed);
        }
      }
      for (final p in peers) {
        if (p.userId != myId && p.nickname.isNotEmpty) {
          return (title: p.nickname, avatarUrl: p.avatarUrl, seed: p.userId.toString());
        }
      }
      return (title: '私聊语音', avatarUrl: '', seed: seed);
    }
    return (title: '私聊语音', avatarUrl: '', seed: rid);
  }

  @override
  Widget build(BuildContext context) {
    final app = AppStateScope.of(context);
    final dmRooms = app.voiceRooms.entries
        .where((e) => e.key.startsWith('dm:') && e.value.isNotEmpty)
        .toList();

    return Scaffold(
      appBar: AppBar(title: const Text('语音频道大厅')),
      body: RefreshIndicator(
        onRefresh: app.refreshAll,
        child: dmRooms.isEmpty && app.groups.isEmpty
            ? ListView(
                children: const [
                  SizedBox(
                    height: 360,
                    child: Center(
                      child: Text('加入群聊或向好友发起私聊语音后，可在此一键进入语音频道', style: TextStyle(color: Colors.grey)),
                    ),
                  ),
                ],
              )
            : ListView(
                padding: const EdgeInsets.all(14),
                children: [
                  if (dmRooms.isNotEmpty) ...[
                    Padding(
                      padding: const EdgeInsets.only(bottom: 8, left: 4),
                      child: Text(
                        '进行中的私聊语音（${dmRooms.length}）',
                        style: const TextStyle(fontSize: 13, fontWeight: FontWeight.w700, color: AppTheme.ok),
                      ),
                    ),
                    ...dmRooms.map((entry) {
                      final rid = entry.key;
                      final peers = entry.value;
                      final dm = _resolveDmInfo(app, rid, peers);
                      final title = dm.title;
                      final inThis = app.voice.roomId == rid;
                      return Card(
                        margin: const EdgeInsets.only(bottom: 10),
                        shape: RoundedRectangleBorder(
                          borderRadius: BorderRadius.circular(14),
                          side: const BorderSide(color: AppTheme.ok, width: 1),
                        ),
                        child: Padding(
                          padding: const EdgeInsets.all(14),
                          child: Column(
                            crossAxisAlignment: CrossAxisAlignment.start,
                            children: [
                              Row(
                                children: [
                                  AvatarWidget(name: title, url: dm.avatarUrl, size: 40, seed: dm.seed),
                                  const SizedBox(width: 12),
                                  Expanded(
                                    child: Column(
                                      crossAxisAlignment: CrossAxisAlignment.start,
                                      children: [
                                        Text(title, style: const TextStyle(fontSize: 15, fontWeight: FontWeight.w700)),
                                        Text(
                                          '${peers.length} 人在私聊语音频道中',
                                          style: const TextStyle(fontSize: 12, color: AppTheme.ok),
                                        ),
                                      ],
                                    ),
                                  ),
                                  inThis
                                      ? OutlinedButton.icon(
                                          style: OutlinedButton.styleFrom(foregroundColor: AppTheme.danger),
                                          onPressed: app.voice.leave,
                                          icon: const Icon(Icons.call_end_rounded, size: 17),
                                          label: const Text('挂断'),
                                        )
                                      : FilledButton.icon(
                                          style: FilledButton.styleFrom(backgroundColor: AppTheme.ok),
                                          onPressed: () {
                                            if (app.user != null) {
                                              app.voice.join(
                                                roomId: rid,
                                                roomTitle: title,
                                                currentUserId: app.user!.id,
                                              );
                                            }
                                          },
                                          icon: const Icon(Icons.call_rounded, size: 17),
                                          label: const Text('接听'),
                                        ),
                                ],
                              ),
                              const SizedBox(height: 10),
                              Wrap(
                                spacing: 6,
                                runSpacing: 6,
                                children: peers
                                    .map(
                                      (p) => Chip(
                                        visualDensity: VisualDensity.compact,
                                        avatar: Icon(
                                          p.muted ? Icons.mic_off_rounded : Icons.mic_rounded,
                                          size: 14,
                                          color: p.muted ? Colors.grey : AppTheme.ok,
                                        ),
                                        label: Text(p.nickname, style: const TextStyle(fontSize: 12)),
                                        side: p.speaking ? const BorderSide(color: AppTheme.ok, width: 1.5) : null,
                                      ),
                                    )
                                    .toList(),
                              ),
                            ],
                          ),
                        ),
                      );
                    }),
                    const SizedBox(height: 6),
                  ],
                  if (app.groups.isNotEmpty) ...[
                    if (dmRooms.isNotEmpty)
                      const Padding(
                        padding: EdgeInsets.only(bottom: 8, left: 4),
                        child: Text(
                          '群语音频道',
                          style: TextStyle(fontSize: 13, fontWeight: FontWeight.w700, color: Colors.grey),
                        ),
                      ),
                    ...app.groups.map((g) {
                      final rid = 'group:${g.id}';
                      final peers = app.voiceRooms[rid] ?? const [];
                      final inThis = app.voice.roomId == rid;
                      return Card(
                        margin: const EdgeInsets.only(bottom: 10),
                        child: Padding(
                          padding: const EdgeInsets.all(14),
                          child: Column(
                            crossAxisAlignment: CrossAxisAlignment.start,
                            children: [
                              Row(
                                children: [
                                  AvatarWidget(name: g.name, url: g.avatarUrl, size: 42, seed: 'group${g.id}', isGroup: true),
                                  const SizedBox(width: 12),
                                  Expanded(
                                    child: Column(
                                      crossAxisAlignment: CrossAxisAlignment.start,
                                      children: [
                                        Text(g.name, style: const TextStyle(fontSize: 15, fontWeight: FontWeight.w700)),
                                        Text(
                                          peers.isNotEmpty ? '${peers.length} 人在麦上' : '当前空闲',
                                          style: TextStyle(
                                            fontSize: 12,
                                            color: peers.isNotEmpty ? AppTheme.ok : Colors.grey,
                                          ),
                                        ),
                                      ],
                                    ),
                                  ),
                                  inThis
                                      ? OutlinedButton.icon(
                                          style: OutlinedButton.styleFrom(foregroundColor: AppTheme.danger),
                                          onPressed: app.voice.leave,
                                          icon: const Icon(Icons.call_end_rounded, size: 17),
                                          label: const Text('挂断'),
                                        )
                                      : FilledButton.icon(
                                          onPressed: () {
                                            if (app.user != null) {
                                              app.voice.join(
                                                roomId: rid,
                                                roomTitle: g.name,
                                                currentUserId: app.user!.id,
                                              );
                                            }
                                          },
                                          icon: const Icon(Icons.headset_mic_rounded, size: 17),
                                          label: const Text('上麦'),
                                        ),
                                ],
                              ),
                              if (peers.isNotEmpty) ...[
                                const SizedBox(height: 10),
                                Wrap(
                                  spacing: 6,
                                  runSpacing: 6,
                                  children: peers
                                      .map(
                                        (p) => Chip(
                                          visualDensity: VisualDensity.compact,
                                          avatar: Icon(
                                            p.muted ? Icons.mic_off_rounded : Icons.mic_rounded,
                                            size: 14,
                                            color: p.muted ? Colors.grey : AppTheme.ok,
                                          ),
                                          label: Text(p.nickname, style: const TextStyle(fontSize: 12)),
                                          side: p.speaking ? const BorderSide(color: AppTheme.ok, width: 1.5) : null,
                                        ),
                                      )
                                      .toList(),
                                ),
                              ],
                            ],
                          ),
                        ),
                      );
                    }),
                  ],
                ],
              ),
      ),
    );
  }
}
