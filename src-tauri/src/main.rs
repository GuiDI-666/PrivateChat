#![cfg_attr(not(debug_assertions), windows_subsystem = "windows")]

mod local_server;
mod paths;
mod single_instance;
mod tray;
mod updater;

use tauri::WindowEvent;

#[tauri::command]
fn get_install_dir() -> Result<String, String> {
    paths::install_dir().map(|p| p.to_string_lossy().to_string())
}

#[tauri::command]
fn get_app_version() -> String {
    env!("CARGO_PKG_VERSION").to_string()
}

/// Validates that an external URL is strictly http:// or https:// with no control characters,
/// whitespace, quotes, or backslashes before handing it to the OS shell browser handler.
pub fn validate_external_url(raw: &str) -> Result<String, String> {
    let trimmed = raw.trim();
    if trimmed.is_empty() || trimmed.len() > 2048 {
        return Err("外部链接长度无效".to_string());
    }
    if trimmed
        .chars()
        .any(|c| c.is_control() || c.is_whitespace() || c == '"' || c == '\'' || c == '\\' || c == '`')
    {
        return Err("外部链接包含非法字符".to_string());
    }
    let after_scheme = if let Some(rest) = trimmed.strip_prefix("https://") {
        rest
    } else if let Some(rest) = trimmed.strip_prefix("http://") {
        rest
    } else {
        return Err("仅允许打开 http:// 或 https:// 网页链接".to_string());
    };
    let host = after_scheme.split('/').next().unwrap_or("");
    if host.is_empty() || host.starts_with('.') {
        return Err("外部链接主机名无效".to_string());
    }
    Ok(trimmed.to_string())
}

#[cfg(target_os = "windows")]
fn open_url_in_default_browser(url: &str) -> Result<(), String> {
    use std::ffi::OsStr;
    use std::os::windows::ffi::OsStrExt;
    use std::ptr;

    #[link(name = "shell32")]
    extern "system" {
        fn ShellExecuteW(
            hwnd: isize,
            lp_operation: *const u16,
            lp_file: *const u16,
            lp_parameters: *const u16,
            lp_directory: *const u16,
            n_show_cmd: i32,
        ) -> isize;
    }

    const SW_SHOWNORMAL: i32 = 1;
    let op: Vec<u16> = OsStr::new("open").encode_wide().chain(Some(0)).collect();
    let target: Vec<u16> = OsStr::new(url).encode_wide().chain(Some(0)).collect();
    let ret = unsafe {
        ShellExecuteW(
            0,
            op.as_ptr(),
            target.as_ptr(),
            ptr::null(),
            ptr::null(),
            SW_SHOWNORMAL,
        )
    };
    if ret <= 32 {
        return Err(format!("唤起系统默认浏览器失败（错误码 {}）", ret));
    }
    Ok(())
}

#[cfg(not(target_os = "windows"))]
fn open_url_in_default_browser(_url: &str) -> Result<(), String> {
    Err("当前平台不支持自动打开外部浏览器".to_string())
}

#[tauri::command]
async fn open_external_url(url: String) -> Result<(), String> {
    let valid = validate_external_url(&url)?;
    open_url_in_default_browser(&valid)
}

fn main() {
    #[cfg(target_os = "windows")]
    let _instance_guard = match single_instance::acquire_or_focus() {
        Some(g) => g,
        None => return,
    };

    tauri::Builder::default()
        .manage(local_server::ManagedServer::new())
        .invoke_handler(tauri::generate_handler![
            get_install_dir,
            local_server::start_local_server,
            get_app_version,
            open_external_url,
            tray::set_unread_state,
            updater::download_and_install_update
        ])
        .setup(|app| {
            tray::setup_tray(app)?;
            // Auto-clean residual update installers (.part/.tmp or already-installed versions)
            std::thread::spawn(updater::cleanup_residual_updates);
            Ok(())
        })
        .on_window_event(|window, event| {
            if let WindowEvent::CloseRequested { api, .. } = event {
                api.prevent_close();
                let _ = window.hide();
            }
        })
        .run(tauri::generate_context!())
        .expect("error while running PrivateChat desktop application");
}

#[cfg(test)]
mod tests {
    use super::validate_external_url;

    #[test]
    fn test_validate_external_url() {
        assert!(validate_external_url("http://127.0.0.1:8090/bot-console").is_ok());
        assert!(validate_external_url("https://github.com/GuiDI-666/PrivateChat?tab=readme#top").is_ok());
        assert!(validate_external_url("file:///C:/Windows/System32/calc.exe").is_err());
        assert!(validate_external_url("javascript:alert(1)").is_err());
        assert!(validate_external_url("https://example.com/a b").is_err());
        assert!(validate_external_url("https://example.com/\"&calc").is_err());
        assert!(validate_external_url("").is_err());
    }
}
