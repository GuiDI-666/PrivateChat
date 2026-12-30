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
