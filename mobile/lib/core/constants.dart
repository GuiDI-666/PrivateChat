class AppConstants {
  static const String appName = 'PrivateChat';
  static const String appVersion = String.fromEnvironment(
    'APP_VERSION',
    defaultValue: '1.8.0',
  );
  static const String releasePlatform = 'android-arm64';
  static const String defaultServerUrl = String.fromEnvironment(
    'PRIVATECHAT_SERVER_URL',
    defaultValue: 'http://127.0.0.1:8090',
  );
  static const int maxBatchImages = 9;
  static const int maxBatchFiles = 5;
}
