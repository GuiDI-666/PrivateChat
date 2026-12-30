import 'dart:io';
import 'dart:math' as math;
import 'package:cached_network_image/cached_network_image.dart';
import 'package:material_ui/material_ui.dart';
import 'package:path/path.dart' as p;
import 'package:path_provider/path_provider.dart';
import 'package:permission_handler/permission_handler.dart';
import '../../core/native_bridge.dart';
import '../../core/utils.dart';
import '../../state/app_state.dart';

class GalleryImageItem {
  final String rawUrl;
  final String fullUrl;
  final String filename;
  final String senderName;
  final int createdAt;

  const GalleryImageItem({
    required this.rawUrl,
    required this.fullUrl,
    required this.filename,
    required this.senderName,
    required this.createdAt,
  });
}

class ImageGalleryScreen extends StatefulWidget {
  final List<GalleryImageItem> items;
  final int initialIndex;

  const ImageGalleryScreen({
    super.key,
    required this.items,
    required this.initialIndex,
  });

  @override
  State<ImageGalleryScreen> createState() => _ImageGalleryScreenState();
}

class _ImageGalleryScreenState extends State<ImageGalleryScreen> {
  late final PageController _pageCtrl;
  late int _index;
  int _quarterTurns = 0;
  bool _saving = false;

  @override
  void initState() {
    super.initState();
    _index = widget.initialIndex.clamp(0, math.max(0, widget.items.length - 1));
    _pageCtrl = PageController(initialPage: _index);
  }

  @override
  void dispose() {
    _pageCtrl.dispose();
    super.dispose();
  }

  Future<void> _saveCurrent() async {
    if (_saving || widget.items.isEmpty) return;
    final app = AppStateScope.of(context);
    final item = widget.items[_index];
    setState(() => _saving = true);
    File? dest;
    try {
      // Android <= 9 requires legacy storage permission; Android 10+ uses MediaStore scoped storage directly
      if (Platform.isAndroid) {
        final st = await Permission.storage.status;
        if (st.isDenied) {
          await Permission.storage.request();
        }
      }
      final tmpDir = await getTemporaryDirectory();
      final rawName = item.filename.isNotEmpty ? item.filename : 'privatechat_${DateTime.now().millisecondsSinceEpoch}.png';
      final safeName = p.basename(rawName).replaceAll(RegExp(r'[^a-zA-Z0-9._\u4e00-\u9fa5-]'), '_');
      final finalName = safeName.isNotEmpty ? safeName : 'privatechat_${DateTime.now().millisecondsSinceEpoch}.png';
      dest = File(p.join(tmpDir.path, 'save_${DateTime.now().millisecondsSinceEpoch}_$finalName'));
      await app.chatRepo.downloadToFile(item.rawUrl, dest);
      await NativeBridge.saveImageToGallery(dest.path, finalName);
      app.showToast('图片已保存到系统相册 Pictures/PrivateChat');
    } catch (e) {
      app.showToast('保存失败：$e');
    } finally {
      if (dest != null) {
        try {
          if (await dest.exists()) await dest.delete();
        } catch (_) {}
      }
      if (mounted) setState(() => _saving = false);
    }
  }

  @override
  Widget build(BuildContext context) {
    final cur = widget.items[_index];
    return Scaffold(
      backgroundColor: Colors.black,
      appBar: AppBar(
        backgroundColor: Colors.black.withValues(alpha: 0.7),
        foregroundColor: Colors.white,
        title: Column(
          crossAxisAlignment: CrossAxisAlignment.start,
          children: [
            Text(
              widget.items.length > 1 ? '${_index + 1} / ${widget.items.length}' : '图片预览',
              style: const TextStyle(color: Colors.white, fontSize: 16),
            ),
            if (cur.senderName.isNotEmpty)
              Text(
                '${cur.senderName} · ${formatTime(cur.createdAt)}',
                style: const TextStyle(color: Colors.white70, fontSize: 11),
              ),
          ],
        ),
        actions: [
          IconButton(
            tooltip: '顺时针旋转 90°',
            onPressed: () => setState(() => _quarterTurns = (_quarterTurns + 1) % 4),
            icon: const Icon(Icons.rotate_right_rounded),
          ),
          IconButton(
            tooltip: '保存到相册',
            onPressed: _saving ? null : _saveCurrent,
            icon: _saving
                ? const SizedBox(width: 18, height: 18, child: CircularProgressIndicator(strokeWidth: 2, color: Colors.white))
                : const Icon(Icons.download_rounded),
          ),
        ],
      ),
      body: PageView.builder(
        controller: _pageCtrl,
        itemCount: widget.items.length,
        onPageChanged: (i) => setState(() {
          _index = i;
          _quarterTurns = 0;
        }),
        itemBuilder: (_, i) {
          final item = widget.items[i];
          return InteractiveViewer(
            minScale: 0.6,
            maxScale: 4.0,
            child: Center(
              child: RotatedBox(
                quarterTurns: i == _index ? _quarterTurns : 0,
                child: CachedNetworkImage(
                  imageUrl: item.fullUrl,
                  fit: BoxFit.contain,
                  placeholder: (_, _) => const CircularProgressIndicator(color: Colors.white),
                  errorWidget: (_, _, _) => const Column(
                    mainAxisSize: MainAxisSize.min,
                    children: [
                      Icon(Icons.broken_image_outlined, color: Colors.white54, size: 48),
                      SizedBox(height: 8),
                      Text('图片已超过 24h 留存期或加载失败', style: TextStyle(color: Colors.white70, fontSize: 13)),
                    ],
                  ),
                ),
              ),
            ),
          );
        },
      ),
    );
  }
}
