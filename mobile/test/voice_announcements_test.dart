import 'package:flutter_test/flutter_test.dart';
import 'package:privatechat_mobile/models/models.dart';

void main() {
  test('GroupAnnouncement and GroupInfo.announcementCount parse cleanly', () {
    final g = GroupInfo.fromJson({
      'id': 7,
      'group_no': '1234567',
      'name': '公告测试群',
      'announcement': '【置顶】欢迎新成员',
      'announcement_count': 3,
      'my_role': 'owner',
    });
    expect(g.announcementCount, 3);
    expect(g.isAdmin, true);

    final ann = GroupAnnouncement.fromJson({
      'id': 15,
      'group_id': 7,
      'title': '本周安排',
      'content': '周五晚上八点开黑',
      'pinned': true,
      'created_by': 1,
      'creator_name': '群主',
      'created_at': 1700000000,
      'updated_at': 1700000100,
    });
    expect(ann.id, 15);
    expect(ann.title, '本周安排');
    expect(ann.content, '周五晚上八点开黑');
    expect(ann.pinned, true);
    expect(ann.creatorName, '群主');
  });

  test('IncomingVoiceInvite parses dm invite payload cleanly', () {
    final inv = IncomingVoiceInvite.fromJson({
      'room_id': 'dm:1-2',
      'voice_mode': 'sfu',
      'from_user': {
        'id': 1,
        'nickname': 'Alice',
        'avatar_url': '/api/files/f_abc',
      },
    });
    expect(inv.roomId, 'dm:1-2');
    expect(inv.voiceMode, 'sfu');
    expect(inv.fromUserId, 1);
    expect(inv.fromNickname, 'Alice');
    expect(inv.fromAvatarUrl, '/api/files/f_abc');
  });
}
