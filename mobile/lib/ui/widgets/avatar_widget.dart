import 'package:cached_network_image/cached_network_image.dart';
import 'package:material_ui/material_ui.dart';
import '../../core/utils.dart';
import '../../state/app_state.dart';

class AvatarWidget extends StatelessWidget {
  final String name;
  final String url;
  final double size;
  final String seed;
  final bool isGroup;
  final bool isBot;
  final String? status;
  final bool showStatus;

  const AvatarWidget({
    super.key,
    required this.name,
    this.url = '',
    this.size = 42,
    required this.seed,
    this.isGroup = false,
    this.isBot = false,
    this.status,
    this.showStatus = false,
  });

  @override
  Widget build(BuildContext context) {
    final app = AppStateScope.of(context);
    final bg = isBot ? const Color(0xFF0D9488) : avatarColor(seed);
    final resolved = url.isNotEmpty ? app.chatRepo.authFileUrl(url) : '';
    final radius = BorderRadius.circular(isGroup ? size * 0.26 : size * 0.5);

    Widget fallback = Container(
      width: size,
      height: size,
      decoration: BoxDecoration(color: bg, borderRadius: radius),
      alignment: Alignment.center,
      child: isBot
          ? Icon(Icons.smart_toy_rounded, color: Colors.white, size: size * 0.52)
          : Text(
              initials(name),
              style: TextStyle(
                color: Colors.white,
                fontWeight: FontWeight.w700,
                fontSize: size * 0.42,
              ),
            ),
    );

    final dpr = MediaQuery.devicePixelRatioOf(context);
    final cachePx = (size * dpr).round().clamp(48, 256);
    Widget avatar = resolved.isNotEmpty
        ? ClipRRect(
            borderRadius: radius,
            child: CachedNetworkImage(
              imageUrl: resolved,
              width: size,
              height: size,
              memCacheWidth: cachePx,
              memCacheHeight: cachePx,
              fit: BoxFit.cover,
              placeholder: (_, _) => fallback,
              errorWidget: (_, _, _) => fallback,
            ),
          )
        : fallback;

    if (!showStatus || status == null) return avatar;

    final dotSize = (size * 0.28).clamp(9.0, 13.0);
    return SizedBox(
      width: size,
      height: size,
      child: Stack(
        clipBehavior: Clip.none,
        children: [
          avatar,
          Positioned(
            right: -1,
            bottom: -1,
            child: Container(
              width: dotSize,
              height: dotSize,
              decoration: BoxDecoration(
                color: statusColor(status),
                shape: BoxShape.circle,
                border: Border.all(
                  color: Theme.of(context).scaffoldBackgroundColor,
                  width: 2,
                ),
              ),
            ),
          ),
        ],
      ),
    );
  }
}
