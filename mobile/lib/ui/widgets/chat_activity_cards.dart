import 'package:material_ui/material_ui.dart';
import '../../core/theme.dart';
import '../../core/utils.dart';
import '../../state/app_state.dart';
import 'common_widgets.dart';

class ChatCheckinCard extends StatefulWidget {
  final int groupId;
  final Map<String, dynamic> card;

  const ChatCheckinCard({
    super.key,
    required this.groupId,
    required this.card,
  });

  @override
  State<ChatCheckinCard> createState() => _ChatCheckinCardState();
}

class _ChatCheckinCardState extends State<ChatCheckinCard> {
  final TextEditingController _noteCtrl = TextEditingController();
  // skipTraversal 防止进入群聊时 TextField 自动抢夺焦点导致视口跳到历史签到卡片
  final FocusNode _noteFocus = FocusNode(skipTraversal: true);
  bool _busy = false;

  @override
  void dispose() {
    _noteCtrl.dispose();
    _noteFocus.dispose();
    super.dispose();
  }

  @override
  Widget build(BuildContext context) {
    final app = AppStateScope.of(context);
    final card = widget.card;
    final date = (card['date'] ?? '').toString();
    final totalMembers = (card['total_members'] as num?)?.toInt() ?? 1;
    final checkedCount = (card['checked_in_count'] as num?)?.toInt() ?? 0;
    final checkedIds = ((card['checked_in_user_ids'] as List?) ?? const [])
        .map((e) => (e as num).toInt())
        .toList();
    final already = checkedIds.contains(app.user?.id);
    final isToday = date == localDateStr();
    final pct = totalMembers > 0 ? (checkedCount / totalMembers).clamp(0.0, 1.0) : 0.0;

    return Container(
      width: 268,
      padding: const EdgeInsets.all(12),
      decoration: BoxDecoration(
        color: Theme.of(context).cardColor,
        borderRadius: BorderRadius.circular(14),
        border: Border.all(color: AppTheme.brand.withValues(alpha: 0.35)),
      ),
      child: Column(
        crossAxisAlignment: CrossAxisAlignment.start,
        children: [
          Row(
            children: [
              const Icon(Icons.event_available_rounded, size: 17, color: AppTheme.brand),
              const SizedBox(width: 6),
              const Text('每日群签到', style: TextStyle(fontWeight: FontWeight.w700, fontSize: 14)),
              const Spacer(),
              Text(date, style: const TextStyle(fontSize: 11, color: Colors.grey)),
            ],
          ),
          const SizedBox(height: 8),
          LinearProgressIndicator(value: pct, minHeight: 6, borderRadius: BorderRadius.circular(4)),
          const SizedBox(height: 5),
          Text('今日已签 $checkedCount / $totalMembers 人', style: const TextStyle(fontSize: 11.5, color: Colors.grey)),
          const SizedBox(height: 10),
          if (already)
            Container(
              width: double.infinity,
              padding: const EdgeInsets.symmetric(vertical: 8),
              decoration: BoxDecoration(
                color: AppTheme.ok.withValues(alpha: 0.14),
                borderRadius: BorderRadius.circular(10),
              ),
              alignment: Alignment.center,
              child: const Text('今日已签到 ✓', style: TextStyle(color: AppTheme.ok, fontWeight: FontWeight.w600, fontSize: 13)),
            )
          else if (!isToday)
            const Text('该签到卡片已过期', style: TextStyle(fontSize: 12, color: Colors.grey))
          else ...[
            TextField(
              controller: _noteCtrl,
              focusNode: _noteFocus,
              maxLength: 40,
              decoration: const InputDecoration(
                hintText: '附言（选填）如：早安！',
                isDense: true,
                counterText: '',
              ),
            ),
            const SizedBox(height: 8),
            SizedBox(
              width: double.infinity,
              child: FilledButton(
                onPressed: _busy
                    ? null
                    : () async {
                        setState(() => _busy = true);
                        try {
                          await app.groupRepo.doCheckin(widget.groupId, note: _noteCtrl.text.trim());
                          _noteCtrl.clear();
                          app.showToast('签到成功！');
                        } catch (e) {
                          app.showToast(e.toString());
                        } finally {
                          if (mounted) setState(() => _busy = false);
                        }
                      },
                child: Text(_busy ? '签到中…' : '立即签到'),
              ),
            ),
          ],
        ],
      ),
    );
  }
}

class ChatPollCard extends StatelessWidget {
  final int groupId;
  final Map<String, dynamic> poll;

  const ChatPollCard({
    super.key,
    required this.groupId,
    required this.poll,
  });

  @override
  Widget build(BuildContext context) {
    final app = AppStateScope.of(context);
    final pollId = (poll['id'] ?? '').toString();
    final question = (poll['question'] ?? '群投票').toString();
    final closed = poll['closed'] == true;
    final multi = poll['multi_select'] == true;
    final anon = poll['anonymous'] == true;
    final opts = ((poll['options'] as List?) ?? const []).whereType<Map<String, dynamic>>().toList();
    int totalVotes = 0;
    for (final o in opts) {
      totalVotes += ((o['votes'] as List?) ?? const []).length;
    }

    final myVotedIndices = <int>{};
    for (int i = 0; i < opts.length; i++) {
      final idx = (opts[i]['index'] as num?)?.toInt() ?? i;
      final vs = ((opts[i]['votes'] as List?) ?? const []).map((v) => (v as num).toInt());
      if (vs.contains(app.user?.id)) myVotedIndices.add(idx);
    }

    return Container(
      width: 268,
      padding: const EdgeInsets.all(12),
      decoration: BoxDecoration(
        color: Theme.of(context).cardColor,
        borderRadius: BorderRadius.circular(14),
        border: Border.all(color: Theme.of(context).dividerColor),
      ),
      child: Column(
        crossAxisAlignment: CrossAxisAlignment.start,
        children: [
          Row(
            children: [
              const Icon(Icons.poll_rounded, size: 17, color: AppTheme.brand),
              const SizedBox(width: 6),
              Expanded(child: Text(question, style: const TextStyle(fontWeight: FontWeight.w700, fontSize: 14))),
            ],
          ),
          const SizedBox(height: 4),
          Text(
            '${multi ? '多选' : '单选'}${anon ? ' · 匿名' : ''}${closed ? ' · 已截止' : ' · 点击选项投票'}',
            style: const TextStyle(fontSize: 11, color: Colors.grey),
          ),
          const SizedBox(height: 8),
          ...opts.asMap().entries.map((e) {
            final idx = (e.value['index'] as num?)?.toInt() ?? e.key;
            final txt = (e.value['text'] ?? '').toString();
            final votes = ((e.value['votes'] as List?) ?? const []).map((v) => (v as num).toInt()).toList();
            final voted = votes.contains(app.user?.id);
            final ratio = totalVotes > 0 ? votes.length / totalVotes : 0.0;
            return Padding(
              padding: const EdgeInsets.only(bottom: 6),
              child: InkWell(
                borderRadius: BorderRadius.circular(10),
                onTap: closed
                    ? null
                    : () async {
                        try {
                          if (multi) {
                            final next = Set<int>.from(myVotedIndices);
                            if (next.contains(idx)) {
                              if (next.length <= 1) {
                                app.showToast('多选投票至少需保留 1 个选项');
                                return;
                              }
                              next.remove(idx);
                            } else {
                              next.add(idx);
                            }
                            await app.groupRepo.votePoll(groupId, pollId, next.toList()..sort());
                          } else {
                            await app.groupRepo.votePoll(groupId, pollId, [idx]);
                          }
                        } catch (err) {
                          app.showToast(err.toString());
                        }
                      },
                child: Container(
                  padding: const EdgeInsets.symmetric(horizontal: 10, vertical: 8),
                  decoration: BoxDecoration(
                    borderRadius: BorderRadius.circular(10),
                    border: Border.all(
                      color: voted ? AppTheme.brand : Theme.of(context).dividerColor,
                      width: voted ? 1.4 : 1,
                    ),
                    color: voted ? AppTheme.brand.withValues(alpha: 0.08) : null,
                  ),
                  child: Column(
                    crossAxisAlignment: CrossAxisAlignment.start,
                    children: [
                      Row(
                        children: [
                          Expanded(child: Text(txt, style: const TextStyle(fontSize: 13))),
                          Text('${votes.length} 票', style: const TextStyle(fontSize: 11.5, fontWeight: FontWeight.w600)),
                        ],
                      ),
                      const SizedBox(height: 4),
                      LinearProgressIndicator(value: ratio, minHeight: 4, borderRadius: BorderRadius.circular(3)),
                    ],
                  ),
                ),
              ),
            );
          }),
        ],
      ),
    );
  }
}

class ChatRaffleCard extends StatefulWidget {
  final int groupId;
  final Map<String, dynamic> raffle;

  const ChatRaffleCard({
    super.key,
    required this.groupId,
    required this.raffle,
  });

  @override
  State<ChatRaffleCard> createState() => _ChatRaffleCardState();
}

class _ChatRaffleCardState extends State<ChatRaffleCard> {
  bool _busy = false;

  @override
  Widget build(BuildContext context) {
    final app = AppStateScope.of(context);
    final raffle = widget.raffle;
    final rid = (raffle['id'] ?? '').toString();
    final title = (raffle['title'] ?? '群抽奖').toString();
    final prize = (raffle['prize'] ?? '').toString();
    final status = (raffle['status'] ?? 'open').toString();
    final entryCount = (raffle['entry_count'] as num?)?.toInt() ?? 0;
    final winnerCount = (raffle['winner_count'] as num?)?.toInt() ?? 1;
    final participants = ((raffle['participants'] as List?) ?? const []).whereType<Map<String, dynamic>>().toList();
    final winners = ((raffle['winners'] as List?) ?? const []).whereType<Map<String, dynamic>>().toList();
    final joined = participants.any((p) => (p['user_id'] as num?)?.toInt() == app.user?.id);
    final isAdmin = app.activeGroup?.isAdmin == true || (raffle['creator_id'] as num?)?.toInt() == app.user?.id;

    return Container(
      width: 268,
      padding: const EdgeInsets.all(12),
      decoration: BoxDecoration(
        color: Theme.of(context).cardColor,
        borderRadius: BorderRadius.circular(14),
        border: Border.all(color: AppTheme.warn.withValues(alpha: 0.45)),
      ),
      child: Column(
        crossAxisAlignment: CrossAxisAlignment.start,
        children: [
          Row(
            children: [
              const Icon(Icons.card_giftcard_rounded, size: 18, color: AppTheme.warn),
              const SizedBox(width: 6),
              Expanded(child: Text(title, style: const TextStyle(fontWeight: FontWeight.w700, fontSize: 14))),
            ],
          ),
          if (prize.isNotEmpty) ...[
            const SizedBox(height: 4),
            Text('奖品：$prize（抽 $winnerCount 人）', style: const TextStyle(fontSize: 12.5, color: AppTheme.warn, fontWeight: FontWeight.w600)),
          ],
          const SizedBox(height: 6),
          Text('已参与 $entryCount 人 · ${status == 'drawn' ? '已开奖' : status == 'cancelled' ? '已取消' : '报名中'}', style: const TextStyle(fontSize: 11.5, color: Colors.grey)),
          if (status == 'drawn' && winners.isNotEmpty) ...[
            const SizedBox(height: 8),
            Container(
              width: double.infinity,
              padding: const EdgeInsets.all(8),
              decoration: BoxDecoration(
                color: AppTheme.warn.withValues(alpha: 0.12),
                borderRadius: BorderRadius.circular(8),
              ),
              child: Text(
                '中奖名单：${winners.map((w) => w['nickname']).join('、')}',
                style: const TextStyle(fontSize: 12.5, fontWeight: FontWeight.w600),
              ),
            ),
          ],
          if (status == 'open') ...[
            const SizedBox(height: 10),
            Row(
              children: [
                Expanded(
                  child: FilledButton(
                    onPressed: (joined || _busy)
                        ? null
                        : () async {
                            setState(() => _busy = true);
                            try {
                              await app.groupRepo.joinRaffle(widget.groupId, rid);
                              app.showToast('已报名参与抽奖！');
                            } catch (e) {
                              app.showToast(e.toString());
                            } finally {
                              if (mounted) setState(() => _busy = false);
                            }
                          },
                    child: Text(joined ? '已报名 ✓' : '参与抽奖'),
                  ),
                ),
                if (isAdmin) ...[
                  const SizedBox(width: 8),
                  OutlinedButton(
                    onPressed: _busy
                        ? null
                        : () async {
                            final ok = await showConfirmDialog(
                              context,
                              title: '立即开奖',
                              message: '确定立即抽取「$title」的 $winnerCount 位中奖成员？',
                              confirmText: '确认开奖',
                            );
                            if (!ok) return;
                            setState(() => _busy = true);
                            try {
                              await app.groupRepo.drawRaffle(widget.groupId, rid);
                            } catch (e) {
                              app.showToast(e.toString());
                            } finally {
                              if (mounted) setState(() => _busy = false);
                            }
                          },
                    child: const Text('开奖'),
                  ),
                ],
              ],
            ),
          ],
        ],
      ),
    );
  }
}
