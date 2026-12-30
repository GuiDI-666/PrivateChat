import 'package:material_ui/material_ui.dart';
import '../../core/theme.dart';
import '../../state/app_state.dart';

class VoiceBanner extends StatelessWidget {
  final VoidCallback? onTapOpenRoom;
  final bool includeTopSafeArea;
  const VoiceBanner({super.key, this.onTapOpenRoom, this.includeTopSafeArea = false});

  @override
  Widget build(BuildContext context) {
    final app = AppStateScope.of(context);
    final voice = app.voice;
    if (!voice.inVoice) return const SizedBox.shrink();

    final rid = voice.roomId ?? '';
    final peers = app.voiceRooms[rid] ?? const [];
    final isDM = rid.startsWith('dm:');
    final waitingPeer = isDM && peers.length <= 1;
    final statusText = switch (voice.connState) {
      'connected' => waitingPeer
          ? '等待对方接听 · ${voice.formattedDuration}'
          : '通话中 · ${voice.formattedDuration} · ${peers.isEmpty ? 1 : peers.length} 人',
      'reconnecting' => '音频重连中…',
      _ => '正在连接语音频道…',
    };

    final inner = InkWell(
      onTap: onTapOpenRoom,
      child: Container(
        padding: const EdgeInsets.symmetric(horizontal: 12, vertical: 8),
        decoration: BoxDecoration(
          border: Border(
            bottom: BorderSide(color: AppTheme.brand.withValues(alpha: 0.25)),
          ),
        ),
        child: Row(
          children: [
            Container(
              width: 30,
              height: 30,
              decoration: BoxDecoration(
                color: AppTheme.ok.withValues(alpha: 0.16),
                shape: BoxShape.circle,
              ),
              child: const Icon(Icons.graphic_eq_rounded, color: AppTheme.ok, size: 18),
            ),
            const SizedBox(width: 10),
            Expanded(
              child: Column(
                crossAxisAlignment: CrossAxisAlignment.start,
                mainAxisSize: MainAxisSize.min,
                children: [
                  Text(
                    voice.roomTitle.isNotEmpty ? voice.roomTitle : '实时语音频道',
                    maxLines: 1,
                    overflow: TextOverflow.ellipsis,
                    style: const TextStyle(fontSize: 13, fontWeight: FontWeight.w600),
                  ),
                  Text(
                    voice.error ?? statusText,
                    maxLines: 1,
                    overflow: TextOverflow.ellipsis,
                    style: TextStyle(
                      fontSize: 11,
                      color: voice.error != null || voice.connState == 'reconnecting'
                          ? AppTheme.warn
                          : AppTheme.ok,
                    ),
                  ),
                ],
              ),
            ),
            if (voice.connState == 'reconnecting')
              IconButton(
                tooltip: '重连语音',
                visualDensity: VisualDensity.compact,
                onPressed: voice.reconnect,
                icon: const Icon(Icons.refresh_rounded, color: AppTheme.warn, size: 20),
              ),
            IconButton(
              tooltip: voice.muted ? '取消静音' : '静音',
              visualDensity: VisualDensity.compact,
              onPressed: voice.toggleMute,
              icon: Icon(
                voice.muted ? Icons.mic_off_rounded : Icons.mic_rounded,
                color: voice.muted ? AppTheme.danger : AppTheme.brand,
                size: 20,
              ),
            ),
            IconButton(
              tooltip: voice.speakerOn ? '切换听筒' : '切换扬声器',
              visualDensity: VisualDensity.compact,
              onPressed: voice.toggleSpeaker,
              icon: Icon(
                voice.speakerOn ? Icons.volume_up_rounded : Icons.hearing_rounded,
                size: 20,
              ),
            ),
            IconButton(
              tooltip: '退出语音',
              visualDensity: VisualDensity.compact,
              onPressed: voice.leave,
              icon: const Icon(Icons.call_end_rounded, color: AppTheme.danger, size: 20),
            ),
          ],
        ),
      ),
    );

    return Material(
      color: Color.alphaBlend(
        AppTheme.brand.withValues(alpha: 0.12),
        Theme.of(context).appBarTheme.backgroundColor ?? Theme.of(context).scaffoldBackgroundColor,
      ),
      child: includeTopSafeArea ? SafeArea(bottom: false, child: inner) : inner,
    );
  }
}
