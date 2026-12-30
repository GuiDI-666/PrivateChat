use std::{
    process::{Child, Command},
    sync::Mutex,
    time::Duration,
};
use tauri::{AppHandle, Manager, State};

#[cfg(target_os = "windows")]
use std::os::windows::process::CommandExt;

use crate::paths::{install_dir, is_port_open};

pub struct ManagedServer(pub Mutex<Option<Child>>);

impl ManagedServer {
    pub fn new() -> Self {
        Self(Mutex::new(None))
    }
}

impl Drop for ManagedServer {
    fn drop(&mut self) {
        if let Ok(mut guard) = self.0.lock() {
            if let Some(mut child) = guard.take() {
                let _ = child.kill();
                let _ = child.wait();
            }
        }
    }
}

pub fn kill_managed_server(app: &AppHandle) {
    if let Some(state) = app.try_state::<ManagedServer>() {
        if let Ok(mut guard) = state.0.lock() {
            if let Some(mut child) = guard.take() {
                let _ = child.kill();
                let _ = child.wait();
            }
        }
    }
}

#[tauri::command]
pub fn start_local_server(state: State<'_, ManagedServer>) -> Result<String, String> {
    // Reap any previously exited child process handle before checking port
    if let Ok(mut guard) = state.0.lock() {
        if let Some(child) = guard.as_mut() {
            if let Ok(Some(_)) = child.try_wait() {
                *guard = None;
            }
        }
    }
    if is_port_open("127.0.0.1:8090") {
        return Ok("already_running".to_string());
    }
    let dir = install_dir()?;
    let server_bin = dir.join("privatechat-server.exe");
    if !server_bin.exists() {
        return Err(format!("未在安装目录找到服务端程序：{}", server_bin.display()));
    }
    let data_dir = dir.join("data");
    let cfg_path = dir.join("config.yaml");

    let mut cmd = Command::new(&server_bin);
    cmd.current_dir(&dir)
        .arg("-listen")
        .arg("127.0.0.1:8090")
        .arg("-data")
        .arg(&data_dir)
        .arg("-config")
        .arg(&cfg_path);

    #[cfg(target_os = "windows")]
    cmd.creation_flags(0x08000000); // CREATE_NO_WINDOW

    let child = cmd
        .spawn()
        .map_err(|e| format!("启动本机服务端失败: {}", e))?;

    if let Ok(mut guard) = state.0.lock() {
        *guard = Some(child);
    }

    // Wait briefly until port 8090 is ready
    for _ in 0..16 {
        if is_port_open("127.0.0.1:8090") {
            return Ok("started".to_string());
        }
        std::thread::sleep(Duration::from_millis(120));
    }
    Ok("starting".to_string())
}
