import 'dart:io';
import 'package:flutter/services.dart';

class NativeBridge {
  static const MethodChannel _ch = MethodChannel('local.privatechat/native');

  static Future<String> getDeviceModel() async {
    if (!Platform.isAndroid) {
      return Platform.isIOS ? 'PrivateChat iOS' : 'PrivateChat Mobile';
    }
    try {
      final res = await _ch.invokeMethod<String>('getDeviceModel');
      if (res != null && res.trim().isNotEmpty) return res.trim();
    } catch (_) {}
    return 'PrivateChat Android';
  }

  static Future<void> installApk(String filePath) async {
    if (!Platform.isAndroid) {
      throw UnsupportedError('仅 Android 客户端支持应用内 APK 安装');
    }
    await _ch.invokeMethod('installApk', {'path': filePath});
  }

  static Future<void> saveImageToGallery(String filePath, String filename) async {
    if (!Platform.isAndroid) return;
    await _ch.invokeMethod('saveImageToGallery', {
      'path': filePath,
      'filename': filename,
    });
  }

  static Future<void> showNotification(String title, String body) async {
    if (!Platform.isAndroid) return;
    try {
      await _ch.invokeMethod('showNotification', {'title': title, 'body': body});
    } catch (_) {}
  }

  static Future<void> startVoiceService(String roomTitle) async {
    if (!Platform.isAndroid) return;
    try {
      await _ch.invokeMethod('startVoiceService', {'title': roomTitle});
    } catch (_) {}
  }

  static Future<void> stopVoiceService() async {
    if (!Platform.isAndroid) return;
    try {
      await _ch.invokeMethod('stopVoiceService');
    } catch (_) {}
  }
}
