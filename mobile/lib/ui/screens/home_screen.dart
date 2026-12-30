import 'package:material_ui/material_ui.dart';
import '../../state/app_state.dart';
import '../widgets/voice_banner.dart';
import 'chats_tab.dart';
import 'contacts_tab.dart';
import 'settings_tab.dart';
import 'voice_lobby_tab.dart';

class HomeScreen extends StatefulWidget {
  const HomeScreen({super.key});

  @override
  State<HomeScreen> createState() => _HomeScreenState();
}

class _HomeScreenState extends State<HomeScreen> {
  int _tab = 0;

  @override
  Widget build(BuildContext context) {
    final app = AppStateScope.of(context);
    final showTopVoice = app.voice.inVoice;
    final contactsBadge = app.friendRequests.length + app.pendingGroupRequests.length;

    return PopScope(
      canPop: _tab == 0,
      onPopInvokedWithResult: (didPop, _) {
        if (!didPop && _tab != 0) {
          setState(() => _tab = 0);
        }
      },
      child: Scaffold(
        body: Column(
          children: [
            if (showTopVoice)
              VoiceBanner(
                includeTopSafeArea: true,
                onTapOpenRoom: () => setState(() => _tab = 2),
              ),
            Expanded(
              child: MediaQuery.removePadding(
                context: context,
                removeTop: showTopVoice,
                child: IndexedStack(
                  index: _tab,
                  children: const [
                    ChatsTab(),
                    ContactsTab(),
                    VoiceLobbyTab(),
                    SettingsTab(),
                  ],
                ),
              ),
            ),
          ],
        ),
        bottomNavigationBar: NavigationBar(
          height: 64,
          selectedIndex: _tab,
          onDestinationSelected: (i) {
            FocusScope.of(context).unfocus();
            setState(() => _tab = i);
          },
          destinations: [
            NavigationDestination(
              icon: Badge(
                isLabelVisible: app.totalUnread > 0,
                label: Text(app.totalUnread > 99 ? '99+' : '${app.totalUnread}'),
                child: const Icon(Icons.chat_bubble_outline_rounded),
              ),
              selectedIcon: Badge(
                isLabelVisible: app.totalUnread > 0,
                label: Text(app.totalUnread > 99 ? '99+' : '${app.totalUnread}'),
                child: const Icon(Icons.chat_bubble_rounded),
              ),
              label: '消息',
            ),
            NavigationDestination(
              icon: Badge(
                isLabelVisible: contactsBadge > 0,
                label: Text('$contactsBadge'),
                child: const Icon(Icons.people_outline_rounded),
              ),
              selectedIcon: Badge(
                isLabelVisible: contactsBadge > 0,
                label: Text('$contactsBadge'),
                child: const Icon(Icons.people_rounded),
              ),
              label: '联系人',
            ),
            NavigationDestination(
              icon: Badge(
                isLabelVisible: app.totalVoicePeers > 0,
                label: Text('${app.totalVoicePeers}'),
                child: const Icon(Icons.headset_mic_outlined),
              ),
              selectedIcon: Badge(
                isLabelVisible: app.totalVoicePeers > 0,
                label: Text('${app.totalVoicePeers}'),
                child: const Icon(Icons.headset_mic_rounded),
              ),
              label: '语音房',
            ),
            NavigationDestination(
              icon: Badge(
                isLabelVisible: app.availableUpdate != null,
                child: const Icon(Icons.person_outline_rounded),
              ),
              selectedIcon: Badge(
                isLabelVisible: app.availableUpdate != null,
                child: const Icon(Icons.person_rounded),
              ),
              label: '我的',
            ),
          ],
        ),
      ),
    );
  }
}
