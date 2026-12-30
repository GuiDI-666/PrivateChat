import 'dart:convert';
import 'package:flutter_test/flutter_test.dart';
import 'package:privatechat_mobile/core/constants.dart';
import 'package:privatechat_mobile/core/utils.dart';
import 'package:privatechat_mobile/services/api_client.dart';
import 'package:privatechat_mobile/services/app_updater.dart';

void main() {
  group('ApiClient security & header hygiene', () {
    test('authFileUrl only signs canonical /api/files/<id> paths and blocks query/origin injection', () {
      final api = ApiClient()
        ..configure(baseUrl: 'http://203.0.113.10:8090')
        ..setToken('secret_tok_123');

      expect(
        api.authFileUrl('/api/files/f_abc123.png'),
        'http://203.0.113.10:8090/api/files/f_abc123.png?token=secret_tok_123',
      );
      expect(
        api.authFileUrl('http://203.0.113.10:8090/api/files/f_abc123', download: true),
        'http://203.0.113.10:8090/api/files/f_abc123?token=secret_tok_123&download=1',
      );

      // Must reject external origins, traversal, query injection, and javascript: URIs
      expect(api.authFileUrl('https://evil.example/api/files/f_1'), '');
      expect(api.authFileUrl('/api/files/f_1?download=1&redirect=evil'), '');
      expect(api.authFileUrl('/api/files/../auth/me'), '');
      expect(api.authFileUrl('/api/files/f_1#frag'), '');
      expect(api.authFileUrl('javascript:alert(1)'), '');

      // Safe base64 raster data URLs pass through unchanged without leaking token
      const safeData = 'data:image/png;base64,iVBORw0KGgo=';
      expect(api.authFileUrl(safeData), safeData);
      // SVG data URLs must be rejected
      expect(api.authFileUrl('data:image/svg+xml;base64,PHN2Zz4='), '');

      api.dispose();
    });

    test('sanitizeHeaderValue strips non-ASCII characters for RFC 7230 HTTP header safety', () {
      expect(
        ApiClient.sanitizeHeaderValue('Android · Xiaomi 23078RKD5C'),
        'Android - Xiaomi 23078RKD5C',
      );
      expect(
        ApiClient.sanitizeHeaderValue('中文设备名称'),
        'PrivateChat Mobile',
      );
    });

    test('AppConstants.resolveAllowCustomServer locks release builds while preserving local debug testing', () {
      expect(AppConstants.resolveAllowCustomServer('', isDebugMode: false), isFalse);
      expect(AppConstants.resolveAllowCustomServer('', isDebugMode: true), isTrue);
      expect(AppConstants.resolveAllowCustomServer('true', isDebugMode: false), isTrue);
      expect(AppConstants.resolveAllowCustomServer('1', isDebugMode: false), isTrue);
      expect(AppConstants.resolveAllowCustomServer('false', isDebugMode: true), isFalse);
      expect(AppConstants.resolveAllowCustomServer('0', isDebugMode: true), isFalse);
    });
  });

  group('AppUpdater security boundaries', () {
    test('validates release download path, sha256 format, and APK filename sanitization', () {
      expect(AppUpdater.isSafeDownloadPath('/api/app/releases/22/download'), isTrue);
      expect(AppUpdater.isSafeDownloadPath('/api/app/releases/22/download?x=1'), isFalse);
      expect(AppUpdater.isSafeDownloadPath('https://evil.example/api/app/releases/1/download'), isFalse);
      expect(AppUpdater.isSafeDownloadPath('/api/app/releases/../1/download'), isFalse);

      expect(AppUpdater.isValidSha256('a' * 64), isTrue);
      expect(AppUpdater.isValidSha256('ABCDEF${'0' * 58}'), isTrue);
      expect(AppUpdater.isValidSha256('short'), isFalse);
      expect(AppUpdater.isValidSha256('z' * 64), isFalse);

      expect(AppUpdater.sanitizeApkFilename('../../evil name.apk'), 'evil_name.apk');
      expect(AppUpdater.sanitizeApkFilename('PrivateChat-1.4.5'), 'PrivateChat-1.4.5.apk');
      expect(AppUpdater.sanitizeApkFilename('..'), 'PrivateChat-update.apk');
    });
  });

  group('Anonymous poll vote merge', () {
    test('preserves self vote highlight on masked peer broadcasts and accepts own vote changes', () {
      final prevMeta = jsonEncode({
        'poll': {
          'id': 'poll_1',
          'anonymous': true,
          'options': [
            {'index': 0, 'text': 'A', 'votes': [42]},
            {'index': 1, 'text': 'B', 'votes': [-1]},
          ],
        },
      });
      final peerBroadcast = <String, dynamic>{
        'id': 'poll_1',
        'anonymous': true,
        'options': [
          {'index': 0, 'text': 'A', 'votes': [-1]},
          {'index': 1, 'text': 'B', 'votes': [-1, -1]},
        ],
      };
      final merged = mergeAnonymousPollVotes(prevMeta, peerBroadcast, 42);
      final opts = (merged['options'] as List).cast<Map<String, dynamic>>();
      expect(opts[0]['votes'], [42]);
      expect(opts[1]['votes'], [-1, -1]);

      final selfUpdate = <String, dynamic>{
        'id': 'poll_1',
        'anonymous': true,
        'options': [
          {'index': 0, 'text': 'A', 'votes': <int>[]},
          {'index': 1, 'text': 'B', 'votes': [-1, 42]},
        ],
      };
      final mergedSelf = mergeAnonymousPollVotes(prevMeta, selfUpdate, 42);
      final selfOpts = (mergedSelf['options'] as List).cast<Map<String, dynamic>>();
      expect(selfOpts[0]['votes'], isEmpty);
      expect(selfOpts[1]['votes'], [-1, 42]);
    });
  });
}
