import 'dart:convert';
import 'package:shared_preferences/shared_preferences.dart';
import '../models/models.dart';

class AccountVault {
  static const String _key = 'pc_saved_accounts_v1';

  static List<SavedAccount> _filter(List<SavedAccount> list, String serverInstanceId) {
    final sid = serverInstanceId.trim();
    if (sid.isEmpty) return list;
    return list.where((a) => a.serverInstanceId.isEmpty || a.serverInstanceId == sid).toList();
  }

  static Future<List<SavedAccount>> loadAll([String serverInstanceId = '']) async {
    final prefs = await SharedPreferences.getInstance();
    final raw = prefs.getString(_key);
    if (raw == null || raw.isEmpty) return [];
    try {
      final arr = jsonDecode(raw);
      if (arr is! List) return [];
      final parsed = arr
          .whereType<Map<String, dynamic>>()
          .map(SavedAccount.fromJson)
          .where((a) => a.account.trim().isNotEmpty)
          .toList();
      parsed.sort((a, b) => b.lastUsed.compareTo(a.lastUsed));
      return _filter(parsed.take(8).toList(), serverInstanceId);
    } catch (_) {
      return [];
    }
  }

  static Future<List<SavedAccount>> _saveAll(List<SavedAccount> list, String serverInstanceId) async {
    list.sort((a, b) => b.lastUsed.compareTo(a.lastUsed));
    final trimmed = list.take(8).toList();
    final prefs = await SharedPreferences.getInstance();
    await prefs.setString(_key, jsonEncode(trimmed.map((e) => e.toJson()).toList()));
    return _filter(trimmed, serverInstanceId);
  }

  static Future<List<SavedAccount>> upsert(
    UserProfile u, {
    String? token,
    String serverInstanceId = '',
  }) async {
    final all = await loadAll();
    final sid = serverInstanceId.trim();
    SavedAccount? existing;
    for (final x in all) {
      if (x.account == u.account && (sid.isEmpty || x.serverInstanceId.isEmpty || x.serverInstanceId == sid)) {
        existing = x;
        break;
      }
    }
    final nextItem = SavedAccount(
      userId: u.id,
      serverInstanceId: sid.isNotEmpty ? sid : (existing?.serverInstanceId ?? ''),
      account: u.account,
      nickname: u.nickname.isNotEmpty ? u.nickname : u.account,
      avatarUrl: u.avatarUrl,
      role: u.role,
      isServerOwner: u.isServerOwner,
      token: token ?? existing?.token,
      lastUsed: DateTime.now().millisecondsSinceEpoch,
    );
    final rest = all
        .where((x) => !(x.account == u.account && (sid.isEmpty || x.serverInstanceId.isEmpty || x.serverInstanceId == sid)))
        .toList();
    return _saveAll([nextItem, ...rest], sid);
  }

  static Future<List<SavedAccount>> clearToken(String account, [String serverInstanceId = '']) async {
    final sid = serverInstanceId.trim();
    final all = await loadAll();
    final next = all.map((x) {
      final match = x.account == account && (sid.isEmpty || x.serverInstanceId.isEmpty || x.serverInstanceId == sid);
      return match ? x.copyWith(clearToken: true) : x;
    }).toList();
    return _saveAll(next, sid);
  }

  static Future<List<SavedAccount>> remove(String account, [String serverInstanceId = '']) async {
    final sid = serverInstanceId.trim();
    final all = await loadAll();
    final next = all
        .where((x) => !(x.account == account && (sid.isEmpty || x.serverInstanceId.isEmpty || x.serverInstanceId == sid)))
        .toList();
    return _saveAll(next, sid);
  }
}
