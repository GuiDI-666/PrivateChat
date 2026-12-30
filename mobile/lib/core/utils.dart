import 'dart:convert';
import 'dart:math';
import 'package:material_ui/material_ui.dart';
import '../models/models.dart';

const List<Color> _avatarPalette = [
  Color(0xFF0D9488),
  Color(0xFF0284C7),
  Color(0xFF2563EB),
  Color(0xFF059669),
  Color(0xFFD97706),
  Color(0xFFDC2626),
  Color(0xFF4F46E5),
  Color(0xFF0F766E),
];

Color avatarColor(String seed) {
  int h = 0;
  for (int i = 0; i < seed.length; i++) {
    h = (h * 31 + seed.codeUnitAt(i)) & 0x7fffffff;
  }
  return _avatarPalette[h % _avatarPalette.length];
}

String initials(String name) {
  final s = name.trim();
  if (s.isEmpty) return '?';
  return s.characters.first.toUpperCase();
}

String formatBytes(int bytes) {
  if (bytes < 1024) return '$bytes B';
  if (bytes < 1024 * 1024) return '${(bytes / 1024).toStringAsFixed(1)} KB';
  if (bytes < 1024 * 1024 * 1024) {
    return '${(bytes / (1024 * 1024)).toStringAsFixed(1)} MB';
  }
  return '${(bytes / (1024 * 1024 * 1024)).toStringAsFixed(2)} GB';
}

String formatTime(int unixSec) {
  if (unixSec <= 0) return '';
  final d = DateTime.fromMillisecondsSinceEpoch(unixSec * 1000);
  final now = DateTime.now();
  final hh = d.hour.toString().padLeft(2, '0');
  final mm = d.minute.toString().padLeft(2, '0');
  if (d.year == now.year && d.month == now.month && d.day == now.day) {
    return '$hh:$mm';
  }
  final mo = d.month.toString().padLeft(2, '0');
  final da = d.day.toString().padLeft(2, '0');
  return '$mo-$da $hh:$mm';
}

String formatFullDateTime(int unixSec) {
  if (unixSec <= 0) return '';
  final d = DateTime.fromMillisecondsSinceEpoch(unixSec * 1000);
  final y = d.year.toString();
  final mo = d.month.toString().padLeft(2, '0');
  final da = d.day.toString().padLeft(2, '0');
  final hh = d.hour.toString().padLeft(2, '0');
  final mm = d.minute.toString().padLeft(2, '0');
  final ss = d.second.toString().padLeft(2, '0');
  return '$y-$mo-$da $hh:$mm:$ss';
}

String formatCountdown(int? expiresAt) {
  if (expiresAt == null || expiresAt <= 0) return '永久保留';
  final diff = expiresAt - DateTime.now().millisecondsSinceEpoch ~/ 1000;
  if (diff <= 0) return '即将清理';
  final days = diff ~/ 86400;
  final hours = (diff % 86400) ~/ 3600;
  final mins = (diff % 3600) ~/ 60;
  if (days > 0) return '$days天$hours小时后删除';
  if (hours > 0) return '$hours小时$mins分后删除';
  return '${max(1, mins)}分钟后删除';
}

String localDateStr([DateTime? dt]) {
  final d = dt ?? DateTime.now();
  return '${d.year}-${d.month.toString().padLeft(2, '0')}-${d.day.toString().padLeft(2, '0')}';
}

Map<String, dynamic> safeParseJsonMap(String? raw) {
  if (raw == null || raw.isEmpty) return {};
  try {
    final v = jsonDecode(raw);
    if (v is Map<String, dynamic>) return v;
  } catch (_) {}
  return {};
}

String makeClientMsgId() {
  final rnd = Random.secure();
  final buf = StringBuffer('cm_${DateTime.now().millisecondsSinceEpoch.toRadixString(36)}_');
  const chars = 'abcdefghijklmnopqrstuvwxyz0123456789';
  for (int i = 0; i < 8; i++) {
    buf.write(chars[rnd.nextInt(chars.length)]);
  }
  return buf.toString();
}

String generateClientRecoveryKey() {
  const alphabet = 'ABCDEFGHJKLMNPQRSTUVWXYZ23456789';
  final rnd = Random.secure();
  final chars = List<String>.generate(16, (_) => alphabet[rnd.nextInt(alphabet.length)]);
  return '${chars.sublist(0, 4).join()}-${chars.sublist(4, 8).join()}-${chars.sublist(8, 12).join()}-${chars.sublist(12, 16).join()}';
}

int compareSemver(String a, String b) {
  final re = RegExp(r'^[vV]?(\d+)\.(\d+)\.(\d+)$');
  final ma = re.firstMatch(a.trim());
  final mb = re.firstMatch(b.trim());
  if (ma == null && mb == null) return 0;
  if (ma == null) return -1;
  if (mb == null) return 1;
  for (int i = 1; i <= 3; i++) {
    final va = int.parse(ma.group(i)!);
    final vb = int.parse(mb.group(i)!);
    if (va > vb) return 1;
    if (va < vb) return -1;
  }
  return 0;
}

String statusLabel(String? s) {
  switch (s) {
    case 'online':
      return '在线';
    case 'busy':
      return '忙碌';
    case 'away':
      return '离开';
    case 'invisible':
      return '隐身';
    default:
      return '离线';
  }
}

Color statusColor(String? s) {
  switch (s) {
    case 'online':
      return const Color(0xFF22C55E);
    case 'busy':
      return const Color(0xFFEF4444);
    case 'away':
      return const Color(0xFFF59E0B);
    default:
      return const Color(0xFF94A3B8);
  }
}

String roleLabel(String? r) {
  switch (r) {
    case 'owner':
      return '群主';
    case 'admin':
      return '管理员';
    default:
      return '成员';
  }
}

String joinModeLabel(String? mode) {
  switch (mode) {
    case 'open':
      return '自由加入（输群号直接进群）';
    case 'approval':
      return '需管理员审批';
    case 'invite':
    default:
      return '仅限邀请码加入';
  }
}

String raffleStatusLabel(String? status) {
  switch (status) {
    case 'drawn':
      return '已开奖';
    case 'cancelled':
      return '已取消';
    case 'open':
    default:
      return '报名中';
  }
}

class ParsedGroupJoinInput {
  final String cleaned;
  final bool isGroupNo;
  const ParsedGroupJoinInput(this.cleaned, this.isGroupNo);
}

ParsedGroupJoinInput parseGroupJoinInput(String raw) {
  final noPrefix = raw
      .trim()
      .replaceFirst(RegExp(r'^(群号|群聊号|邀请码|入群邀请码|group\s*no|invite\s*code)\s*[:：#]?\s*', caseSensitive: false), '')
      .replaceAll(RegExp(r'[\s#]+'), '');
  final digitsOnly = noPrefix.replaceAll('-', '');
  final isNum = RegExp(r'^\d{5,12}$').hasMatch(digitsOnly);
  return ParsedGroupJoinInput(isNum ? digitsOnly : noPrefix, isNum);
}

bool looksLikeJoinCode(String raw) {
  final parsed = parseGroupJoinInput(raw);
  if (parsed.cleaned.isEmpty) return false;
  return parsed.isGroupNo || RegExp(r'^[A-Za-z0-9]{6,16}$').hasMatch(parsed.cleaned);
}

String makeLocalScope(String serverInstanceId, int ownerId) {
  final srv = serverInstanceId.trim().isEmpty ? 'default' : serverInstanceId.trim();
  return '$srv:u$ownerId';
}

String convKeyFor(int ownerId, String targetType, int targetId, int senderId) {
  if (targetType == 'group') return 'group:$targetId';
  final peer = senderId == ownerId ? targetId : senderId;
  return 'dm:$peer';
}

String messagePreviewText(ChatMessage? lm, {String fallback = '点击开始聊天'}) {
  if (lm == null) return fallback;
  if (lm.recalled) return '消息已撤回';
  switch (lm.kind) {
    case 'image':
      return '[图片]';
    case 'voice':
      return '[语音]';
    case 'file':
      return '[文件] ${lm.body}';
    case 'poll':
      return '[群投票] ${lm.body}';
    case 'raffle':
      return '[群抽奖] ${lm.body}';
    case 'checkin':
      return '[每日群签到] ${lm.body}';
    case 'card':
      return '[互动卡片] ${lm.body}';
    case 'dice':
    case 'rps':
      return lm.body;
    default:
      return lm.body;
  }
}

String formatConversationMarkdown(String title, List<ChatMessage> msgs) {
  final buf = StringBuffer();
  buf.writeln('# $title - 聊天记录导出');
  buf.writeln();
  buf.writeln('- 导出时间：${formatFullDateTime(DateTime.now().millisecondsSinceEpoch ~/ 1000)}');
  buf.writeln('- 消息总数：${msgs.length} 条');
  buf.writeln();
  buf.writeln('---');
  buf.writeln();
  for (final m in msgs) {
    final sender = m.senderName.isNotEmpty ? m.senderName : (m.senderKind == 'system' ? '系统' : '成员');
    buf.writeln('### $sender  `${formatFullDateTime(m.createdAt)}`');
    if (m.recalled) {
      buf.writeln('*[消息已撤回]*');
    } else {
      switch (m.kind) {
        case 'image':
          buf.writeln('[图片] ${m.body}');
        case 'voice':
          buf.writeln('[语音消息]');
        case 'file':
          buf.writeln('[文件] ${m.body}');
        case 'poll':
          buf.writeln('[群投票] ${m.body}');
        case 'raffle':
          buf.writeln('[群抽奖] ${m.body}');
        case 'checkin':
          buf.writeln('[每日群签到] ${m.body}');
        case 'card':
          buf.writeln('[互动卡片] ${m.body}');
        case 'dice':
          buf.writeln('[掷骰子] ${m.body}');
        case 'rps':
          buf.writeln('[剪刀石头布] ${m.body}');
        default:
          buf.writeln(m.body);
      }
    }
    buf.writeln();
  }
  return buf.toString();
}

const List<String> quickEmojis = [
  '😀', '😂', '🥹', '😍', '😎', '🤔', '😅', '😭',
  '👍', '👏', '🤝', '🎉', '🔥', '❤️', '💯', '🙏',
  '👀', '✨', '🎲', '🚀', '☕', '🍜', '💤', '⚡',
  '👌', '🫡', '🥳', '🤯', '😇', '🤡', '💪', '🌟',
];

/// 按 (createdAt, id) 稳定顺序插入或更新消息，防止并发拉取（如每日签到卡片与历史列表竞态）导致乱序。
List<ChatMessage> upsertOrderedMessages(List<ChatMessage> prev, ChatMessage msg) {
  final idx = prev.indexWhere(
    (x) => (x.id > 0 && x.id == msg.id) || (msg.clientMsgId.isNotEmpty && x.clientMsgId == msg.clientMsgId),
  );
  if (idx >= 0) {
    return [...prev]..[idx] = msg;
  }
  final next = [...prev, msg];
  if (prev.isNotEmpty && msg.id > 0 && prev.last.id > 0) {
    final tail = prev.last;
    if (msg.createdAt < tail.createdAt || (msg.createdAt == tail.createdAt && msg.id < tail.id)) {
      next.sort((a, b) {
        final c = a.createdAt.compareTo(b.createdAt);
        return c != 0 ? c : a.id.compareTo(b.id);
      });
    }
  }
  return next;
}

/// 合并匿名投票实时推送：当他人投票时服务端向其余成员广播脱敏的 -1 票数组，
/// 本函数保留当前用户在本地已知的自选选项高亮与多选切换状态，同时不暴露任何他人身份。
Map<String, dynamic> mergeAnonymousPollVotes(
  String? prevMetaJson,
  Map<String, dynamic> incomingPoll,
  int currentUserId,
) {
  if (incomingPoll['anonymous'] != true || currentUserId <= 0) {
    return incomingPoll;
  }
  final rawOpts = incomingPoll['options'];
  if (rawOpts is! List) return incomingPoll;
  final incomingOpts = rawOpts.whereType<Map<String, dynamic>>().toList();
  final incomingHasSelf = incomingOpts.any((o) {
    final vs = o['votes'];
    return vs is List && vs.any((v) => v is num && v.toInt() == currentUserId);
  });
  if (incomingHasSelf) return incomingPoll;
  if (prevMetaJson == null || prevMetaJson.isEmpty) return incomingPoll;

  final prevMine = <int>{};
  try {
    final decoded = jsonDecode(prevMetaJson);
    if (decoded is Map<String, dynamic> && decoded['poll'] is Map<String, dynamic>) {
      final prevOpts = (decoded['poll'] as Map<String, dynamic>)['options'];
      if (prevOpts is List) {
        for (int i = 0; i < prevOpts.length; i++) {
          final item = prevOpts[i];
          if (item is Map<String, dynamic>) {
            final idx = (item['index'] as num?)?.toInt() ?? i;
            final vs = item['votes'];
            if (vs is List && vs.any((v) => v is num && v.toInt() == currentUserId)) {
              prevMine.add(idx);
            }
          }
        }
      }
    }
  } catch (_) {
    return incomingPoll;
  }
  if (prevMine.isEmpty) return incomingPoll;

  final nextOpts = <Map<String, dynamic>>[];
  for (int i = 0; i < incomingOpts.length; i++) {
    final opt = Map<String, dynamic>.from(incomingOpts[i]);
    final idx = (opt['index'] as num?)?.toInt() ?? i;
    final vs = opt['votes'];
    if (prevMine.contains(idx) && vs is List && vs.isNotEmpty) {
      final nextVotes = vs.map((v) => v is num ? v.toInt() : -1).toList();
      final maskedIdx = nextVotes.indexOf(-1);
      if (maskedIdx >= 0) {
        nextVotes[maskedIdx] = currentUserId;
      }
      opt['votes'] = nextVotes;
    }
    nextOpts.add(opt);
  }
  return {...incomingPoll, 'options': nextOpts};
}
