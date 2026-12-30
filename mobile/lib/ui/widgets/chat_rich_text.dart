import 'package:flutter/gestures.dart';
import 'package:flutter/services.dart';
import 'package:material_ui/material_ui.dart';
import 'package:url_launcher/url_launcher.dart';
import '../../core/theme.dart';

class MessageRichText extends StatefulWidget {
  final String text;
  final bool isMe;
  final String myNick;
  final VoidCallback onCopyCode;
  final VoidCallback onLinkError;

  const MessageRichText({
    super.key,
    required this.text,
    required this.isMe,
    required this.myNick,
    required this.onCopyCode,
    required this.onLinkError,
  });

  @override
  State<MessageRichText> createState() => _MessageRichTextState();
}

class _MessageRichTextState extends State<MessageRichText> {
  final List<TapGestureRecognizer> _recognizers = [];

  void _disposeRecognizers() {
    for (final r in _recognizers) {
      r.dispose();
    }
    _recognizers.clear();
  }

  @override
  void dispose() {
    _disposeRecognizers();
    super.dispose();
  }

  @override
  Widget build(BuildContext context) {
    _disposeRecognizers();
    final isMe = widget.isMe;
    final myNick = widget.myNick;
    final baseColor = isMe ? Colors.white : Theme.of(context).colorScheme.onSurface;
    final parts = widget.text.split(RegExp(r'(```[\s\S]*?```)'));
    final blocks = <Widget>[];
    final codeRegex = RegExp(r'^```([a-zA-Z0-9_+#.-]*)\n?([\s\S]*?)```$');
    final trailingPunctRe = RegExp(r'[\u3000-\u303F\uFF00-\uFFEF,.)\]】》」\x27";；，。！？]+$');

    for (final seg in parts) {
      if (seg.isEmpty) continue;
      final cm = codeRegex.firstMatch(seg);
      if (cm != null) {
        final lang = (cm.group(1) ?? '').trim();
        final code = (cm.group(2) ?? '').trimRight();
        blocks.add(
          Container(
            margin: const EdgeInsets.symmetric(vertical: 4),
            decoration: BoxDecoration(
              color: isMe ? Colors.black26 : Theme.of(context).colorScheme.surfaceContainerHighest,
              borderRadius: BorderRadius.circular(10),
            ),
            child: Column(
              crossAxisAlignment: CrossAxisAlignment.stretch,
              children: [
                Padding(
                  padding: const EdgeInsets.symmetric(horizontal: 10, vertical: 4),
                  child: Row(
                    children: [
                      Text(
                        lang.isEmpty ? 'code' : lang,
                        style: TextStyle(fontSize: 10.5, fontFamily: 'monospace', color: baseColor.withValues(alpha: 0.75)),
                      ),
                      const Spacer(),
                      InkWell(
                        onTap: () {
                          Clipboard.setData(ClipboardData(text: code));
                          widget.onCopyCode();
                        },
                        child: Padding(
                          padding: const EdgeInsets.symmetric(horizontal: 4, vertical: 2),
                          child: Text('复制', style: TextStyle(fontSize: 11, color: isMe ? Colors.white : AppTheme.brand)),
                        ),
                      ),
                    ],
                  ),
                ),
                const Divider(height: 1),
                SingleChildScrollView(
                  scrollDirection: Axis.horizontal,
                  padding: const EdgeInsets.all(10),
                  child: SelectableText(
                    code,
                    style: TextStyle(fontSize: 12, fontFamily: 'monospace', color: baseColor),
                  ),
                ),
              ],
            ),
          ),
        );
        continue;
      }

      final tokenRe = RegExp(r'(https?://[^\s]+|@[^\s@]{1,20})');
      final spans = <InlineSpan>[];
      int last = 0;
      for (final m in tokenRe.allMatches(seg)) {
        if (m.start > last) {
          spans.add(TextSpan(text: seg.substring(last, m.start)));
        }
        final tok = m.group(0)!;
        if (tok.startsWith('http')) {
          final cleanUrl = tok.replaceFirst(trailingPunctRe, '');
          final trailing = tok.substring(cleanUrl.length);
          final rec = TapGestureRecognizer()
            ..onTap = () async {
              final uri = Uri.tryParse(cleanUrl);
              if (uri == null || (uri.scheme != 'http' && uri.scheme != 'https') || uri.host.isEmpty) {
                widget.onLinkError();
                return;
              }
              try {
                final ok = await launchUrl(uri, mode: LaunchMode.externalApplication);
                if (!ok) widget.onLinkError();
              } catch (_) {
                widget.onLinkError();
              }
            };
          _recognizers.add(rec);
          spans.add(
            TextSpan(
              text: cleanUrl,
              style: TextStyle(
                color: isMe ? const Color(0xFFCCFBF1) : AppTheme.brand,
                decoration: TextDecoration.underline,
              ),
              recognizer: rec,
            ),
          );
          if (trailing.isNotEmpty) spans.add(TextSpan(text: trailing));
        } else {
          final isAtMe = tok == '@$myNick' || tok == '@全体成员';
          spans.add(
            TextSpan(
              text: tok,
              style: TextStyle(
                fontWeight: FontWeight.w700,
                color: isAtMe ? (isMe ? Colors.yellowAccent : AppTheme.brand) : baseColor,
                backgroundColor: isAtMe ? (isMe ? Colors.white24 : AppTheme.brand.withValues(alpha: 0.14)) : null,
              ),
            ),
          );
        }
        last = m.end;
      }
      if (last < seg.length) spans.add(TextSpan(text: seg.substring(last)));
      blocks.add(
        RichText(
          text: TextSpan(
            style: TextStyle(fontSize: 14.5, height: 1.45, color: baseColor),
            children: spans,
          ),
        ),
      );
    }

    return Column(crossAxisAlignment: CrossAxisAlignment.start, children: blocks);
  }
}

class ChatAttachAction extends StatelessWidget {
  final IconData icon;
  final String label;
  final VoidCallback onTap;

  const ChatAttachAction({super.key, required this.icon, required this.label, required this.onTap});

  @override
  Widget build(BuildContext context) {
    return InkWell(
      borderRadius: BorderRadius.circular(12),
      onTap: onTap,
      child: SizedBox(
        width: 64,
        child: Column(
          mainAxisSize: MainAxisSize.min,
          children: [
            Container(
              width: 48,
              height: 48,
              decoration: BoxDecoration(
                color: AppTheme.brand.withValues(alpha: 0.12),
                borderRadius: BorderRadius.circular(14),
              ),
              child: Icon(icon, color: AppTheme.brand, size: 24),
            ),
            const SizedBox(height: 6),
            Text(label, style: const TextStyle(fontSize: 11.5)),
          ],
        ),
      ),
    );
  }
}
