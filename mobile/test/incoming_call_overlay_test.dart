import 'package:material_ui/material_ui.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:privatechat_mobile/models/models.dart';
import 'package:privatechat_mobile/state/app_state.dart';
import 'package:privatechat_mobile/ui/widgets/incoming_call_overlay.dart';

void main() {
  testWidgets('IncomingCallOverlay stays idle without tickers when no invite and renders cleanly when ringing', (tester) async {
    final app = AppState();
    addTearDown(app.dispose);
    app.user = const UserProfile(id: 1, account: 'tester', nickname: '测试号');

    await tester.pumpWidget(
      AppStateScope(
        notifier: app,
        child: MaterialApp(
          builder: (context, child) => Stack(
            children: [
              ?child,
              const Positioned(
                left: 14,
                right: 14,
                top: 0,
                child: IncomingCallOverlay(),
              ),
            ],
          ),
          home: const Scaffold(body: Center(child: Text('主界面'))),
        ),
      ),
    );
    // pumpAndSettle proves zero runaway animation ticker while no call is ringing
    await tester.pumpAndSettle();
    expect(find.text('主界面'), findsOneWidget);
    expect(find.text('语音通话来电'), findsNothing);

    // Trigger incoming call invite
    app.incomingVoiceInvite = const IncomingVoiceInvite(
      roomId: 'dm:1-2',
      fromUserId: 2,
      fromNickname: '来电好友',
      fromAvatarUrl: '',
    );
    app.notifyListeners();
    await tester.pump(const Duration(milliseconds: 200));

    expect(find.text('语音通话来电'), findsOneWidget);
    expect(find.text('来电好友'), findsOneWidget);
    expect(find.text('立即接听'), findsOneWidget);
    expect(find.text('拒接'), findsOneWidget);

    // Tap reject -> overlay disappears and settles cleanly
    await tester.tap(find.text('拒接'));
    await tester.pumpAndSettle();
    expect(find.text('语音通话来电'), findsNothing);
  });
}
