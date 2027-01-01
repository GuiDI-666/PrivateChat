import 'package:flutter/foundation.dart' show kDebugMode;

class AppConstants {
  static const String appName = 'PrivateChat';
  static const String appVersion = String.fromEnvironment(
    'APP_VERSION',
    defaultValue: '1.8.2',
  );
  static const String releasePlatform = 'android-arm64';
  static const String defaultServerUrl = String.fromEnvironment(
    'PRIVATECHAT_SERVER_URL',
    defaultValue: 'http://127.0.0.1:8090',
  );
  static const String _allowCustomServerEnv = String.fromEnvironment(
    'ALLOW_CUSTOM_SERVER',
    defaultValue: '',
  );

  /// 仅在本地调试构建（kDebugMode）或显式传入 --dart-define=ALLOW_CUSTOM_SERVER=true 时允许切换服务器；
  /// 正式 Release 构建默认彻底隐藏登录页服务器设置，并锁死编译期服务器地址。
  static bool resolveAllowCustomServer(String envFlag, {required bool isDebugMode}) {
    final v = envFlag.trim().toLowerCase();
    if (v == 'true' || v == '1') return true;
    if (v == 'false' || v == '0') return false;
    return isDebugMode;
  }

  static bool get allowCustomServer =>
      resolveAllowCustomServer(_allowCustomServerEnv, isDebugMode: kDebugMode);

  static const int maxBatchImages = 9;
  static const int maxBatchFiles = 5;
}
