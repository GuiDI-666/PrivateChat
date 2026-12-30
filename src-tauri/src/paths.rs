use std::{
    net::{SocketAddr, TcpStream},
    path::PathBuf,
    time::Duration,
};

pub fn install_dir() -> Result<PathBuf, String> {
    let exe = std::env::current_exe().map_err(|e| e.to_string())?;
    exe.parent()
        .map(|p| p.to_path_buf())
        .ok_or_else(|| "cannot resolve install directory".to_string())
}

pub fn is_port_open(addr: &str) -> bool {
    let parsed: Result<SocketAddr, _> = addr.parse();
    if let Ok(sock) = parsed {
        return TcpStream::connect_timeout(&sock, Duration::from_millis(250)).is_ok();
    }
    false
}
