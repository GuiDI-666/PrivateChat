# PrivateChat Android Release R8 混淆与反逆向保留规则

# Flutter Engine & Plugin JNI 入口保留
-keep class io.flutter.app.** { *; }
-keep class io.flutter.plugin.** { *; }
-keep class io.flutter.util.** { *; }
-keep class io.flutter.view.** { *; }
-keep class io.flutter.** { *; }
-keep class io.flutter.plugins.** { *; }
-dontwarn io.flutter.embedding.**

# 本应用 AndroidManifest 注册的组件入口
-keep class local.privatechat.privatechat_mobile.MainActivity { *; }
-keep class local.privatechat.privatechat_mobile.VoiceCallService { *; }

# WebRTC (org.webrtc / com.cloudwebrtc) Native JNI 回调必须保留
-keep class org.webrtc.** { *; }
-keep class com.cloudwebrtc.webrtc.** { *; }
-dontwarn org.webrtc.**

# SQLite / 音频 / 录音 / 权限 / 文件分享插件反射与原生桥接保留
-keep class com.tekartik.sqflite.** { *; }
-keep class xyz.luan.audioplayers.** { *; }
-keep class com.llfbandit.record.** { *; }
-keep class com.baseflow.permissionhandler.** { *; }
-keep class dev.fluttercommunity.plus.share.** { *; }
-keep class com.mr.flutter.plugin.filepicker.** { *; }

# 移除生产包中的调试日志调用（防止敏感信息泄漏至 logcat）
-assumenosideeffects class android.util.Log {
    public static boolean isLoggable(java.lang.String, int);
    public static int v(...);
    public static int d(...);
}
