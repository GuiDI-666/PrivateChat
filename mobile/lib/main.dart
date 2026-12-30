import 'package:material_ui/material_ui.dart';
import 'package:flutter/services.dart';
import 'core/theme.dart';
import 'state/app_state.dart';
import 'ui/screens/auth_screen.dart';
import 'ui/screens/home_screen.dart';
import 'ui/widgets/common_widgets.dart';
import 'ui/widgets/incoming_call_overlay.dart';

void main() {
  WidgetsFlutterBinding.ensureInitialized();
  runApp(const PrivateChatApp());
}

class PrivateChatApp extends StatefulWidget {
  const PrivateChatApp({super.key});

  @override
  State<PrivateChatApp> createState() => _PrivateChatAppState();
}

class _PrivateChatAppState extends State<PrivateChatApp> with WidgetsBindingObserver {
  final AppState _appState = AppState();
  final GlobalKey<ScaffoldMessengerState> _messengerKey = GlobalKey<ScaffoldMessengerState>();
  final GlobalKey<NavigatorState> _navKey = GlobalKey<NavigatorState>();
  int _lastToastSeq = 0;
  bool _updateDialogShowing = false;
  bool _recoveryDialogShowing = false;
  ThemeMode _renderedThemeMode = ThemeMode.system;
  bool _renderedBooting = true;
  bool _renderedLoggedIn = false;

  @override
  void initState() {
    super.initState();
    WidgetsBinding.instance.addObserver(this);
    _appState.addListener(_onStateChanged);
    _appState.init();
  }

  @override
  void dispose() {
    WidgetsBinding.instance.removeObserver(this);
    _appState.removeListener(_onStateChanged);
    _appState.dispose();
    super.dispose();
  }

  @override
  void didChangeAppLifecycleState(AppLifecycleState state) {
    _appState.setAppLifecycle(state);
  }

  void _onStateChanged() {
    final nowLoggedIn = _appState.user != null;
    if (_renderedThemeMode != _appState.themeMode ||
        _renderedBooting != _appState.booting ||
        _renderedLoggedIn != nowLoggedIn) {
      _renderedThemeMode = _appState.themeMode;
      _renderedBooting = _appState.booting;
      _renderedLoggedIn = nowLoggedIn;
      if (mounted) setState(() {});
    }

    if (_appState.toastSeq != _lastToastSeq && _appState.toastMessage != null) {
      _lastToastSeq = _appState.toastSeq;
      final msg = _appState.toastMessage!;
      _messengerKey.currentState
        ?..hideCurrentSnackBar()
        ..showSnackBar(
          SnackBar(
            content: Text(msg),
            behavior: SnackBarBehavior.floating,
            duration: const Duration(seconds: 3),
          ),
        );
    }

    if (_appState.shouldPresentUpdateDialog && _appState.availableUpdate != null && !_updateDialogShowing) {
      final ctx = _navKey.currentContext;
      if (ctx != null) {
        _updateDialogShowing = true;
        final rel = _appState.availableUpdate!;
        WidgetsBinding.instance.addPostFrameCallback((_) async {
          await showDialog(
            context: ctx,
            barrierDismissible: !rel.mandatory,
            builder: (_) => AppStateScope(
              notifier: _appState,
              child: UpdateDialog(release: rel),
            ),
          );
          _updateDialogShowing = false;
          _appState.dismissUpdateDialog();
        });
      }
    }

    if (_appState.regRecoveryKeyToShow.isNotEmpty && !_recoveryDialogShowing) {
      final ctx = _navKey.currentContext;
      if (ctx != null) {
        _recoveryDialogShowing = true;
        final key = _appState.regRecoveryKeyToShow;
        WidgetsBinding.instance.addPostFrameCallback((_) async {
          await showDialog(
            context: ctx,
            barrierDismissible: false,
            builder: (c) => AlertDialog(
              title: const Text('请妥善保存恢复密钥'),
              content: Column(
                mainAxisSize: MainAxisSize.min,
                crossAxisAlignment: CrossAxisAlignment.start,
                children: [
                  const Text('恢复密钥是忘记密码时找回账号的唯一凭证，仅展示这一次：', style: TextStyle(fontSize: 13)),
                  const SizedBox(height: 10),
                  SelectableText(
                    key,
                    style: const TextStyle(
                      fontFamily: 'monospace',
                      fontSize: 16,
                      fontWeight: FontWeight.w700,
                      color: AppTheme.brand,
                    ),
                  ),
                ],
              ),
              actions: [
                TextButton(
                  onPressed: () {
                    Clipboard.setData(ClipboardData(text: key));
                    _appState.showToast('已复制恢复密钥');
                  },
                  child: const Text('复制'),
                ),
                FilledButton(
                  onPressed: () => Navigator.pop(c),
                  child: const Text('我已保存'),
                ),
              ],
            ),
          );
          _recoveryDialogShowing = false;
          _appState.clearRecoveryKeyDialog();
        });
      }
    }
  }

  @override
  Widget build(BuildContext context) {
    return AppStateScope(
      notifier: _appState,
      child: MaterialApp(
        title: 'PrivateChat',
        debugShowCheckedModeBanner: false,
        scaffoldMessengerKey: _messengerKey,
        navigatorKey: _navKey,
        theme: AppTheme.light(),
        darkTheme: AppTheme.dark(),
        themeMode: _renderedThemeMode,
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
        home: _renderedBooting
            ? const _BootSplash()
            : (!_renderedLoggedIn ? const AuthScreen() : const HomeScreen()),
      ),
    );
  }
}

class _BootSplash extends StatelessWidget {
  const _BootSplash();

  @override
  Widget build(BuildContext context) {
    return Scaffold(
      body: Center(
        child: Column(
          mainAxisSize: MainAxisSize.min,
          children: [
            ClipRRect(
              borderRadius: BorderRadius.circular(18),
              child: Image.asset('assets/logo.png', width: 68, height: 68),
            ),
            const SizedBox(height: 16),
            const CircularProgressIndicator(strokeWidth: 2.5),
            const SizedBox(height: 12),
            const Text('正在连接 PrivateChat…', style: TextStyle(fontSize: 13, color: Colors.grey)),
          ],
        ),
      ),
    );
  }
}
