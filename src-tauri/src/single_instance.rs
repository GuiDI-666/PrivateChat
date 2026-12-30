#[cfg(target_os = "windows")]
mod imp {
    use std::ffi::OsStr;
    use std::os::windows::ffi::OsStrExt;
    use std::path::Path;

    const ERROR_ALREADY_EXISTS: u32 = 183;
    const SW_SHOW: i32 = 5;
    const SW_RESTORE: i32 = 9;
    const ASFW_ANY: u32 = 0xFFFF_FFFF;
    const PROCESS_QUERY_LIMITED_INFORMATION: u32 = 0x1000;

    #[link(name = "kernel32")]
    extern "system" {
        fn CreateMutexW(
            lp_mutex_attributes: *mut std::ffi::c_void,
            b_initial_owner: i32,
            lp_name: *const u16,
        ) -> isize;
        fn GetLastError() -> u32;
        fn CloseHandle(h_object: isize) -> i32;
        fn GetCurrentProcessId() -> u32;
        fn OpenProcess(dw_desired_access: u32, b_inherit_handle: i32, dw_process_id: u32) -> isize;
        fn QueryFullProcessImageNameW(
            h_process: isize,
            dw_flags: u32,
            lp_exe_name: *mut u16,
            lpdw_size: *mut u32,
        ) -> i32;
    }

    #[link(name = "user32")]
    extern "system" {
        fn EnumWindows(
            lp_enum_func: unsafe extern "system" fn(isize, isize) -> i32,
            l_param: isize,
        ) -> i32;
        fn GetWindowThreadProcessId(h_wnd: isize, lpdw_process_id: *mut u32) -> u32;
        fn GetWindowTextLengthW(h_wnd: isize) -> i32;
        fn GetWindowTextW(h_wnd: isize, lp_string: *mut u16, n_max_count: i32) -> i32;
        fn IsIconic(h_wnd: isize) -> i32;
        fn ShowWindow(h_wnd: isize, n_cmd_show: i32) -> i32;
        fn BringWindowToTop(h_wnd: isize) -> i32;
        fn AllowSetForegroundWindow(dw_process_id: u32) -> i32;
        fn SetForegroundWindow(h_wnd: isize) -> i32;
    }

    pub struct Guard(isize);

    impl Drop for Guard {
        fn drop(&mut self) {
            if self.0 != 0 {
                unsafe {
                    let _ = CloseHandle(self.0);
                }
            }
        }
    }

    fn to_wide(s: &str) -> Vec<u16> {
        OsStr::new(s)
            .encode_wide()
            .chain(std::iter::once(0))
            .collect()
    }

    fn process_exe_basename(pid: u32) -> Option<String> {
        let h = unsafe { OpenProcess(PROCESS_QUERY_LIMITED_INFORMATION, 0, pid) };
        if h == 0 {
            return None;
        }
        let mut buf = vec![0u16; 1024];
        let mut size = buf.len() as u32;
        let ok = unsafe { QueryFullProcessImageNameW(h, 0, buf.as_mut_ptr(), &mut size) };
        unsafe {
            let _ = CloseHandle(h);
        }
        if ok == 0 || size == 0 {
            return None;
        }
        let path_str = String::from_utf16_lossy(&buf[..size as usize]);
        Path::new(&path_str)
            .file_name()
            .and_then(|s| s.to_str())
            .map(|s| s.to_lowercase())
    }

    struct SearchState {
        self_pid: u32,
        target_exe_lower: String,
        found_hwnd: isize,
    }

    unsafe extern "system" fn enum_windows_cb(hwnd: isize, lparam: isize) -> i32 {
        let state = &mut *(lparam as *mut SearchState);
        let mut pid: u32 = 0;
        GetWindowThreadProcessId(hwnd, &mut pid);
        if pid == 0 || pid == state.self_pid {
            return 1;
        }
        let title_len = GetWindowTextLengthW(hwnd);
        if title_len <= 0 || title_len > 256 {
            return 1;
        }
        let mut title_buf = vec![0u16; (title_len + 1) as usize];
        let copied = GetWindowTextW(hwnd, title_buf.as_mut_ptr(), title_buf.len() as i32);
        if copied <= 0 {
            return 1;
        }
        let title = String::from_utf16_lossy(&title_buf[..copied as usize]);
        if !title.contains("PrivateChat") {
            return 1;
        }
        // Strictly match owning executable basename so Explorer folders or browser tabs titled "PrivateChat" are never misfocused
        if let Some(exe_name) = process_exe_basename(pid) {
            if exe_name == state.target_exe_lower {
                state.found_hwnd = hwnd;
                return 0; // stop enumeration
            }
        }
        1
    }

    fn find_existing_instance_window() -> isize {
        let target_exe_lower = std::env::current_exe()
            .ok()
            .and_then(|p| p.file_name().map(|n| n.to_string_lossy().to_lowercase()))
            .unwrap_or_else(|| "privatechat-desktop.exe".to_string());
        let mut state = SearchState {
            self_pid: unsafe { GetCurrentProcessId() },
            target_exe_lower,
            found_hwnd: 0,
        };
        unsafe {
            let _ = EnumWindows(enum_windows_cb, (&mut state as *mut SearchState) as isize);
        }
        state.found_hwnd
    }

    pub fn acquire_or_focus() -> Option<Guard> {
        let name = to_wide("Local\\PrivateChatDesktopSingleInstance");
        let handle = unsafe { CreateMutexW(std::ptr::null_mut(), 0, name.as_ptr()) };
        if handle == 0 {
            return Some(Guard(0));
        }
        if unsafe { GetLastError() } == ERROR_ALREADY_EXISTS {
            unsafe {
                let _ = CloseHandle(handle);
                let hwnd = find_existing_instance_window();
                if hwnd != 0 {
                    let _ = AllowSetForegroundWindow(ASFW_ANY);
                    if IsIconic(hwnd) != 0 {
                        ShowWindow(hwnd, SW_RESTORE);
                    } else {
                        ShowWindow(hwnd, SW_SHOW);
                    }
                    let _ = BringWindowToTop(hwnd);
                    let _ = SetForegroundWindow(hwnd);
                }
            }
            return None;
        }
        Some(Guard(handle))
    }
}

#[cfg(target_os = "windows")]
pub use imp::acquire_or_focus;
