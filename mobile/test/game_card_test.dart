import 'package:material_ui/material_ui.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:privatechat_mobile/core/utils.dart';
import 'package:privatechat_mobile/models/models.dart';
import 'package:privatechat_mobile/ui/widgets/chat_game_card.dart';

void main() {
  testWidgets('ChatGameCard renders dice roll and RPS choices cleanly', (tester) async {
    final nowSec = DateTime.now().millisecondsSinceEpoch ~/ 1000;

    await tester.pumpWidget(
      MaterialApp(
        home: Scaffold(
          body: Column(
            children: [
              ChatGameCard(
                kind: 'dice',
                body: '🎲 掷出了 6 点',
                meta: const {
                  'game': {'type': 'dice', 'value': 6},
                },
                pending: false,
                createdAt: nowSec - 60,
              ),
              ChatGameCard(
                kind: 'rps',
                body: '✌️ 剪刀',
                meta: const {
                  'game': {'type': 'rps', 'choice': 'scissors', 'label': '剪刀', 'emoji': '✌️'},
                },
                pending: false,
                createdAt: nowSec - 60,
              ),
            ],
          ),
        ),
      ),
    );
    await tester.pumpAndSettle();

    expect(find.text('6 点'), findsOneWidget);
    expect(find.text('剪刀'), findsOneWidget);
    expect(find.text('剪刀石头布'), findsOneWidget);
  });

  test('messagePreviewText and markdown export support dice and rps', () {
    const diceMsg = ChatMessage(
      id: 1,
      clientMsgId: 'cm_d1',
      targetType: 'dm',
      targetId: 2,
      senderId: 1,
      senderName: 'Alice',
      kind: 'dice',
      body: '🎲 掷出了 4 点',
      createdAt: 1770000000,
    );
    const rpsMsg = ChatMessage(
      id: 2,
      clientMsgId: 'cm_r1',
      targetType: 'group',
      targetId: 7,
      senderId: 2,
      senderName: 'Bob',
      kind: 'rps',
      body: '✊ 石头',
      createdAt: 1770000010,
    );

    expect(messagePreviewText(diceMsg), '🎲 掷出了 4 点');
    expect(messagePreviewText(rpsMsg), '✊ 石头');

    final md = formatConversationMarkdown('测试会话', const [diceMsg, rpsMsg]);
    expect(md, contains('[掷骰子] 🎲 掷出了 4 点'));
    expect(md, contains('[剪刀石头布] ✊ 石头'));
  });
}
