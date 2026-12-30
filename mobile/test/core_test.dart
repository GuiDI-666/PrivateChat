import 'package:flutter_test/flutter_test.dart';
import 'package:shared_preferences/shared_preferences.dart';
import 'package:privatechat_mobile/core/utils.dart';
import 'package:privatechat_mobile/models/models.dart';
import 'package:privatechat_mobile/services/account_vault.dart';
import 'package:privatechat_mobile/services/api_client.dart';

void main() {
  group('core/utils.dart helpers', () {
    test('compareSemver compares versions accurately', () {
      expect(compareSemver('1.1.0', '1.0.0'), 1);
      expect(compareSemver('1.0.0', '1.0.1'), -1);
      expect(compareSemver('v2.3.4', '2.3.4'), 0);
      expect(compareSemver('1.10.0', '1.2.9'), 1);
      expect(compareSemver('bad', '1.0.0'), -1);
    });

    test('formatBytes and formatCountdown handle all ranges', () {
      expect(formatBytes(500), '500 B');
      expect(formatBytes(2048), '2.0 KB');
      expect(formatBytes(3 * 1024 * 1024), '3.0 MB');
      expect(formatCountdown(null), '永久保留');
      final now = DateTime.now().millisecondsSinceEpoch ~/ 1000;
      expect(formatCountdown(now - 5), '即将清理');
      expect(formatCountdown(now + 90000), contains('1天1小时后删除'));
    });

    test('makeLocalScope and convKeyFor keep data strictly isolated', () {
      expect(makeLocalScope('srv_abc', 7), 'srv_abc:u7');
      expect(makeLocalScope('', 7), 'default:u7');
      expect(convKeyFor(10, 'group', 5, 99), 'group:5');
      expect(convKeyFor(10, 'dm', 20, 10), 'dm:20');
      expect(convKeyFor(10, 'dm', 10, 20), 'dm:20');
    });

    test('generateClientRecoveryKey matches XXXX-XXXX-XXXX-XXXX format', () {
      final k = generateClientRecoveryKey();
      expect(RegExp(r'^[A-Z2-9]{4}-[A-Z2-9]{4}-[A-Z2-9]{4}-[A-Z2-9]{4}$').hasMatch(k), isTrue);
    });

    test('formatConversationMarkdown masks recalled messages and formats kinds', () {
      final md = formatConversationMarkdown('测试群', [
        const ChatMessage(
          id: 1,
          clientMsgId: 'c1',
          targetType: 'group',
          targetId: 1,
          senderId: 2,
          senderName: 'Alice',
          kind: 'text',
          body: 'Hello mobile',
          createdAt: 1700000000,
        ),
        const ChatMessage(
          id: 2,
          clientMsgId: 'c2',
          targetType: 'group',
          targetId: 1,
          senderId: 3,
          senderName: 'Bob',
          kind: 'text',
          body: 'hidden',
          recalled: true,
          createdAt: 1700000060,
        ),
        const ChatMessage(
          id: 3,
          clientMsgId: 'c3',
          targetType: 'group',
          targetId: 1,
          senderId: 0,
          senderKind: 'system',
          senderName: '系统',
          kind: 'checkin',
          body: '每日签到',
          createdAt: 1700000120,
        ),
      ]);
      expect(md, contains('# 测试群 - 聊天记录导出'));
      expect(md, contains('Hello mobile'));
      expect(md, contains('*[消息已撤回]*'));
      expect(md, isNot(contains('hidden')));
      expect(md, contains('[每日群签到] 每日签到'));
    });
  });

  group('AccountVault multi-server isolation', () {
    setUp(() {
      SharedPreferences.setMockInitialValues({});
    });

    test('isolates identical accounts across server_instance_id', () async {
      await AccountVault.upsert(
        const UserProfile(id: 1, account: 'same', nickname: 'User A'),
        token: 'tok_A',
        serverInstanceId: 'srv_A',
      );
      await AccountVault.upsert(
        const UserProfile(id: 9, account: 'same', nickname: 'User B'),
        token: 'tok_B',
        serverInstanceId: 'srv_B',
      );

      final a1 = await AccountVault.loadAll('srv_A');
      final b1 = await AccountVault.loadAll('srv_B');
      expect(a1.length, 1);
      expect(a1.first.token, 'tok_A');
      expect(b1.length, 1);
      expect(b1.first.token, 'tok_B');

      await AccountVault.clearToken('same', 'srv_A');
      expect((await AccountVault.loadAll('srv_A')).first.token, isNull);
      expect((await AccountVault.loadAll('srv_B')).first.token, 'tok_B');

      await AccountVault.remove('same', 'srv_A');
      expect(await AccountVault.loadAll('srv_A'), isEmpty);
      expect((await AccountVault.loadAll('srv_B')).length, 1);
    });
  });

  group('ApiClient header sanitization', () {
    test('strips non-ASCII characters such as middle dot and CJK for RFC 7230 headers', () {
      final sanitized = ApiClient.sanitizeHeaderValue('Android · Xiaomi 23078RKD5C');
      expect(sanitized, 'Android - Xiaomi 23078RKD5C');
      expect(RegExp(r'^[\x20-\x7E]+$').hasMatch(sanitized), isTrue);

      final cjk = ApiClient.sanitizeHeaderValue('小米手机');
      expect(cjk, 'PrivateChat Mobile');
    });
  });

  group('Group join input parsing and labels', () {
    test('parseGroupJoinInput cleans prefixes, spaces, hashes and distinguishes group_no vs invite_code', () {
      final p1 = parseGroupJoinInput(' 1234567 ');
      expect(p1.cleaned, '1234567');
      expect(p1.isGroupNo, isTrue);

      final p2 = parseGroupJoinInput('群号：#123 4567');
      expect(p2.cleaned, '1234567');
      expect(p2.isGroupNo, isTrue);

      final p3 = parseGroupJoinInput('邀请码: AB12CD34');
      expect(p3.cleaned, 'AB12CD34');
      expect(p3.isGroupNo, isFalse);

      expect(looksLikeJoinCode('1234567'), isTrue);
      expect(looksLikeJoinCode('AB12CD34'), isTrue);
      expect(looksLikeJoinCode('红岸基地总部'), isFalse);
      expect(joinModeLabel('open'), contains('自由加入'));
      expect(raffleStatusLabel('drawn'), '已开奖');
    });
  });

  group('ApiClient authFileUrl security', () {
    test('never leaks token to 3rd-party URLs or unsafe schemes and allows same-origin /api/files/', () {
      final api = ApiClient()..setToken('secret_tok_123');
      addTearDown(api.dispose);

      expect(api.authFileUrl('https://evil.example/pixel.png'), '');
      expect(api.authFileUrl('http://evil.example/api/files/f_1'), '');
      expect(api.authFileUrl('javascript:alert(1)'), '');
      expect(api.authFileUrl('/api/files/../../etc/passwd'), '');
      expect(api.authFileUrl('data:image/svg+xml;base64,PHN2Zz4='), '');

      final okUrl = api.authFileUrl('/api/files/f_abc123', download: true);
      expect(okUrl, contains('/api/files/f_abc123?token=secret_tok_123&download=1'));

      const pngData = 'data:image/png;base64,iVBORw0KGgo=';
      expect(api.authFileUrl(pngData), pngData);
    });
  });
}
