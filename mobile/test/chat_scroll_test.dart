import 'dart:convert';
import 'package:material_ui/material_ui.dart';
import 'package:flutter/services.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:shared_preferences/shared_preferences.dart';
import 'package:privatechat_mobile/core/utils.dart';
import 'package:privatechat_mobile/models/models.dart';
import 'package:privatechat_mobile/state/app_state.dart';
import 'package:privatechat_mobile/ui/screens/chat_screen.dart';

void _mockPluginChannels() {
  final messenger = TestDefaultBinaryMessengerBinding.instance.defaultBinaryMessenger;
  for (final name in const [
    'xyz.luan/audioplayers.global',
    'xyz.luan/audioplayers',
    'com.llfbandit.record/messages',
  ]) {
    messenger.setMockMethodCallHandler(MethodChannel(name), (call) async => null);
  }
}

List<ChatMessage> _buildGroupHistoryWithCheckin({
  required int totalCount,
  required int checkinIndex,
  required String todayDate,
  int baseTs = 1770000000,
}) {
  final list = <ChatMessage>[];
  for (int i = 0; i < totalCount; i++) {
    final id = i + 1;
    if (i == checkinIndex) {
      final meta = jsonEncode({
        'checkin': {
          'date': todayDate,
          'total_members': 12,
          'checked_in_count': 3,
          'checked_in_user_ids': [2, 3, 4],
          'recent_users': [],
        },
      });
      list.add(
        ChatMessage(
          id: id,
          clientMsgId: 'c_checkin_$id',
          targetType: 'group',
          targetId: 7,
          senderId: 0,
          senderKind: 'bot',
          senderName: '群小助手',
          kind: 'checkin',
          body: '每日群签到 · $todayDate',
          metaJson: meta,
          createdAt: baseTs + i * 30,
        ),
      );
    } else {
      list.add(
        ChatMessage(
          id: id,
          clientMsgId: 'c_msg_$id',
          targetType: 'group',
          targetId: 7,
          senderId: (i % 3) + 2,
          senderName: '成员${(i % 3) + 2}',
          kind: 'text',
          body: '群聊测试消息 #$i',
          createdAt: baseTs + i * 30,
        ),
      );
    }
  }
  return list;
}

void main() {
  TestWidgetsFlutterBinding.ensureInitialized();

  setUp(() {
    SharedPreferences.setMockInitialValues({});
    _mockPluginChannels();
  });

  group('ChatScreen bottom-anchored scroll regression', () {
    testWidgets(
      'entering a group chat with a tall mid-list check-in card lands on the latest message, not the check-in card',
      (tester) async {
        tester.view.physicalSize = const Size(1080, 2160);
        tester.view.devicePixelRatio = 3.0;
        addTearDown(tester.view.resetPhysicalSize);
        addTearDown(tester.view.resetDevicePixelRatio);

        final app = AppState();
        addTearDown(app.dispose);
        app.user = const UserProfile(id: 1, account: 'tester', nickname: '测试号');
        app.activeType = 'group';
        app.activeId = 7;
        app.conversations = const [
          ConversationSummary(
            targetType: 'group',
            targetId: 7,
            title: '测试大群',
            memberCount: 12,
            groupNo: '1000007',
          ),
        ];

        await tester.pumpWidget(
          AppStateScope(
            notifier: app,
            child: const MaterialApp(
              home: ChatScreen(targetType: 'group', targetId: 7),
            ),
          ),
        );
        await tester.pump();

        // Stage 1: simulate cached SQLite history loading with an unchecked today check-in card at index 15
        final today = localDateStr();
        final cached = _buildGroupHistoryWithCheckin(
          totalCount: 45,
          checkinIndex: 15,
          todayDate: today,
        );
        app.messages = cached;
        // ignore: invalid_use_of_protected_member, invalid_use_of_visible_for_testing_member
        app.notifyListeners();
        await tester.pumpAndSettle();

        final listView = tester.widget<ListView>(find.byType(ListView).first);
        expect(listView.reverse, isTrue);

        final scrollable = tester.state<ScrollableState>(find.byType(Scrollable).first);
        expect(scrollable.position.pixels, equals(0.0));
        expect(find.byKey(const ValueKey('msg_c_msg_45')), findsOneWidget);
        expect(find.text('群聊测试消息 #44', findRichText: true), findsOneWidget);
        expect(find.text('立即签到'), findsNothing);

        // Stage 2: simulate server messages arriving + group announcement banner inserting at top
        final newer = [
          ...cached,
          for (int i = 45; i < 48; i++)
            ChatMessage(
              id: i + 1,
              clientMsgId: 'c_msg_${i + 1}',
              targetType: 'group',
              targetId: 7,
              senderId: 2,
              senderName: '成员2',
              kind: 'text',
              body: '群聊测试消息 #$i',
              createdAt: 1770000000 + i * 30,
            ),
        ];
        app.activeGroup = const GroupInfo(
          id: 7,
          groupNo: '1000007',
          name: '测试大群',
          announcement: '这是一条后到达的群公告，不应该把最新消息顶出视口',
          memberCount: 12,
        );
        app.messages = newer;
        // ignore: invalid_use_of_protected_member, invalid_use_of_visible_for_testing_member
        app.notifyListeners();
        await tester.pumpAndSettle();

        expect(scrollable.position.pixels, equals(0.0));
        expect(find.byKey(const ValueKey('msg_c_msg_48')), findsOneWidget);
        expect(find.text('群聊测试消息 #47', findRichText: true), findsOneWidget);
        expect(find.text('群公告'), findsOneWidget);
        expect(find.text('立即签到'), findsNothing);

        // Stage 3: scrolling up to reveal the check-in card confirms its TextField skips automatic focus traversal
        await tester.scrollUntilVisible(
          find.text('立即签到'),
          300,
          scrollable: find.byType(Scrollable).first,
        );
        await tester.pumpAndSettle();
        final checkinNoteField = tester.widget<TextField>(
          find.widgetWithText(TextField, '附言（选填）如：早安！'),
        );
        expect(checkinNoteField.focusNode?.skipTraversal, isTrue);
        expect(checkinNoteField.focusNode?.hasFocus, isFalse);
      },
    );

    testWidgets(
      'short conversation with fewer than one page of messages aligns at top instead of bottom',
      (tester) async {
        tester.view.physicalSize = const Size(1080, 2160);
        tester.view.devicePixelRatio = 3.0;
        addTearDown(tester.view.resetPhysicalSize);
        addTearDown(tester.view.resetDevicePixelRatio);

        final app = AppState();
        addTearDown(app.dispose);
        app.user = const UserProfile(id: 1, account: 'tester', nickname: '测试号');
        app.activeType = 'dm';
        app.activeId = 2;
        app.conversations = const [
          ConversationSummary(targetType: 'dm', targetId: 2, title: '好友小明'),
        ];
        app.messages = const [
          ChatMessage(
            id: 1,
            clientMsgId: 'short_1',
            targetType: 'dm',
            targetId: 1,
            senderId: 2,
            senderName: '好友小明',
            body: '第一条消息',
            createdAt: 1770000000,
          ),
          ChatMessage(
            id: 2,
            clientMsgId: 'short_2',
            targetType: 'dm',
            targetId: 2,
            senderId: 1,
            senderName: '测试号',
            body: '第二条回复',
            createdAt: 1770000030,
          ),
        ];

        await tester.pumpWidget(
          AppStateScope(
            notifier: app,
            child: const MaterialApp(
              home: ChatScreen(targetType: 'dm', targetId: 2),
            ),
          ),
        );
        await tester.pumpAndSettle();

        final firstMsgTop = tester.getTopLeft(find.byKey(const ValueKey('msg_short_1'))).dy;
        final secondMsgTop = tester.getTopLeft(find.byKey(const ValueKey('msg_short_2'))).dy;
        // Viewport logical height is 720; top-aligned messages must start near the top (well above mid-screen)
        expect(firstMsgTop, lessThan(220.0));
        expect(secondMsgTop, greaterThan(firstMsgTop));
        expect(secondMsgTop, lessThan(360.0));
      },
    );
  });

  group('upsertOrderedMessages chronological ordering', () {
    test('keeps earlier check-in card sorted before newer messages and deduplicates updates', () {
      const m1 = ChatMessage(
        id: 10,
        clientMsgId: 'm10',
        targetType: 'group',
        targetId: 7,
        senderId: 2,
        body: '早安',
        createdAt: 1000,
      );
      const m3 = ChatMessage(
        id: 12,
        clientMsgId: 'm12',
        targetType: 'group',
        targetId: 7,
        senderId: 3,
        body: '最新消息',
        createdAt: 1200,
      );
      const lateCheckin = ChatMessage(
        id: 11,
        clientMsgId: 'm11',
        targetType: 'group',
        targetId: 7,
        senderId: 0,
        senderKind: 'bot',
        kind: 'checkin',
        body: '每日群签到',
        createdAt: 1100,
      );

      final afterLate = upsertOrderedMessages([m1, m3], lateCheckin);
      expect(afterLate.map((m) => m.id).toList(), [10, 11, 12]);
      expect(afterLate.last.body, '最新消息');

      // Same-second tie-break by server id
      const sameSecOlderId = ChatMessage(
        id: 11,
        clientMsgId: 'm11_tie',
        targetType: 'group',
        targetId: 7,
        senderId: 4,
        body: '同秒较小ID',
        createdAt: 1200,
      );
      final tieRes = upsertOrderedMessages([m1, m3], sameSecOlderId);
      expect(tieRes.map((m) => m.id).toList(), [10, 11, 12]);

      // In-place update by id without duplicates
      final updated = m3.copyWith(body: '最新消息(已更新)');
      final afterUpdate = upsertOrderedMessages(afterLate, updated);
      expect(afterUpdate.length, 3);
      expect(afterUpdate.last.body, '最新消息(已更新)');
    });
  });
}
