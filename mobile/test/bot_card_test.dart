import 'package:flutter_test/flutter_test.dart';
import 'package:material_ui/material_ui.dart';
import 'package:privatechat_mobile/core/utils.dart';
import 'package:privatechat_mobile/models/models.dart';
import 'package:privatechat_mobile/state/app_state.dart';
import 'package:privatechat_mobile/ui/widgets/bot_card_widget.dart';

void main() {
  testWidgets('BotCardWidget renders governance fields, inputs, and enforces admin role limit', (tester) async {
    final app = AppState();
    addTearDown(app.dispose);

    String? ranCmd;
    final sampleCard = <String, dynamic>{
      'id': 'card_mod_1',
      'title': '违规审核单',
      'subtitle': '请管理员核实处置',
      'theme': 'warn',
      'header_tag': '群管哨兵',
      'badges': [
        {'text': '开放平台', 'tone': 'brand'},
        {'text': '高优', 'tone': 'danger'},
      ],
      'progress': {'label': '处理进度', 'value': 2, 'max': 4, 'tone': 'brand', 'show_percent': true},
      'markdown': '检测到疑似广告消息',
      'fields': [
        {'label': '状态', 'value': '待处理', 'short': true},
      ],
      'inputs': [
        {'name': 'target_uid', 'label': '目标成员', 'type': 'member_select'},
        {'name': 'score', 'label': '分值', 'type': 'number', 'default_value': '10'},
        {'name': 'pin', 'label': '管理口令', 'type': 'password', 'placeholder': '输入口令'},
        {'name': 'remark', 'label': '处理备注', 'type': 'textarea', 'placeholder': '选填'},
        {'name': 'notify', 'label': '通知全群', 'type': 'checkbox', 'default_value': 'true'},
      ],
      'actions': [
        {'id': 'resolve', 'label': '管理员结单', 'style': 'danger', 'type': 'callback', 'role_limit': 'admin'},
        {'id': 'help', 'label': '查看帮助', 'style': 'default', 'type': 'command', 'value': '/help'},
      ],
      'footer': '仅管理员可点击治理按钮',
      'version': 1,
    };

    await tester.pumpWidget(
      AppStateScope(
        notifier: app,
        child: MaterialApp(
          home: Scaffold(
            body: SingleChildScrollView(
              child: BotCardWidget(
                groupId: 1,
                messageId: 101,
                card: sampleCard,
                isGroupAdmin: false,
                groupMembers: const [
                  GroupMemberInfo(groupId: 1, userId: 2, account: '', nickname: '成员B'),
                ],
                onRunCommand: (c) => ranCmd = c,
              ),
            ),
          ),
        ),
      ),
    );
    await tester.pumpAndSettle();

    expect(find.text('违规审核单'), findsOneWidget);
    expect(find.text('群管哨兵'), findsOneWidget);
    expect(find.text('开放平台'), findsOneWidget);
    expect(find.text('2 / 4 (50%)'), findsOneWidget);
    expect(find.text('待处理'), findsOneWidget);
    expect(find.text('通知全群'), findsOneWidget);

    // Admin-only button is disabled for non-admin
    final adminBtn = tester.widget<FilledButton>(
      find.ancestor(of: find.text('管理员结单'), matching: find.byType(FilledButton)),
    );
    expect(adminBtn.onPressed, isNull);

    // Command button runs cleanly
    await tester.tap(find.text('查看帮助'));
    await tester.pump();
    expect(ranCmd, '/help');
  });

  testWidgets('BotCardWidget handles out-of-range select default_value without crashing', (tester) async {
    final app = AppState();
    addTearDown(app.dispose);

    final edgeCard = <String, dynamic>{
      'id': 'card_sel_edge',
      'title': '下拉边界防崩验证',
      'theme': 'info',
      'inputs': [
        {
          'name': 'role',
          'label': '位置',
          'type': 'select',
          'default_value': 'non_existent_option',
          'options': [
            {'label': '竞速', 'value': 'speed'},
            {'label': '竞速重复', 'value': 'speed'},
            {'label': '道具', 'value': 'item'},
          ],
        },
      ],
      'actions': [
        {'id': 'go', 'label': '确认', 'type': 'callback'},
      ],
      'version': 1,
    };

    await tester.pumpWidget(
      AppStateScope(
        notifier: app,
        child: MaterialApp(
          home: Scaffold(
            body: BotCardWidget(
              groupId: 1,
              messageId: 102,
              card: edgeCard,
              isGroupAdmin: true,
            ),
          ),
        ),
      ),
    );
    await tester.pumpAndSettle();

    expect(find.text('下拉边界防崩验证'), findsOneWidget);
    expect(find.text('竞速'), findsOneWidget);
  });

  testWidgets('BotCardWidget masks password input, ignores default_value, and toggles visibility', (tester) async {
    final app = AppState();
    addTearDown(app.dispose);

    final pwdCard = <String, dynamic>{
      'id': 'card_pwd_1',
      'title': 'QQ飞车 · 账号自助服务',
      'theme': 'brand',
      'inputs': [
        {
          'name': 'password',
          'label': '游戏密码',
          'type': 'password',
          'placeholder': '输入密码',
          'default_value': 'ShouldBeIgnored',
          'max_length': 32,
        },
      ],
      'actions': [
        {'id': 'acc_change_pwd', 'label': '修改游戏密码', 'style': 'danger', 'type': 'callback'},
      ],
      'version': 1,
    };

    await tester.pumpWidget(
      AppStateScope(
        notifier: app,
        child: MaterialApp(
          home: Scaffold(
            body: SingleChildScrollView(
              child: BotCardWidget(
                groupId: 1,
                messageId: 103,
                card: pwdCard,
                isGroupAdmin: false,
              ),
            ),
          ),
        ),
      ),
    );
    await tester.pumpAndSettle();

    final pwdFieldFinder = find.byType(TextField);
    expect(pwdFieldFinder, findsOneWidget);
    var field = tester.widget<TextField>(pwdFieldFinder);
    expect(field.obscureText, isTrue);
    expect(field.enableSuggestions, isFalse);
    expect(field.autocorrect, isFalse);
    expect(field.controller?.text, isEmpty);

    // Toggle reveal -> obscureText becomes false
    await tester.tap(find.byIcon(Icons.visibility_outlined));
    await tester.pump();
    field = tester.widget<TextField>(pwdFieldFinder);
    expect(field.obscureText, isFalse);

    // Toggle hide -> obscureText returns to true
    await tester.tap(find.byIcon(Icons.visibility_off_outlined));
    await tester.pump();
    field = tester.widget<TextField>(pwdFieldFinder);
    expect(field.obscureText, isTrue);
  });

  test('messagePreviewText and markdown export support interactive bot cards', () {
    const cardMsg = ChatMessage(
      id: 9,
      clientMsgId: 'cm_card_1',
      targetType: 'group',
      targetId: 3,
      senderId: 2,
      senderKind: 'bot',
      senderName: '群管哨兵',
      kind: 'card',
      body: '违规审核单',
      createdAt: 1770000100,
    );
    expect(messagePreviewText(cardMsg), '[互动卡片] 违规审核单');
    final md = formatConversationMarkdown('治理群', const [cardMsg]);
    expect(md, contains('[互动卡片] 违规审核单'));
  });
}
