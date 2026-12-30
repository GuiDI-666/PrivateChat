import 'package:path/path.dart' as p;
import 'package:sqflite/sqflite.dart';
import '../core/utils.dart';
import '../models/models.dart';

class LocalMessageDB {
  static Database? _db;
  static Future<Database>? _opening;

  static Future<Database> _open() {
    if (_db != null && _db!.isOpen) return Future.value(_db!);
    final inFlight = _opening;
    if (inFlight != null) return inFlight;
    final fut = _openInternal();
    _opening = fut;
    fut.whenComplete(() {
      if (identical(_opening, fut)) _opening = null;
    });
    return fut;
  }

  static Future<Database> _openInternal() async {
    final dbDir = await getDatabasesPath();
    final dbPath = p.join(dbDir, 'privatechat_mobile_v1.db');
    _db = await openDatabase(
      dbPath,
      version: 2,
      onConfigure: (db) async {
        await db.rawQuery('PRAGMA journal_mode = WAL');
        await db.rawQuery('PRAGMA synchronous = NORMAL');
        await db.rawQuery('PRAGMA temp_store = MEMORY');
        await db.rawQuery('PRAGMA cache_size = -8000');
      },
      onCreate: (db, version) async {
        await db.execute('''
CREATE TABLE local_messages (
  msg_key TEXT PRIMARY KEY,
  scope_key TEXT NOT NULL,
  owner_id INTEGER NOT NULL,
  conv_key TEXT NOT NULL,
  server_id INTEGER NOT NULL,
  client_msg_id TEXT NOT NULL,
  target_type TEXT NOT NULL,
  target_id INTEGER NOT NULL,
  sender_id INTEGER NOT NULL,
  sender_kind TEXT NOT NULL,
  sender_name TEXT NOT NULL DEFAULT '',
  sender_avatar TEXT NOT NULL DEFAULT '',
  sender_title TEXT NOT NULL DEFAULT '',
  kind TEXT NOT NULL DEFAULT 'text',
  body TEXT NOT NULL DEFAULT '',
  meta_json TEXT NOT NULL DEFAULT '{}',
  reply_to_id INTEGER,
  recalled INTEGER NOT NULL DEFAULT 0,
  created_at INTEGER NOT NULL,
  expires_at INTEGER NOT NULL DEFAULT 0
);
''');
        await db.execute(
          'CREATE INDEX idx_lm_scope_conv_time ON local_messages(scope_key, conv_key, created_at ASC, server_id ASC);',
        );
        await db.execute(
          'CREATE INDEX idx_lm_scope_server ON local_messages(scope_key, server_id);',
        );
        await db.execute(
          'CREATE INDEX idx_lm_scope_client ON local_messages(scope_key, client_msg_id);',
        );
      },
      onUpgrade: (db, oldVersion, newVersion) async {
        if (oldVersion < 2) {
          await db.execute(
            'CREATE INDEX IF NOT EXISTS idx_lm_scope_client ON local_messages(scope_key, client_msg_id);',
          );
        }
      },
    );
    return _db!;
  }

  static Future<void> saveMessages(String scopeKey, int ownerId, List<ChatMessage> msgs) async {
    if (scopeKey.isEmpty || ownerId <= 0 || msgs.isEmpty) return;
    final db = await _open();
    final batch = db.batch();
    for (final m in msgs) {
      final ck = convKeyFor(ownerId, m.targetType, m.targetId, m.senderId);
      final cid = m.clientMsgId.isNotEmpty ? m.clientMsgId : m.id.toString();
      final key = '$scopeKey:$ck:$cid';
      batch.insert(
        'local_messages',
        {
          'msg_key': key,
          'scope_key': scopeKey,
          'owner_id': ownerId,
          'conv_key': ck,
          'server_id': m.id,
          'client_msg_id': cid,
          'target_type': m.targetType,
          'target_id': m.targetId,
          'sender_id': m.senderId,
          'sender_kind': m.senderKind,
          'sender_name': m.senderName,
          'sender_avatar': m.senderAvatar,
          'sender_title': m.senderTitle,
          'kind': m.kind,
          'body': m.body,
          'meta_json': m.metaJson,
          'reply_to_id': m.replyToId,
          'recalled': m.recalled ? 1 : 0,
          'created_at': m.createdAt,
          'expires_at': m.expiresAt,
        },
        conflictAlgorithm: ConflictAlgorithm.replace,
      );
    }
    await batch.commit(noResult: true);
  }

  static ChatMessage _fromRow(Map<String, Object?> r) => ChatMessage(
        id: (r['server_id'] as int?) ?? 0,
        clientMsgId: (r['client_msg_id'] as String?) ?? '',
        targetType: (r['target_type'] as String?) ?? 'group',
        targetId: (r['target_id'] as int?) ?? 0,
        senderId: (r['sender_id'] as int?) ?? 0,
        senderKind: (r['sender_kind'] as String?) ?? 'user',
        kind: (r['kind'] as String?) ?? 'text',
        body: (r['body'] as String?) ?? '',
        metaJson: (r['meta_json'] as String?) ?? '{}',
        replyToId: r['reply_to_id'] as int?,
        recalled: ((r['recalled'] as int?) ?? 0) != 0,
        createdAt: (r['created_at'] as int?) ?? 0,
        expiresAt: (r['expires_at'] as int?) ?? 0,
        senderName: (r['sender_name'] as String?) ?? '',
        senderAvatar: (r['sender_avatar'] as String?) ?? '',
        senderTitle: (r['sender_title'] as String?) ?? '',
      );

  static Future<({List<ChatMessage> messages, bool hasMoreLocal})> getConversationMessagesPage(
    String scopeKey,
    String convKey, {
    int minCreatedAt = 0,
    int limit = 250,
    int? beforeCreatedAt,
  }) async {
    if (scopeKey.isEmpty) return (messages: <ChatMessage>[], hasMoreLocal: false);
    final db = await _open();
    final hasBefore = beforeCreatedAt != null && beforeCreatedAt > 0;
    final where = hasBefore
        ? 'scope_key = ? AND conv_key = ? AND created_at >= ? AND created_at < ?'
        : 'scope_key = ? AND conv_key = ? AND created_at >= ?';
    final whereArgs = hasBefore
        ? <Object>[scopeKey, convKey, minCreatedAt, beforeCreatedAt]
        : <Object>[scopeKey, convKey, minCreatedAt];
    final rows = await db.query(
      'local_messages',
      where: where,
      whereArgs: whereArgs,
      orderBy: 'created_at DESC, server_id DESC',
      limit: limit > 0 ? limit + 1 : null,
    );
    final hasMoreLocal = limit > 0 && rows.length > limit;
    final slice = hasMoreLocal ? rows.sublist(0, limit) : rows;
    final list = slice.reversed.map(_fromRow).toList();
    return (messages: list, hasMoreLocal: hasMoreLocal);
  }

  static Future<List<ChatMessage>> getConversationMessages(
    String scopeKey,
    String convKey, {
    int minCreatedAt = 0,
  }) async {
    final page = await getConversationMessagesPage(
      scopeKey,
      convKey,
      minCreatedAt: minCreatedAt,
      limit: 0,
    );
    return page.messages;
  }

  static Future<List<ChatMessage>> searchConversationMessages(
    String scopeKey,
    String convKey,
    String query,
  ) async {
    final q = query.trim();
    if (scopeKey.isEmpty || q.isEmpty) return [];
    final db = await _open();
    final esc = q.replaceAll('\\', '\\\\').replaceAll('%', '\\%').replaceAll('_', '\\_');
    final rows = await db.rawQuery(
      '''SELECT * FROM local_messages
         WHERE scope_key = ? AND conv_key = ? AND recalled = 0
           AND LOWER(body) LIKE LOWER(?) ESCAPE '\\'
         ORDER BY created_at DESC LIMIT 60''',
      [scopeKey, convKey, '%$esc%'],
    );
    return rows.map(_fromRow).toList();
  }

  static Future<List<GlobalLocalSearchHit>> searchAllMessages(
    String scopeKey,
    String query, {
    int limit = 20,
  }) async {
    final q = query.trim();
    if (scopeKey.isEmpty || q.isEmpty) return [];
    final db = await _open();
    final esc = q.replaceAll('\\', '\\\\').replaceAll('%', '\\%').replaceAll('_', '\\_');
    final rows = await db.rawQuery(
      '''SELECT * FROM local_messages
         WHERE scope_key = ? AND recalled = 0 AND kind != 'system'
           AND LOWER(body) LIKE LOWER(?) ESCAPE '\\'
         ORDER BY created_at DESC, server_id DESC LIMIT ?''',
      [scopeKey, '%$esc%', limit],
    );
    return rows.map((r) {
      final msg = _fromRow(r);
      final ck = (r['conv_key'] as String?) ?? '';
      final parts = ck.split(':');
      final peerId = parts.length == 2 ? (int.tryParse(parts[1]) ?? msg.targetId) : msg.targetId;
      return GlobalLocalSearchHit(
        convKey: ck,
        targetType: msg.targetType,
        peerId: peerId,
        message: msg,
      );
    }).toList();
  }

  static Future<void> markRecalled(String scopeKey, int serverId) async {
    if (scopeKey.isEmpty || serverId <= 0) return;
    final db = await _open();
    await db.update(
      'local_messages',
      {'recalled': 1, 'body': '', 'meta_json': '{}'},
      where: 'scope_key = ? AND server_id = ?',
      whereArgs: [scopeKey, serverId],
    );
  }

  static Future<void> updateMeta(String scopeKey, int serverId, String metaJson, {String? body}) async {
    if (scopeKey.isEmpty || serverId <= 0) return;
    final db = await _open();
    final patch = <String, Object?>{'meta_json': metaJson};
    if (body != null && body.isNotEmpty) {
      patch['body'] = body;
    }
    await db.update(
      'local_messages',
      patch,
      where: 'scope_key = ? AND server_id = ?',
      whereArgs: [scopeKey, serverId],
    );
  }

  static Future<void> deleteSingle(String scopeKey, String clientMsgId) async {
    if (scopeKey.isEmpty || clientMsgId.isEmpty) return;
    final db = await _open();
    await db.delete(
      'local_messages',
      where: 'scope_key = ? AND client_msg_id = ?',
      whereArgs: [scopeKey, clientMsgId],
    );
  }

  static Future<void> clearConversation(String scopeKey, String convKey) async {
    if (scopeKey.isEmpty || convKey.isEmpty) return;
    final db = await _open();
    await db.delete(
      'local_messages',
      where: 'scope_key = ? AND conv_key = ?',
      whereArgs: [scopeKey, convKey],
    );
  }

  static Future<void> clearScope(String scopeKey) async {
    if (scopeKey.isEmpty) return;
    final db = await _open();
    await db.delete('local_messages', where: 'scope_key = ?', whereArgs: [scopeKey]);
  }

  static Future<int> countScope(String scopeKey) async {
    if (scopeKey.isEmpty) return 0;
    final db = await _open();
    final res = await db.rawQuery(
      'SELECT COUNT(*) AS cnt FROM local_messages WHERE scope_key = ?',
      [scopeKey],
    );
    return (res.first['cnt'] as int?) ?? 0;
  }
}
