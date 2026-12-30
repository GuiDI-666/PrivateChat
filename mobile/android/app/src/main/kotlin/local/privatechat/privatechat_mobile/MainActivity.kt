package local.privatechat.privatechat_mobile

import android.Manifest
import android.app.NotificationChannel
import android.app.NotificationManager
import android.app.PendingIntent
import android.content.ContentValues
import android.content.Context
import android.content.Intent
import android.content.pm.PackageManager
import android.net.Uri
import android.os.Build
import android.os.Environment
import android.provider.MediaStore
import android.provider.Settings
import androidx.core.app.NotificationCompat
import androidx.core.content.ContextCompat
import androidx.core.content.FileProvider
import io.flutter.embedding.android.FlutterActivity
import io.flutter.embedding.engine.FlutterEngine
import io.flutter.plugin.common.MethodChannel
import java.io.File
import java.io.FileInputStream
import java.util.concurrent.atomic.AtomicInteger

class MainActivity : FlutterActivity() {
    companion object {
        private const val CHANNEL = "local.privatechat/native"
        private const val MSG_CHANNEL_ID = "privatechat_messages"
        private val notifSeq = AtomicInteger(50000)
    }

    override fun configureFlutterEngine(flutterEngine: FlutterEngine) {
        super.configureFlutterEngine(flutterEngine)
        MethodChannel(flutterEngine.dartExecutor.binaryMessenger, CHANNEL).setMethodCallHandler { call, result ->
            when (call.method) {
                "getDeviceModel" -> {
                    val brand = Build.MANUFACTURER?.trim().orEmpty()
                    val model = Build.MODEL?.trim().orEmpty()
                    val raw = if (model.lowercase().startsWith(brand.lowercase()) || brand.isEmpty()) {
                        "Android - $model"
                    } else {
                        "Android - $brand $model"
                    }
                    val safeAscii = raw
                        .replace(Regex("[^\\x20-\\x7E]"), " ")
                        .replace(Regex("\\s+"), " ")
                        .trim()
                    result.success(if (safeAscii.isEmpty()) "PrivateChat Android" else safeAscii)
                }

                "installApk" -> {
                    val path = call.argument<String>("path")
                    if (path.isNullOrBlank()) {
                        result.error("BAD_PATH", "APK 路径为空", null)
                        return@setMethodCallHandler
                    }
                    try {
                        val apkFile = File(path).canonicalFile
                        if (!isInsideAppDirs(apkFile) || !apkFile.name.lowercase().endsWith(".apk")) {
                            result.error("INVALID_PATH", "安装包路径不在受信任的应用缓存目录中", null)
                            return@setMethodCallHandler
                        }
                        if (!apkFile.exists()) {
                            result.error("NOT_FOUND", "安装包文件不存在", null)
                            return@setMethodCallHandler
                        }
                        if (Build.VERSION.SDK_INT >= Build.VERSION_CODES.O && !packageManager.canRequestPackageInstalls()) {
                            val permIntent = Intent(
                                Settings.ACTION_MANAGE_UNKNOWN_APP_SOURCES,
                                Uri.parse("package:${applicationContext.packageName}"),
                            ).apply {
                                addFlags(Intent.FLAG_ACTIVITY_NEW_TASK)
                            }
                            startActivity(permIntent)
                            result.error(
                                "NEED_INSTALL_PERMISSION",
                                "请先在系统设置中开启「允许安装未知应用」，返回后再点一次「立即下载安装」即可直接安装（安装包已缓存，无需重新下载）",
                                null,
                            )
                            return@setMethodCallHandler
                        }
                        val uri = FileProvider.getUriForFile(
                            this,
                            "${applicationContext.packageName}.fileprovider",
                            apkFile,
                        )
                        val intent = Intent(Intent.ACTION_VIEW).apply {
                            setDataAndType(uri, "application/vnd.android.package-archive")
                            addFlags(Intent.FLAG_ACTIVITY_NEW_TASK)
                            addFlags(Intent.FLAG_GRANT_READ_URI_PERMISSION)
                        }
                        startActivity(intent)
                        result.success(true)
                    } catch (e: Exception) {
                        result.error("INSTALL_ERR", e.message ?: "启动安装器失败", null)
                    }
                }

                "saveImageToGallery" -> {
                    val path = call.argument<String>("path")
                    val rawName = call.argument<String>("filename") ?: "privatechat_${System.currentTimeMillis()}.png"
                    val filename = File(rawName).name
                        .replace(Regex("[\\r\\n\\\\/:*?\"<>|]"), "_")
                        .ifBlank { "privatechat_${System.currentTimeMillis()}.png" }
                    if (path.isNullOrBlank()) {
                        result.error("BAD_PATH", "图片路径为空", null)
                        return@setMethodCallHandler
                    }
                    try {
                        val src = File(path).canonicalFile
                        if (!isInsideAppDirs(src)) {
                            result.error("INVALID_PATH", "图片路径无效", null)
                            return@setMethodCallHandler
                        }
                        if (!src.exists()) {
                            result.error("NOT_FOUND", "图片文件不存在", null)
                            return@setMethodCallHandler
                        }
                        if (Build.VERSION.SDK_INT < Build.VERSION_CODES.Q &&
                            ContextCompat.checkSelfPermission(this, Manifest.permission.WRITE_EXTERNAL_STORAGE) != PackageManager.PERMISSION_GRANTED
                        ) {
                            result.error("NO_STORAGE_PERMISSION", "请先授予存储权限后再保存图片到相册", null)
                            return@setMethodCallHandler
                        }
                        val lower = filename.lowercase()
                        val mime = when {
                            lower.endsWith(".jpg") || lower.endsWith(".jpeg") -> "image/jpeg"
                            lower.endsWith(".webp") -> "image/webp"
                            lower.endsWith(".gif") -> "image/gif"
                            else -> "image/png"
                        }
                        val values = ContentValues().apply {
                            put(MediaStore.Images.Media.DISPLAY_NAME, filename)
                            put(MediaStore.Images.Media.MIME_TYPE, mime)
                            if (Build.VERSION.SDK_INT >= Build.VERSION_CODES.Q) {
                                put(MediaStore.Images.Media.RELATIVE_PATH, "${Environment.DIRECTORY_PICTURES}/PrivateChat")
                                put(MediaStore.Images.Media.IS_PENDING, 1)
                            }
                        }
                        val resolver = contentResolver
                        val uri = resolver.insert(MediaStore.Images.Media.EXTERNAL_CONTENT_URI, values)
                            ?: throw IllegalStateException("无法写入系统相册")
                        try {
                            val outStream = resolver.openOutputStream(uri)
                                ?: throw IllegalStateException("无法打开相册输出流")
                            outStream.use { out ->
                                FileInputStream(src).use { input -> input.copyTo(out) }
                            }
                            if (Build.VERSION.SDK_INT >= Build.VERSION_CODES.Q) {
                                values.clear()
                                values.put(MediaStore.Images.Media.IS_PENDING, 0)
                                resolver.update(uri, values, null, null)
                            }
                        } catch (writeErr: Exception) {
                            // Clean up partial/0-byte gallery placeholder so no corrupted black image remains
                            runCatching { resolver.delete(uri, null, null) }
                            throw writeErr
                        }
                        result.success(true)
                    } catch (e: Exception) {
                        result.error("SAVE_ERR", e.message ?: "保存到相册失败", null)
                    }
                }

                "showNotification" -> {
                    val title = call.argument<String>("title") ?: "PrivateChat"
                    val body = call.argument<String>("body") ?: ""
                    try {
                        showLocalMsgNotification(title, body)
                        result.success(true)
                    } catch (_: Exception) {
                        result.success(false)
                    }
                }

                "startVoiceService" -> {
                    val roomTitle = call.argument<String>("title") ?: "语音频道"
                    // Android 14+ throws SecurityException if FOREGROUND_SERVICE_TYPE_MICROPHONE starts without RECORD_AUDIO
                    if (ContextCompat.checkSelfPermission(this, Manifest.permission.RECORD_AUDIO) != PackageManager.PERMISSION_GRANTED) {
                        result.success(false)
                        return@setMethodCallHandler
                    }
                    try {
                        val intent = Intent(this, VoiceCallService::class.java).apply {
                            putExtra(VoiceCallService.EXTRA_TITLE, roomTitle)
                        }
                        ContextCompat.startForegroundService(this, intent)
                        result.success(true)
                    } catch (_: Exception) {
                        result.success(false)
                    }
                }

                "stopVoiceService" -> {
                    try {
                        stopService(Intent(this, VoiceCallService::class.java))
                        result.success(true)
                    } catch (_: Exception) {
                        result.success(false)
                    }
                }

                else -> result.notImplemented()
            }
        }
    }

    private fun isInsideAppDirs(file: File): Boolean {
        val target = file.canonicalPath
        val roots = listOfNotNull(
            cacheDir?.canonicalPath,
            filesDir?.canonicalPath,
            externalCacheDir?.canonicalPath,
            getExternalFilesDir(null)?.canonicalPath,
        )
        return roots.any { root ->
            target == root || target.startsWith("$root${File.separator}")
        }
    }

    private fun showLocalMsgNotification(title: String, body: String) {
        if (Build.VERSION.SDK_INT >= Build.VERSION_CODES.TIRAMISU &&
            ContextCompat.checkSelfPermission(this, Manifest.permission.POST_NOTIFICATIONS) != PackageManager.PERMISSION_GRANTED
        ) {
            return
        }
        val nm = getSystemService(Context.NOTIFICATION_SERVICE) as NotificationManager
        if (Build.VERSION.SDK_INT >= Build.VERSION_CODES.O) {
            if (nm.getNotificationChannel(MSG_CHANNEL_ID) == null) {
                val ch = NotificationChannel(
                    MSG_CHANNEL_ID,
                    "新消息通知",
                    NotificationManager.IMPORTANCE_HIGH,
                )
                ch.description = "接收私聊与群聊新消息提醒"
                nm.createNotificationChannel(ch)
            }
        }
        val openIntent = Intent(this, MainActivity::class.java).apply {
            addFlags(Intent.FLAG_ACTIVITY_SINGLE_TOP or Intent.FLAG_ACTIVITY_CLEAR_TOP)
        }
        val pi = PendingIntent.getActivity(
            this,
            1,
            openIntent,
            PendingIntent.FLAG_UPDATE_CURRENT or PendingIntent.FLAG_IMMUTABLE,
        )
        val notif = NotificationCompat.Builder(this, MSG_CHANNEL_ID)
            .setSmallIcon(R.mipmap.ic_launcher)
            .setContentTitle(title)
            .setContentText(body)
            .setAutoCancel(true)
            .setPriority(NotificationCompat.PRIORITY_HIGH)
            .setContentIntent(pi)
            .build()
        nm.notify(notifSeq.incrementAndGet(), notif)
    }
}
