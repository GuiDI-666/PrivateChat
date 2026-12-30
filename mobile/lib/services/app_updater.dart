import 'dart:io';
import 'package:crypto/crypto.dart';
import 'package:path/path.dart' as p;
import 'package:path_provider/path_provider.dart';
import '../core/constants.dart';
import '../core/native_bridge.dart';
import '../core/utils.dart';
import '../models/models.dart';
import 'api_client.dart';

class UpdateCheckResult {
  final bool hasUpdate;
  final AppRelease? release;
  const UpdateCheckResult({required this.hasUpdate, this.release});
}

class AppUpdater {
  final ApiClient api;
  AppUpdater(this.api);

  Future<UpdateCheckResult> check() async {
    final res = await api.get(
      '/api/app/update?current=${Uri.encodeQueryComponent(AppConstants.appVersion)}&platform=${AppConstants.releasePlatform}',
    );
    final hasUpdate = res['has_update'] == true;
    final relJson = res['release'];
    if (hasUpdate && relJson is Map<String, dynamic>) {
      final rel = AppRelease.fromJson(relJson);
      if (compareSemver(rel.version, AppConstants.appVersion) > 0) {
        return UpdateCheckResult(hasUpdate: true, release: rel);
      }
    }
    return const UpdateCheckResult(hasUpdate: false);
  }

  static Future<bool> _hasValidApkMagic(File file) async {
    try {
      final len = await file.length();
      if (len < 1024) return false;
      final raf = await file.open();
      try {
        final hdr = await raf.read(4);
        return hdr.length == 4 && hdr[0] == 0x50 && hdr[1] == 0x4B && hdr[2] == 0x03 && hdr[3] == 0x04;
      } finally {
        await raf.close();
      }
    } catch (_) {
      return false;
    }
  }

  static bool isSafeDownloadPath(String rawPath) {
    return RegExp(r'^/api/app/releases/\d{1,18}/download$').hasMatch(rawPath.trim());
  }

  static bool isValidSha256(String rawSha) {
    return RegExp(r'^[a-f0-9]{64}$').hasMatch(rawSha.trim().toLowerCase());
  }

  static String sanitizeApkFilename(String rawFilename) {
    final base = p.basename(rawFilename.trim());
    var safe = base.replaceAll(RegExp(r'[^a-zA-Z0-9._-]'), '_');
    if (safe.isEmpty || safe == '.' || safe == '..') {
      safe = 'PrivateChat-update.apk';
    }
    return safe.toLowerCase().endsWith('.apk') ? safe : '$safe.apk';
  }

  Future<void> downloadVerifyAndInstall(
    AppRelease release, {
    required void Function(String stage, int downloaded, int total) onProgress,
  }) async {
    final dlPath = release.downloadUrl.trim();
    if (!isSafeDownloadPath(dlPath)) {
      throw Exception('更新包下载地址不符合安全规范');
    }
    final expectedSha = release.sha256.trim().toLowerCase();
    if (!isValidSha256(expectedSha)) {
      throw Exception('更新包缺少有效的 SHA-256 校验值，已拒绝安装');
    }

    final destName = sanitizeApkFilename(release.filename);
    final cacheDir = await getTemporaryDirectory();
    final updDir = Directory(p.join(cacheDir.path, 'updates'));
    if (await updDir.exists()) {
      // Auto-clean stale APKs and leftover .tmp files from previous/interrupted updates
      await for (final ent in updDir.list()) {
        if (ent is File) {
          final name = p.basename(ent.path);
          if ((name.endsWith('.apk') && name != destName) || name.endsWith('.tmp')) {
            try {
              await ent.delete();
            } catch (_) {}
          }
        }
      }
    } else {
      await updDir.create(recursive: true);
    }

    final dest = File(p.join(updDir.path, destName));

    bool alreadyCached = false;
    if (await dest.exists()) {
      onProgress('verifying', release.sizeBytes, release.sizeBytes);
      try {
        final existingDigest = (await sha256.bind(dest.openRead()).first).toString().toLowerCase();
        alreadyCached = existingDigest == expectedSha && await _hasValidApkMagic(dest);
      } catch (_) {
        alreadyCached = false;
      }
      if (!alreadyCached) {
        try {
          await dest.delete();
        } catch (_) {}
      }
    }

    if (!alreadyCached) {
      final tmpFile = File('${dest.path}.tmp');
      onProgress('downloading', 0, release.sizeBytes);
      try {
        await api.downloadToFile(
          dlPath,
          tmpFile,
          onProgress: (dl, tot) => onProgress('downloading', dl, tot > 0 ? tot : release.sizeBytes),
        );

        onProgress('verifying', release.sizeBytes, release.sizeBytes);
        final digest = await sha256.bind(tmpFile.openRead()).first;
        final actual = digest.toString().toLowerCase();
        if (actual != expectedSha) {
          throw Exception('安装包 SHA-256 完整性校验失败，已自动删除损坏文件');
        }
        if (!await _hasValidApkMagic(tmpFile)) {
          throw Exception('安装包文件头异常（非合法 APK），已自动删除并拒绝安装');
        }
        if (await dest.exists()) {
          await dest.delete();
        }
        await tmpFile.rename(dest.path);
      } catch (_) {
        try {
          if (await tmpFile.exists()) await tmpFile.delete();
        } catch (_) {}
        rethrow;
      }
    }

    onProgress('installing', release.sizeBytes, release.sizeBytes);
    await NativeBridge.installApk(dest.path);
  }
}
