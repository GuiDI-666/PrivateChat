import 'dart:math' as math;
import 'package:material_ui/material_ui.dart';
import '../../core/theme.dart';

class ChatGameCard extends StatelessWidget {
  final String kind; // dice | rps
  final String body;
  final Map<String, dynamic> meta;
  final bool pending;
  final int createdAt;

  const ChatGameCard({
    super.key,
    required this.kind,
    required this.body,
    required this.meta,
    required this.pending,
    required this.createdAt,
  });

  bool get _isFresh {
    final nowSec = DateTime.now().millisecondsSinceEpoch ~/ 1000;
    return (nowSec - createdAt).abs() <= 8;
  }

  int _parseDiceValue() {
    final game = meta['game'];
    if (game is Map) {
      final v = (game['value'] as num?)?.toInt();
      if (v != null && v >= 1 && v <= 6) return v;
    }
    final m = RegExp(r'([1-6])').firstMatch(body);
    return m != null ? int.parse(m.group(1)!) : 1;
  }

  (String choice, String label, String emoji) _parseRps() {
    final game = meta['game'];
    if (game is Map) {
      final c = (game['choice'] ?? '').toString();
      if (c == 'rock' || c == 'scissors' || c == 'paper') {
        final label = (game['label'] ?? (c == 'rock' ? '石头' : c == 'scissors' ? '剪刀' : '布')).toString();
        final emoji = (game['emoji'] ?? (c == 'rock' ? '✊' : c == 'scissors' ? '✌️' : '🖐️')).toString();
        return (c, label, emoji);
      }
    }
    if (body.contains('剪刀') || body.contains('✌')) return ('scissors', '剪刀', '✌️');
    if (body.contains('布') || body.contains('🖐') || body.contains('✋')) return ('paper', '布', '🖐️');
    return ('rock', '石头', '✊');
  }

  @override
  Widget build(BuildContext context) {
    final reduceMotion = MediaQuery.disableAnimationsOf(context);
    final animate = !reduceMotion && !pending && _isFresh;

    if (kind == 'dice') {
      final val = _parseDiceValue();
      final isRed = val == 1 || val == 4;
      final card = Container(
        padding: const EdgeInsets.symmetric(horizontal: 14, vertical: 10),
        decoration: BoxDecoration(
          color: Theme.of(context).cardColor,
          borderRadius: BorderRadius.circular(16),
          border: Border.all(color: Theme.of(context).dividerColor),
          boxShadow: [
            BoxShadow(
              color: Colors.black.withValues(alpha: 0.06),
              blurRadius: 10,
              offset: const Offset(0, 3),
            ),
          ],
        ),
        child: Column(
          mainAxisSize: MainAxisSize.min,
          children: [
            SizedBox(
              width: 58,
              height: 58,
              child: CustomPaint(
                painter: _DiceFacePainter(value: val, pending: pending),
              ),
            ),
            const SizedBox(height: 6),
            Container(
              padding: const EdgeInsets.symmetric(horizontal: 9, vertical: 2),
              decoration: BoxDecoration(
                color: (isRed && !pending ? const Color(0xFFDC2626) : AppTheme.brand).withValues(alpha: 0.13),
                borderRadius: BorderRadius.circular(999),
              ),
              child: Text(
                pending ? '掷骰中…' : '$val 点',
                style: TextStyle(
                  fontSize: 11.5,
                  fontWeight: FontWeight.w700,
                  color: isRed && !pending ? const Color(0xFFDC2626) : AppTheme.brand,
                ),
              ),
            ),
          ],
        ),
      );
      if (!animate) return card;
      return TweenAnimationBuilder<double>(
        tween: Tween(begin: 0.0, end: 1.0),
        duration: const Duration(milliseconds: 420),
        curve: Curves.easeOutBack,
        builder: (_, t, child) {
          final angle = (1.0 - t) * -math.pi * 0.65;
          final scale = 0.72 + 0.28 * t.clamp(0.0, 1.2);
          return Transform.rotate(
            angle: angle,
            child: Transform.scale(scale: scale, child: child),
          );
        },
        child: card,
      );
    }

    final (choice, label, emoji) = _parseRps();
    final Color accent = switch (choice) {
      'rock' => const Color(0xFFD97706),
      'scissors' => AppTheme.brand,
      _ => const Color(0xFF2563EB),
    };
    final card = Container(
      padding: const EdgeInsets.symmetric(horizontal: 14, vertical: 10),
      decoration: BoxDecoration(
        color: Theme.of(context).cardColor,
        borderRadius: BorderRadius.circular(16),
        border: Border.all(
          color: pending ? Theme.of(context).dividerColor : accent.withValues(alpha: 0.42),
        ),
        boxShadow: [
          BoxShadow(
            color: Colors.black.withValues(alpha: 0.06),
            blurRadius: 10,
            offset: const Offset(0, 3),
          ),
        ],
      ),
      child: Row(
        mainAxisSize: MainAxisSize.min,
        children: [
          Container(
            width: 48,
            height: 48,
            decoration: BoxDecoration(
              color: (pending ? Colors.grey : accent).withValues(alpha: 0.13),
              borderRadius: BorderRadius.circular(13),
            ),
            alignment: Alignment.center,
            child: Text(
              pending ? '✊' : emoji,
              style: const TextStyle(fontSize: 28, height: 1.1),
            ),
          ),
          const SizedBox(width: 12),
          Column(
            crossAxisAlignment: CrossAxisAlignment.start,
            mainAxisSize: MainAxisSize.min,
            children: [
              Text(
                pending ? '出拳中…' : label,
                style: TextStyle(
                  fontSize: 15.5,
                  fontWeight: FontWeight.w700,
                  color: pending ? Colors.grey : accent,
                ),
              ),
              const SizedBox(height: 2),
              const Text(
                '剪刀石头布',
                style: TextStyle(fontSize: 11, color: Colors.grey),
              ),
            ],
          ),
        ],
      ),
    );
    if (!animate) return card;
    return TweenAnimationBuilder<double>(
      tween: Tween(begin: 0.0, end: 1.0),
      duration: const Duration(milliseconds: 380),
      curve: Curves.easeOutBack,
      builder: (_, t, child) {
        final shake = math.sin(t * math.pi * 2) * (1.0 - t) * 0.2;
        final scale = 0.78 + 0.22 * t.clamp(0.0, 1.2);
        return Transform.rotate(
          angle: shake,
          child: Transform.scale(scale: scale, child: child),
        );
      },
      child: card,
    );
  }
}

class _DiceFacePainter extends CustomPainter {
  final int value;
  final bool pending;

  const _DiceFacePainter({required this.value, required this.pending});

  static const Map<int, List<Offset>> _pips = {
    1: [Offset(0.50, 0.50)],
    2: [Offset(0.28, 0.28), Offset(0.72, 0.72)],
    3: [Offset(0.28, 0.28), Offset(0.50, 0.50), Offset(0.72, 0.72)],
    4: [Offset(0.28, 0.28), Offset(0.72, 0.28), Offset(0.28, 0.72), Offset(0.72, 0.72)],
    5: [Offset(0.28, 0.28), Offset(0.72, 0.28), Offset(0.50, 0.50), Offset(0.28, 0.72), Offset(0.72, 0.72)],
    6: [
      Offset(0.28, 0.25),
      Offset(0.72, 0.25),
      Offset(0.28, 0.50),
      Offset(0.72, 0.50),
      Offset(0.28, 0.75),
      Offset(0.72, 0.75),
    ],
  };

  @override
  void paint(Canvas canvas, Size size) {
    final rect = Rect.fromLTWH(2, 2, size.width - 4, size.height - 4);
    final rrect = RRect.fromRectAndRadius(rect, Radius.circular(size.width * 0.22));
    final bgPaint = Paint()
      ..shader = const LinearGradient(
        begin: Alignment.topLeft,
        end: Alignment.bottomRight,
        colors: [Color(0xFFFFFFFF), Color(0xFFE2E8F0)],
      ).createShader(rect);
    canvas.drawRRect(rrect, bgPaint);

    final borderPaint = Paint()
      ..color = const Color(0xFFCBD5E1)
      ..style = PaintingStyle.stroke
      ..strokeWidth = 2.0;
    canvas.drawRRect(rrect, borderPaint);

    if (pending) {
      final dotPaint = Paint()..color = AppTheme.brand;
      for (final x in const [0.30, 0.50, 0.70]) {
        canvas.drawCircle(Offset(size.width * x, size.height * 0.50), size.width * 0.06, dotPaint);
      }
      return;
    }

    final isRed = value == 1 || value == 4;
    final pipPaint = Paint()..color = isRed ? const Color(0xFFDC2626) : const Color(0xFF1E293B);
    final radius = value == 1 ? size.width * 0.125 : size.width * 0.092;
    for (final p in _pips[value] ?? _pips[1]!) {
      canvas.drawCircle(Offset(size.width * p.dx, size.height * p.dy), radius, pipPaint);
    }
  }

  @override
  bool shouldRepaint(_DiceFacePainter oldDelegate) =>
      oldDelegate.value != value || oldDelegate.pending != pending;
}
