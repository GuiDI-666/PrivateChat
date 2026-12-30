# PrivateChat Android APK 一键构建脚本（优先使用全局环境变量及官方默认安装路径，项目专属 Gradle 缓存隔离在项目目录内）
param(
  [switch]$Debug,
  [switch]$SplitPerAbi,
  [switch]$AllowCustomServer,
  [string]$ServerUrl = $env:PRIVATECHAT_SERVER_URL
)
$ErrorActionPreference = 'Stop'

$mobileRoot = Split-Path -Parent $PSScriptRoot
$projectRoot = Split-Path -Parent $mobileRoot

if (-not $env:FLUTTER_ROOT -or -not (Test-Path $env:FLUTTER_ROOT)) {
  foreach ($cand in @("$env:USERPROFILE\develop\flutter", 'C:\src\flutter')) {
    if (Test-Path $cand) { $env:FLUTTER_ROOT = $cand; break }
  }
}
if (-not $env:ANDROID_HOME -or -not (Test-Path $env:ANDROID_HOME)) {
  if (Test-Path "$env:LOCALAPPDATA\Android\Sdk") { $env:ANDROID_HOME = "$env:LOCALAPPDATA\Android\Sdk" }
}
if ($env:ANDROID_HOME) { $env:ANDROID_SDK_ROOT = $env:ANDROID_HOME }
if (-not $env:JAVA_HOME -or -not (Test-Path $env:JAVA_HOME)) {
  $jdk = Get-ChildItem "$env:LOCALAPPDATA\Programs\Eclipse Adoptium" -Directory -Filter 'jdk*' -ErrorAction SilentlyContinue | Select-Object -First 1
  if ($jdk) { $env:JAVA_HOME = $jdk.FullName }
}
if (-not $env:PUB_HOSTED_URL) { $env:PUB_HOSTED_URL = 'https://pub.flutter-io.cn' }
if (-not $env:FLUTTER_STORAGE_BASE_URL) { $env:FLUTTER_STORAGE_BASE_URL = 'https://storage.flutter-io.cn' }
if (-not $env:PUB_CACHE) { $env:PUB_CACHE = "$env:LOCALAPPDATA\Pub\Cache" }
$env:GRADLE_USER_HOME = Join-Path $projectRoot 'geminiwork\gradle-home'
$env:TEMP = Join-Path $projectRoot 'geminiwork\tmp'
$env:TMP = $env:TEMP
$env:TMPDIR = $env:TEMP
New-Item -ItemType Directory -Force $env:TEMP, $env:PUB_CACHE, $env:GRADLE_USER_HOME | Out-Null

$env:PATH = "$env:FLUTTER_ROOT\bin;$env:JAVA_HOME\bin;$env:ANDROID_HOME\platform-tools;$env:PATH"

Set-Location $mobileRoot
flutter pub get

$pubspec = Get-Content (Join-Path $mobileRoot 'pubspec.yaml') -Raw
$ver = '1.0.0'
if ($pubspec -match 'version:\s*([0-9]+\.[0-9]+\.[0-9]+)') {
  $ver = $Matches[1]
}

$argsList = @('build', 'apk', "--dart-define=APP_VERSION=$ver")
if ($ServerUrl -and $ServerUrl.Trim()) {
  $argsList += "--dart-define=PRIVATECHAT_SERVER_URL=$($ServerUrl.Trim())"
}
if ($AllowCustomServer) {
  $argsList += '--dart-define=ALLOW_CUSTOM_SERVER=true'
}
if ($Debug) {
  $argsList += '--debug'
} else {
  $symbolsDir = Join-Path $projectRoot "geminiwork\symbols\mobile_v$ver"
  New-Item -ItemType Directory -Force $symbolsDir | Out-Null
  $argsList += @('--release', '--obfuscate', "--split-debug-info=$symbolsDir")
}
if ($SplitPerAbi) {
  $argsList += '--split-per-abi'
}

& flutter @argsList
if ($LASTEXITCODE -ne 0) { exit $LASTEXITCODE }

$outDir = Join-Path $projectRoot 'geminiwork\dist'
New-Item -ItemType Directory -Force $outDir | Out-Null

$apkSrc = if ($Debug) {
  Join-Path $mobileRoot 'build\app\outputs\flutter-apk\app-debug.apk'
} elseif ($SplitPerAbi) {
  Join-Path $mobileRoot 'build\app\outputs\flutter-apk\app-arm64-v8a-release.apk'
} else {
  Join-Path $mobileRoot 'build\app\outputs\flutter-apk\app-release.apk'
}

if (-not (Test-Path $apkSrc)) {
  throw "未找到 APK 产物: $apkSrc"
}

$destName = "PrivateChat_${ver}_android.apk"
$destPath = Join-Path $outDir $destName
Copy-Item -Force $apkSrc $destPath
$hash = (Get-FileHash -Algorithm SHA256 $destPath).Hash.ToLower()
$mb = [math]::Round((Get-Item $destPath).Length / 1MB, 2)
Write-Output "APK_OUT=$destPath"
Write-Output "APK_SIZE_MB=$mb"
Write-Output "APK_SHA256=$hash"
