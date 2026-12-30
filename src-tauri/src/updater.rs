use std::{
    fs,
    io::Read,
    path::{Path, PathBuf},
    process::{Command, Stdio},
    sync::atomic::{AtomicBool, Ordering},
    time::{Duration, SystemTime},
};
use tauri::{AppHandle, Emitter};

#[cfg(target_os = "windows")]
use std::os::windows::process::CommandExt;

use crate::local_server::kill_managed_server;
use crate::paths::install_dir;

pub fn parse_semver(s: &str) -> Option<(u32, u32, u32)> {
    let mut parts = s.trim().trim_start_matches(['v', 'V']).split('.');
    let major = parts.next()?.parse().ok()?;
    let minor = parts.next()?.parse().ok()?;
    let patch = parts.next()?.parse().ok()?;
    Some((major, minor, patch))
}

pub fn extract_version_from_filename(name: &str) -> Option<(u32, u32, u32)> {
    let bytes = name.as_bytes();
    for i in 0..bytes.len() {
        if bytes[i].is_ascii_digit() {
            let mut j = i;
            while j < bytes.len() && (bytes[j].is_ascii_digit() || bytes[j] == b'.') {
                j += 1;
            }
            if let Some(v) = parse_semver(&name[i..j]) {
                return Some(v);
            }
        }
    }
    None
}

pub fn cleanup_residual_updates_in_dir(updates_dir: &Path, current_ver: (u32, u32, u32)) {
    let Ok(entries) = fs::read_dir(updates_dir) else {
        return;
    };
    let seven_days = Duration::from_secs(7 * 86400);
    let now = SystemTime::now();
    for entry in entries.flatten() {
        let path = entry.path();
        if !path.is_file() {
            continue;
        }
        let name = entry.file_name().to_string_lossy().to_lowercase();
        let remove_it = if name.ends_with(".part") || name.ends_with(".tmp") {
            true
        } else if name.ends_with(".exe") || name.ends_with(".msi") {
            let older_or_same = extract_version_from_filename(&name)
                .map(|v| v <= current_ver)
                .unwrap_or(false);
            let expired = entry
                .metadata()
                .ok()
                .and_then(|m| m.modified().ok())
                .and_then(|t| now.duration_since(t).ok())
                .map(|age| age > seven_days)
                .unwrap_or(false);
            older_or_same || expired
        } else {
            false
        };
        if remove_it {
            let _ = fs::remove_file(path);
        }
    }
}

pub fn cleanup_residual_updates() {
    let Ok(dir) = install_dir() else { return };
    let current = parse_semver(env!("CARGO_PKG_VERSION")).unwrap_or((0, 0, 0));
    cleanup_residual_updates_in_dir(&dir.join("updates"), current);
}

// Pure-Rust FIPS 180-4 SHA-256 (zero external crate dependency)
pub fn sha256_file_hex(path: &Path) -> Result<String, String> {
    const K: [u32; 64] = [
        0x428a2f98, 0x71374491, 0xb5c0fbcf, 0xe9b5dba5, 0x3956c25b, 0x59f111f1, 0x923f82a4, 0xab1c5ed5,
        0xd807aa98, 0x12835b01, 0x243185be, 0x550c7dc3, 0x72be5d74, 0x80deb1fe, 0x9bdc06a7, 0xc19bf174,
        0xe49b69c1, 0xefbe4786, 0x0fc19dc6, 0x240ca1cc, 0x2de92c6f, 0x4a7484aa, 0x5cb0a9dc, 0x76f988da,
        0x983e5152, 0xa831c66d, 0xb00327c8, 0xbf597fc7, 0xc6e00bf3, 0xd5a79147, 0x06ca6351, 0x14292967,
        0x27b70a85, 0x2e1b2138, 0x4d2c6dfc, 0x53380d13, 0x650a7354, 0x766a0abb, 0x81c2c92e, 0x92722c85,
        0xa2bfe8a1, 0xa81a664b, 0xc24b8b70, 0xc76c51a3, 0xd192e819, 0xd6990624, 0xf40e3585, 0x106aa070,
        0x19a4c116, 0x1e376c08, 0x2748774c, 0x34b0bcb5, 0x391c0cb3, 0x4ed8aa4a, 0x5b9cca4f, 0x682e6ff3,
        0x748f82ee, 0x78a5636f, 0x84c87814, 0x8cc70208, 0x90befffa, 0xa4506ceb, 0xbef9a3f7, 0xc67178f2,
    ];
    let mut h: [u32; 8] = [
        0x6a09e667, 0xbb67ae85, 0x3c6ef372, 0xa54ff53a,
        0x510e527f, 0x9b05688c, 0x1f83d9ab, 0x5be0cd19,
    ];
    let mut compress = |block: &[u8; 64]| {
        let mut w = [0u32; 64];
        for i in 0..16 {
            w[i] = u32::from_be_bytes([
                block[i * 4],
                block[i * 4 + 1],
                block[i * 4 + 2],
                block[i * 4 + 3],
            ]);
        }
        for i in 16..64 {
            let s0 = w[i - 15].rotate_right(7) ^ w[i - 15].rotate_right(18) ^ (w[i - 15] >> 3);
            let s1 = w[i - 2].rotate_right(17) ^ w[i - 2].rotate_right(19) ^ (w[i - 2] >> 10);
            w[i] = w[i - 16]
                .wrapping_add(s0)
                .wrapping_add(w[i - 7])
                .wrapping_add(s1);
        }
        let [mut a, mut b, mut c, mut d, mut e, mut f, mut g, mut hh] = h;
        for i in 0..64 {
            let s1 = e.rotate_right(6) ^ e.rotate_right(11) ^ e.rotate_right(25);
            let ch = (e & f) ^ ((!e) & g);
            let t1 = hh
                .wrapping_add(s1)
                .wrapping_add(ch)
                .wrapping_add(K[i])
                .wrapping_add(w[i]);
            let s0 = a.rotate_right(2) ^ a.rotate_right(13) ^ a.rotate_right(22);
            let maj = (a & b) ^ (a & c) ^ (b & c);
            let t2 = s0.wrapping_add(maj);
            hh = g;
            g = f;
            f = e;
            e = d.wrapping_add(t1);
            d = c;
            c = b;
            b = a;
            a = t1.wrapping_add(t2);
        }
        h[0] = h[0].wrapping_add(a);
        h[1] = h[1].wrapping_add(b);
        h[2] = h[2].wrapping_add(c);
        h[3] = h[3].wrapping_add(d);
        h[4] = h[4].wrapping_add(e);
        h[5] = h[5].wrapping_add(f);
        h[6] = h[6].wrapping_add(g);
        h[7] = h[7].wrapping_add(hh);
    };

    let mut file = fs::File::open(path).map_err(|e| format!("无法打开安装包进行校验: {}", e))?;
    let mut pending: Vec<u8> = Vec::with_capacity(128);
    let mut total_len: u64 = 0;
    let mut buf = [0u8; 65536];
    loop {
        let n = file
            .read(&mut buf)
            .map_err(|e| format!("读取安装包失败: {}", e))?;
        if n == 0 {
            break;
        }
        total_len += n as u64;
        pending.extend_from_slice(&buf[..n]);
        while pending.len() >= 64 {
            let mut block = [0u8; 64];
            block.copy_from_slice(&pending[..64]);
            pending.drain(..64);
            compress(&block);
        }
    }
    pending.push(0x80);
    while (pending.len() % 64) != 56 {
        pending.push(0);
    }
    pending.extend_from_slice(&(total_len * 8).to_be_bytes());
    let (chunks, _) = pending.as_chunks::<64>();
    for chunk in chunks {
        compress(chunk);
    }
    let mut out = String::with_capacity(64);
    for word in h {
        out.push_str(&format!("{:08x}", word));
    }
    Ok(out)
}

pub fn verify_installer_magic(path: &Path, is_msi: bool) -> Result<(), String> {
    let mut f = fs::File::open(path).map_err(|e| format!("无法打开安装包校验文件头: {}", e))?;
    let mut hdr = [0u8; 8];
    let n = f
        .read(&mut hdr)
        .map_err(|e| format!("读取安装包文件头失败: {}", e))?;
    if is_msi {
        const OLE_MAGIC: [u8; 8] = [0xD0, 0xCF, 0x11, 0xE0, 0xA1, 0xB1, 0x1A, 0xE1];
        if n < 8 || hdr != OLE_MAGIC {
            return Err("MSI 安装包文件头非法，已拒绝执行".to_string());
        }
    } else if n < 2 || hdr[0] != b'M' || hdr[1] != b'Z' {
        return Err("EXE 安装包文件头非法（非合法 PE 可执行文件），已拒绝执行".to_string());
    }
    Ok(())
}

pub fn sanitize_installer_name(name: &str) -> Result<String, String> {
    let base = Path::new(name.trim())
        .file_name()
        .and_then(|s| s.to_str())
        .ok_or_else(|| "无效安装包文件名".to_string())?;
    if base.is_empty() || base == "." || base == ".." {
        return Err("无效安装包文件名".to_string());
    }
    let lower = base.to_lowercase();
    if !lower.ends_with(".exe") && !lower.ends_with(".msi") {
        return Err("仅支持 .exe 或 .msi 安装包".to_string());
    }
    let cleaned: String = base
        .chars()
        .map(|c| {
            if c.is_control()
                || matches!(c, '\\' | '/' | ':' | '*' | '?' | '"' | '<' | '>' | '|')
            {
                '_'
            } else {
                c
            }
        })
        .collect();
    Ok(cleaned)
}

static UPDATE_IN_PROGRESS: AtomicBool = AtomicBool::new(false);

struct UpdateBusyGuard;

impl Drop for UpdateBusyGuard {
    fn drop(&mut self) {
        UPDATE_IN_PROGRESS.store(false, Ordering::SeqCst);
    }
}

/// Strictly restrict update downloads to valid PrivateChat server origins and `/api/app/releases/<id>/download`
/// (with optional compile-time origin pinning via `PRIVATECHAT_TRUSTED_UPDATE_ORIGINS`) so a compromised webview
/// can never abuse this IPC command to fetch & execute arbitrary third-party paths or local files.
pub fn validate_update_url(raw: &str) -> Result<String, String> {
    let trimmed = raw.trim();
    if trimmed.is_empty() || trimmed.chars().any(|c| c.is_control() || c.is_whitespace()) {
        return Err("无效的更新下载地址".to_string());
    }
    if trimmed.contains('?')
        || trimmed.contains('#')
        || trimmed.contains("..")
        || trimmed.contains('@')
        || trimmed.contains('\\')
    {
        return Err("更新下载地址包含非法字符".to_string());
    }
    let after_scheme = if let Some(rest) = trimmed.strip_prefix("https://") {
        rest
    } else if let Some(rest) = trimmed.strip_prefix("http://") {
        rest
    } else {
        return Err("更新地址仅支持 http:// 或 https:// 协议".to_string());
    };
    let slash_idx = after_scheme
        .find('/')
        .ok_or_else(|| "更新地址缺少有效路径".to_string())?;
    let host_port = &after_scheme[..slash_idx];
    let path = &after_scheme[slash_idx..];
    if host_port.is_empty() || host_port.starts_with('.') || host_port.ends_with('.') {
        return Err("更新地址主机名无效".to_string());
    }

    // If built with explicit compile-time origin allowlist, enforce strict origin pinning
    if let Some(pinned) = option_env!("PRIVATECHAT_TRUSTED_UPDATE_ORIGINS") {
        let allowed: Vec<&str> = pinned
            .split(',')
            .map(|s| s.trim().trim_end_matches('/'))
            .filter(|s| !s.is_empty())
            .collect();
        if !allowed.is_empty() {
            let origin = &trimmed[..trimmed.len() - path.len()];
            let is_local = origin == "http://127.0.0.1:8090" || origin == "http://localhost:8090";
            if !is_local && !allowed.iter().any(|a| a.eq_ignore_ascii_case(origin)) {
                return Err("仅允许从受信任的 PrivateChat 服务器下载更新包".to_string());
            }
        }
    }

    let id_part = path
        .strip_prefix("/api/app/releases/")
        .and_then(|s| s.strip_suffix("/download"))
        .ok_or_else(|| "更新地址路径不符合发布接口规范".to_string())?;
    if id_part.is_empty() || id_part.len() > 18 || !id_part.chars().all(|c| c.is_ascii_digit()) {
        return Err("无效的发布版本 ID".to_string());
    }
    Ok(trimmed.to_string())
}

#[derive(Clone, serde::Serialize)]
struct UpdateProgress {
    stage: String,
    downloaded: u64,
    total: u64,
}

#[tauri::command]
pub async fn download_and_install_update(
    app: AppHandle,
    url: String,
    filename: String,
    expected_sha256: String,
    total_bytes: Option<u64>,
) -> Result<String, String> {
    let trimmed_url = validate_update_url(&url)?;
    let expected = expected_sha256.trim().to_lowercase();
    if expected.len() != 64 || !expected.chars().all(|c| c.is_ascii_hexdigit()) {
        return Err("缺少有效的安装包 SHA-256 校验值".to_string());
    }
    if UPDATE_IN_PROGRESS
        .compare_exchange(false, true, Ordering::SeqCst, Ordering::SeqCst)
        .is_err()
    {
        return Err("已有更新任务正在进行，请勿重复点击".to_string());
    }
    let _busy_guard = UpdateBusyGuard;

    let safe_name = sanitize_installer_name(&filename)?;
    let updates_dir = install_dir()?.join("updates");
    let expected_total = total_bytes.unwrap_or(0);
    let app_for_progress = app.clone();

    let final_path = tauri::async_runtime::spawn_blocking(move || -> Result<PathBuf, String> {
        fs::create_dir_all(&updates_dir).map_err(|e| format!("创建更新目录失败: {}", e))?;
        let part_path = updates_dir.join(format!("{}.part", safe_name));
        let final_path = updates_dir.join(&safe_name);
        let is_msi_file = safe_name.to_lowercase().ends_with(".msi");

        // Reuse already-downloaded installer if it passes exact size, magic header, and SHA-256 verification
        if final_path.is_file() {
            let cached_len = fs::metadata(&final_path).map(|m| m.len()).unwrap_or(0);
            let size_ok = cached_len > 0 && (expected_total == 0 || cached_len == expected_total);
            if size_ok
                && verify_installer_magic(&final_path, is_msi_file).is_ok()
                && sha256_file_hex(&final_path)
                    .map(|s| s == expected)
                    .unwrap_or(false)
            {
                let _ = app_for_progress.emit(
                    "update-progress",
                    UpdateProgress {
                        stage: "launching".to_string(),
                        downloaded: cached_len,
                        total: expected_total.max(cached_len),
                    },
                );
                return Ok(final_path);
            }
            let _ = fs::remove_file(&final_path);
        }
        let _ = fs::remove_file(&part_path);

        let _ = app_for_progress.emit(
            "update-progress",
            UpdateProgress {
                stage: "downloading".to_string(),
                downloaded: 0,
                total: expected_total,
            },
        );

        let curl_bin = if Path::new(r"C:\Windows\System32\curl.exe").exists() {
            r"C:\Windows\System32\curl.exe"
        } else {
            "curl.exe"
        };
        let mut dl_cmd = Command::new(curl_bin);
        dl_cmd
            .arg("--fail")
            .arg("--proto")
            .arg("=http,https")
            .arg("--max-redirs")
            .arg("0")
            .arg("--max-filesize")
            .arg("262144000")
            .arg("--silent")
            .arg("--show-error")
            .arg("--connect-timeout")
            .arg("15")
            .arg("--max-time")
            .arg("600")
            .arg("--speed-time")
            .arg("30")
            .arg("--speed-limit")
            .arg("1024")
            .arg("--output")
            .arg(&part_path)
            .arg("--")
            .arg(&trimmed_url)
            .stdout(Stdio::null())
            .stderr(Stdio::piped());
        #[cfg(target_os = "windows")]
        dl_cmd.creation_flags(0x08000000);
        let mut child = dl_cmd
            .spawn()
            .map_err(|e| format!("调用下载组件失败: {}", e))?;

        // Drain stderr on a dedicated thread so pipe buffers can never stall curl.exe
        let stderr_handle = child.stderr.take().map(|se| {
            std::thread::spawn(move || {
                let mut buf = String::new();
                let _ = se.take(16384).read_to_string(&mut buf);
                buf
            })
        });

        let status = loop {
            match child.try_wait() {
                Ok(Some(st)) => break st,
                Ok(None) => {
                    let dl = fs::metadata(&part_path).map(|m| m.len()).unwrap_or(0);
                    let _ = app_for_progress.emit(
                        "update-progress",
                        UpdateProgress {
                            stage: "downloading".to_string(),
                            downloaded: dl,
                            total: expected_total,
                        },
                    );
                    std::thread::sleep(Duration::from_millis(180));
                }
                Err(e) => {
                    let _ = child.kill();
                    let _ = fs::remove_file(&part_path);
                    return Err(format!("下载进程异常: {}", e));
                }
            }
        };

        let stderr = stderr_handle
            .and_then(|h| h.join().ok())
            .unwrap_or_default();

        if !status.success() {
            let _ = fs::remove_file(&part_path);
            return Err(format!("下载更新包失败: {}", stderr.trim()));
        }

        let final_dl = fs::metadata(&part_path)
            .map(|m| m.len())
            .unwrap_or(0);
        if final_dl == 0 || (expected_total > 0 && final_dl != expected_total) {
            let _ = fs::remove_file(&part_path);
            return Err(format!(
                "安装包体积异常（实际 {} 字节，预期 {} 字节），已自动删除",
                final_dl, expected_total
            ));
        }
        let _ = app_for_progress.emit(
            "update-progress",
            UpdateProgress {
                stage: "verifying".to_string(),
                downloaded: final_dl,
                total: expected_total.max(final_dl),
            },
        );

        if let Err(e) = verify_installer_magic(&part_path, is_msi_file) {
            let _ = fs::remove_file(&part_path);
            return Err(e);
        }

        let actual_sha = sha256_file_hex(&part_path)?;
        if actual_sha != expected {
            let _ = fs::remove_file(&part_path);
            return Err(
                "安装包完整性校验失败（SHA-256 不匹配），已自动删除损坏文件".to_string(),
            );
        }

        let _ = fs::remove_file(&final_path);
        fs::rename(&part_path, &final_path).map_err(|e| format!("保存安装包失败: {}", e))?;
        let _ = app_for_progress.emit(
            "update-progress",
            UpdateProgress {
                stage: "launching".to_string(),
                downloaded: final_dl,
                total: expected_total.max(final_dl),
            },
        );
        Ok(final_path)
    })
    .await
    .map_err(|e| format!("更新任务异常: {}", e))??;

    let is_msi = final_path
        .extension()
        .and_then(|s| s.to_str())
        .map(|s| s.eq_ignore_ascii_case("msi"))
        .unwrap_or(false);
    if is_msi {
        Command::new("msiexec.exe")
            .arg("/i")
            .arg(&final_path)
            .spawn()
            .map_err(|e| format!("启动 MSI 安装程序失败: {}", e))?;
    } else {
        Command::new(&final_path)
            .spawn()
            .map_err(|e| format!("启动安装程序失败: {}", e))?;
    }

    kill_managed_server(&app);

    let app_handle = app.clone();
    std::thread::spawn(move || {
        std::thread::sleep(Duration::from_millis(250));
        app_handle.exit(0);
    });

    Ok(final_path.to_string_lossy().to_string())
}

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn test_sha256_fips_vectors() {
        let dir = std::env::temp_dir();
        let p_abc = dir.join("pc_sha256_test_abc.bin");
        fs::write(&p_abc, b"abc").unwrap();
        let got = sha256_file_hex(&p_abc).unwrap();
        let _ = fs::remove_file(&p_abc);
        assert_eq!(
            got,
            "ba7816bf8f01cfea414140de5dae2223b00361a396177a9cb410ff61f20015ad"
        );

        // Empty input vector
        let p_empty = dir.join("pc_sha256_test_empty.bin");
        fs::write(&p_empty, b"").unwrap();
        let got_empty = sha256_file_hex(&p_empty).unwrap();
        let _ = fs::remove_file(&p_empty);
        assert_eq!(
            got_empty,
            "e3b0c44298fc1c149afbf4c8996fb92427ae41e4649b934ca495991b7852b855"
        );
    }

    #[test]
    fn test_sanitize_installer_name() {
        assert!(sanitize_installer_name("PrivateChat_2.8.0_x64-setup.exe").is_ok());
        assert!(sanitize_installer_name("../evil.bat").is_err());
        assert!(sanitize_installer_name("setup.ps1").is_err());
        assert_eq!(
            sanitize_installer_name("dir\\PrivateChat_2.8.0.exe").unwrap(),
            "PrivateChat_2.8.0.exe"
        );
    }

    #[test]
    fn test_extract_version_from_filename() {
        assert_eq!(
            extract_version_from_filename("PrivateChat_2.9.0_x64-setup.exe"),
            Some((2, 9, 0))
        );
        assert_eq!(
            extract_version_from_filename("setup-2.10.1.exe"),
            Some((2, 10, 1))
        );
        assert!(extract_version_from_filename("random.exe").is_none());
    }

    #[test]
    fn test_validate_update_url_strict() {
        assert!(
            validate_update_url("https://chat.example.com/api/app/releases/11/download").is_ok()
        );
        assert!(validate_update_url("http://127.0.0.1:8090/api/app/releases/1/download").is_ok());
        assert!(validate_update_url("https://chat.example.com/api/files/f_123").is_err());
        assert!(validate_update_url(
            "https://chat.example.com/api/app/releases/11/../12/download"
        )
        .is_err());
        assert!(validate_update_url(
            "https://chat.example.com/api/app/releases/11/download?evil=1"
        )
        .is_err());
        assert!(validate_update_url(
            "https://user@chat.example.com/api/app/releases/11/download"
        )
        .is_err());
        assert!(validate_update_url("file:///C:/Windows/System32/calc.exe").is_err());
    }

    #[test]
    fn test_cleanup_residual_updates_removes_stale_keeps_newer() {
        let dir = std::env::temp_dir().join("pc_cleanup_unit_test");
        let _ = fs::remove_dir_all(&dir);
        fs::create_dir_all(&dir).unwrap();
        let old_exe = dir.join("PrivateChat_3.8.0_x64-setup.exe");
        let cur_exe = dir.join("PrivateChat_3.9.1_x64-setup.exe");
        let newer_exe = dir.join("PrivateChat_3.9.2_x64-setup.exe");
        let part_file = dir.join("PrivateChat_3.9.2_x64-setup.exe.part");
        for f in [&old_exe, &cur_exe, &newer_exe, &part_file] {
            fs::write(f, b"dummy").unwrap();
        }
        cleanup_residual_updates_in_dir(&dir, (3, 9, 1));
        assert!(!old_exe.exists(), "older installer must be removed");
        assert!(!cur_exe.exists(), "same-version installer must be removed");
        assert!(!part_file.exists(), "partial download must be removed");
        assert!(newer_exe.exists(), "newer pending installer must be kept");
        let _ = fs::remove_dir_all(&dir);
    }

    #[test]
    fn test_verify_installer_magic_blocks_html_and_accepts_pe_msi() {
        let dir = std::env::temp_dir();
        let p_exe = dir.join("pc_magic_test.exe");
        let p_fake = dir.join("pc_magic_fake.exe");
        let p_msi = dir.join("pc_magic_test.msi");
        fs::write(&p_exe, b"MZ\x90\x00\x03\x00\x00\x00").unwrap();
        fs::write(&p_fake, b"<html>502 Bad Gateway</html>").unwrap();
        fs::write(&p_msi, [0xD0, 0xCF, 0x11, 0xE0, 0xA1, 0xB1, 0x1A, 0xE1]).unwrap();
        assert!(verify_installer_magic(&p_exe, false).is_ok());
        assert!(verify_installer_magic(&p_fake, false).is_err());
        assert!(verify_installer_magic(&p_msi, true).is_ok());
        assert!(verify_installer_magic(&p_exe, true).is_err());
        let _ = fs::remove_file(&p_exe);
        let _ = fs::remove_file(&p_fake);
        let _ = fs::remove_file(&p_msi);
    }
}
