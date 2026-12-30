import 'package:material_ui/material_ui.dart';
import '../../core/theme.dart';
import '../../models/models.dart';
import '../../state/app_state.dart';
import 'avatar_widget.dart';

class IncomingCallOverlay extends StatelessWidget {
  const IncomingCallOverlay({super.key});

  @override
  Widget build(BuildContext context) {
    final app = AppStateScope.of(context);
    final invite = app.incomingVoiceInvite;
    if (invite == null) return const SizedBox.shrink();
    return _IncomingCallCard(
      invite: invite,
      onAccept: app.acceptIncomingVoice,
      onReject: app.rejectIncomingVoice,
    );
  }
}

class _IncomingCallCard extends StatefulWidget {
  final IncomingVoiceInvite invite;
  final VoidCallback onAccept;
  final VoidCallback onReject;

  const _IncomingCallCard({
    required this.invite,
    required this.onAccept,
    required this.onReject,
  });

  @override
  State<_IncomingCallCard> createState() => _IncomingCallCardState();
}

class _IncomingCallCardState extends State<_IncomingCallCard>
    with SingleTickerProviderStateMixin {
  late final AnimationController _pulseCtrl;

  @override
  void initState() {
    super.initState();
    _pulseCtrl = AnimationController(
      vsync: this,
      duration: const Duration(milliseconds: 1100),
    )..repeat(reverse: true);
  }

  @override
  void dispose() {
    _pulseCtrl.dispose();
    super.dispose();
  }

  @override
  Widget build(BuildContext context) {
    final invite = widget.invite;

    return SafeArea(
      bottom: false,
      child: Padding(
        padding: const EdgeInsets.only(top: 10),
        child: Material(
          elevation: 12,
          borderRadius: BorderRadius.circular(20),
          color: Theme.of(context).cardColor,
          child: Container(
            padding: const EdgeInsets.all(16),
            decoration: BoxDecoration(
              borderRadius: BorderRadius.circular(20),
              border: Border.all(color: AppTheme.ok, width: 2),
              boxShadow: [
                BoxShadow(
                  color: AppTheme.ok.withValues(alpha: 0.25),
                  blurRadius: 20,
                  spreadRadius: 2,
                ),
              ],
            ),
            child: Column(
              mainAxisSize: MainAxisSize.min,
              children: [
                Row(
                  children: [
                    AnimatedBuilder(
                      animation: _pulseCtrl,
                      builder: (_, child) => Container(
                        padding: const EdgeInsets.all(3),
                        decoration: BoxDecoration(
                          shape: BoxShape.circle,
                          border: Border.all(
                            color: AppTheme.ok.withValues(alpha: 0.35 + 0.65 * _pulseCtrl.value),
                            width: 2.5,
                          ),
                        ),
                        child: child,
                      ),
                      child: AvatarWidget(
                        name: invite.fromNickname,
                        url: invite.fromAvatarUrl,
                        size: 50,
                        seed: invite.fromUserId.toString(),
                      ),
                    ),
                    const SizedBox(width: 12),
                    Expanded(
                      child: Column(
                        crossAxisAlignment: CrossAxisAlignment.start,
                        children: [
                          const Row(
                            children: [
                              Icon(Icons.phone_in_talk_rounded, size: 15, color: AppTheme.ok),
                              SizedBox(width: 4),
                              Text(
                                '语音通话来电',
                                style: TextStyle(
                                  fontSize: 12,
                                  fontWeight: FontWeight.w700,
                                  color: AppTheme.ok,
                                ),
                              ),
                            ],
                          ),
                          const SizedBox(height: 2),
                          Text(
                            invite.fromNickname,
                            maxLines: 1,
                            overflow: TextOverflow.ellipsis,
                            style: const TextStyle(fontSize: 17, fontWeight: FontWeight.w700),
                          ),
                          const Text(
                            '正在邀请你进行私聊实时语音…',
                            maxLines: 1,
                            overflow: TextOverflow.ellipsis,
                            style: TextStyle(fontSize: 12, color: Colors.grey),
                          ),
                        ],
                      ),
                    ),
                  ],
                ),
                const SizedBox(height: 14),
                Row(
                  children: [
                    Expanded(
                      child: FilledButton.icon(
                        style: FilledButton.styleFrom(
                          backgroundColor: AppTheme.danger,
                          padding: const EdgeInsets.symmetric(vertical: 11),
                        ),
                        onPressed: widget.onReject,
                        icon: const Icon(Icons.call_end_rounded, size: 18),
                        label: const Text('拒接', style: TextStyle(fontWeight: FontWeight.w700)),
                      ),
                    ),
                    const SizedBox(width: 12),
                    Expanded(
                      child: FilledButton.icon(
                        style: FilledButton.styleFrom(
                          backgroundColor: AppTheme.ok,
                          padding: const EdgeInsets.symmetric(vertical: 11),
                        ),
                        onPressed: widget.onAccept,
                        icon: const Icon(Icons.call_rounded, size: 18),
                        label: const Text('立即接听', style: TextStyle(fontWeight: FontWeight.w700)),
                      ),
                    ),
                  ],
                ),
              ],
            ),
          ),
        ),
      ),
    );
  }
}
