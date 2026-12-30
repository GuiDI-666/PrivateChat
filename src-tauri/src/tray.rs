use tauri::{
    menu::{Menu, MenuItem},
    tray::{MouseButton, MouseButtonState, TrayIconBuilder, TrayIconEvent},
    App, AppHandle, Manager, UserAttentionType,
};

use crate::local_server::kill_managed_server;

#[tauri::command]
pub fn set_unread_state(app: AppHandle, count: u32, flash: bool) {
    if let Some(tray) = app.tray_by_id("main-tray") {
        let tip = if count > 0 {
            format!("PrivateChat（{} 条未读消息）", count)
        } else {
            "PrivateChat PC".to_string()
        };
        let _ = tray.set_tooltip(Some(&tip));
    }
    if flash {
        if let Some(w) = app.get_webview_window("main") {
            let focused = w.is_focused().unwrap_or(false);
            let visible = w.is_visible().unwrap_or(false);
            let minimized = w.is_minimized().unwrap_or(false);
            if !focused || !visible || minimized {
                let _ = w.request_user_attention(Some(UserAttentionType::Informational));
            }
        }
    }
}

fn show_main_window_safely(app: &AppHandle) {
    if let Some(w) = app.get_webview_window("main") {
        let _ = w.show();
        let _ = w.unminimize();
        // If monitor was unplugged while minimized to tray, center window back onto an active screen
        if w.current_monitor().ok().flatten().is_none() {
            let _ = w.center();
        }
        let _ = w.set_focus();
    }
}

pub fn setup_tray(app: &mut App) -> Result<(), Box<dyn std::error::Error>> {
    let show_i = MenuItem::with_id(app, "show", "打开 PrivateChat", true, None::<&str>)?;
    let quit_i = MenuItem::with_id(app, "quit", "彻底退出", true, None::<&str>)?;
    let menu = Menu::with_items(app, &[&show_i, &quit_i])?;

    let mut builder = TrayIconBuilder::with_id("main-tray")
        .menu(&menu)
        .tooltip("PrivateChat PC")
        .on_menu_event(|app, event| match event.id.as_ref() {
            "show" => show_main_window_safely(app),
            "quit" => {
                kill_managed_server(app);
                app.exit(0);
            }
            _ => {}
        })
        .on_tray_icon_event(|tray, event| {
            if let TrayIconEvent::Click {
                button: MouseButton::Left,
                button_state: MouseButtonState::Up,
                ..
            } = event
            {
                show_main_window_safely(tray.app_handle());
            }
        });

    let app_icon = tauri::image::Image::from_bytes(include_bytes!("../icons/128x128@2x.png"))
        .ok()
        .or_else(|| app.default_window_icon().cloned());

    if let Some(ref icon) = app_icon {
        builder = builder.icon(icon.clone());
        if let Some(w) = app.get_webview_window("main") {
            let _ = w.set_icon(icon.clone());
        }
    }
    let _tray = builder.build(app)?;
    Ok(())
}
