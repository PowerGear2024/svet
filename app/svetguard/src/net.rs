#![cfg_attr(not(windows), allow(dead_code))]
//! Разбор таблиц TCP/UDP, которые отдаёт iphlpapi.
//! Адрес в строке — четыре октета в порядке памяти (младший байт DWORD — первый октет).
//! Порт — младшие 16 бит DWORD в сетевом порядке.

use crate::store::json_escape;

#[derive(Clone, Debug, PartialEq)]
pub struct Conn {
    pub proto: String,
    pub local_addr: String,
    pub local_port: u16,
    pub remote_addr: String,
    pub remote_port: u16,
    pub state: String,
    pub pid: u32,
    pub process: String,
}

pub fn ip_of(v: u32) -> String {
    let b = v.to_le_bytes();
    format!("{}.{}.{}.{}", b[0], b[1], b[2], b[3])
}

pub fn port_of(v: u32) -> u16 {
    u16::from_be((v & 0xffff) as u16)
}

fn tcp_state(s: u32) -> &'static str {
    match s {
        1 => "CLOSED",
        2 => "LISTEN",
        3 => "SYN_SENT",
        4 => "SYN_RCVD",
        5 => "ESTABLISHED",
        6 => "FIN_WAIT1",
        7 => "FIN_WAIT2",
        8 => "CLOSE_WAIT",
        9 => "CLOSING",
        10 => "LAST_ACK",
        11 => "TIME_WAIT",
        12 => "DELETE_TCB",
        _ => "OTHER",
    }
}

fn read_u32(buf: &[u8], off: usize) -> Option<u32> {
    let b = buf.get(off..off + 4)?;
    Some(u32::from_le_bytes([b[0], b[1], b[2], b[3]]))
}

pub fn parse_tcp(buf: &[u8]) -> Vec<Conn> {
    parse_rows(buf, 24, true)
}

pub fn parse_udp(buf: &[u8]) -> Vec<Conn> {
    parse_rows(buf, 12, false)
}

fn parse_rows(buf: &[u8], stride: usize, tcp: bool) -> Vec<Conn> {
    if buf.len() < 4 || stride == 0 {
        return Vec::new();
    }
    let n = read_u32(buf, 0).unwrap_or(0) as usize;
    if n > 100_000 {
        return Vec::new();
    }
    let mut out = Vec::new();
    for i in 0..n {
        let off = 4 + i * stride;
        if off + stride > buf.len() {
            break;
        }
        if tcp {
            let state = read_u32(buf, off).unwrap_or(0);
            let local = read_u32(buf, off + 4).unwrap_or(0);
            let lp = read_u32(buf, off + 8).unwrap_or(0);
            let remote = read_u32(buf, off + 12).unwrap_or(0);
            let rp = read_u32(buf, off + 16).unwrap_or(0);
            let pid = read_u32(buf, off + 20).unwrap_or(0);
            out.push(Conn {
                proto: "tcp".into(),
                local_addr: ip_of(local),
                local_port: port_of(lp),
                remote_addr: ip_of(remote),
                remote_port: port_of(rp),
                state: tcp_state(state).into(),
                pid,
                process: String::new(),
            });
        } else {
            let local = read_u32(buf, off).unwrap_or(0);
            let lp = read_u32(buf, off + 4).unwrap_or(0);
            let pid = read_u32(buf, off + 8).unwrap_or(0);
            out.push(Conn {
                proto: "udp".into(),
                local_addr: ip_of(local),
                local_port: port_of(lp),
                remote_addr: String::new(),
                remote_port: 0,
                state: "LISTEN".into(),
                pid,
                process: String::new(),
            });
        }
    }
    out
}

fn external(addr: &str) -> bool {
    !addr.is_empty() && addr != "0.0.0.0" && !addr.starts_with("127.")
}

/// Сначала внешние ESTABLISHED, затем слушающие TCP и UDP. Не больше 80 строк.
pub fn select(tcp: Vec<Conn>, udp: Vec<Conn>) -> Vec<Conn> {
    let mut est = Vec::new();
    let mut listen = Vec::new();
    for c in tcp {
        match c.state.as_str() {
            "ESTABLISHED" if external(&c.remote_addr) => est.push(c),
            "LISTEN" => listen.push(c),
            _ => {}
        }
    }
    listen.extend(udp);
    const CAP: usize = 80;
    if est.len() > 60 {
        est.truncate(60);
    }
    let room = CAP.saturating_sub(est.len());
    if listen.len() > room {
        listen.truncate(room);
    }
    est.extend(listen);
    est
}

pub fn to_json(rows: &[Conn]) -> String {
    let mut body = String::from("[");
    for (i, c) in rows.iter().enumerate() {
        if i > 0 {
            body.push(',');
        }
        let proc = clip(&c.process, 80);
        body.push_str(&format!(
            r#"{{"proto":"{}","local_addr":"{}","local_port":{},"remote_addr":"{}","remote_port":{},"state":"{}","pid":{},"process":"{}"}}"#,
            json_escape(&c.proto),
            json_escape(&c.local_addr),
            c.local_port,
            json_escape(&c.remote_addr),
            c.remote_port,
            json_escape(&c.state),
            c.pid,
            json_escape(&proc),
        ));
    }
    body.push(']');
    body
}

fn clip(s: &str, n: usize) -> String {
    let mut t: String = s.chars().take(n).collect();
    if s.chars().count() > n {
        t.push('…');
    }
    t
}

#[cfg(test)]
mod tests {
    use super::*;

    fn u32le(v: u32) -> [u8; 4] {
        v.to_le_bytes()
    }

    fn ip_bytes(o: [u8; 4]) -> [u8; 4] {
        u32le(u32::from_le_bytes(o))
    }

    fn port_bytes(port: u16) -> [u8; 4] {
        let be = port.to_be_bytes();
        [be[0], be[1], 0, 0]
    }

    #[test]
    fn established_then_listen_skip_loopback() {
        assert_eq!(port_of(u32::from_le_bytes(port_bytes(443))), 443);
        assert_eq!(ip_of(u32::from_le_bytes([10, 0, 0, 5])), "10.0.0.5");
        let mut tcp = Vec::new();
        tcp.extend_from_slice(&1u32.to_le_bytes()); // перезапишем счётчик
        tcp.clear();
        tcp.extend_from_slice(&3u32.to_le_bytes());
        // loopback established — не показываем
        tcp.extend_from_slice(&5u32.to_le_bytes());
        tcp.extend_from_slice(&ip_bytes([127, 0, 0, 1]));
        tcp.extend_from_slice(&port_bytes(50000));
        tcp.extend_from_slice(&ip_bytes([127, 0, 0, 1]));
        tcp.extend_from_slice(&port_bytes(80));
        tcp.extend_from_slice(&4u32.to_le_bytes());
        // внешнее established
        tcp.extend_from_slice(&5u32.to_le_bytes());
        tcp.extend_from_slice(&ip_bytes([10, 0, 0, 5]));
        tcp.extend_from_slice(&port_bytes(51515));
        tcp.extend_from_slice(&ip_bytes([8, 8, 8, 8]));
        tcp.extend_from_slice(&port_bytes(443));
        tcp.extend_from_slice(&100u32.to_le_bytes());
        // listen
        tcp.extend_from_slice(&2u32.to_le_bytes());
        tcp.extend_from_slice(&ip_bytes([0, 0, 0, 0]));
        tcp.extend_from_slice(&port_bytes(445));
        tcp.extend_from_slice(&ip_bytes([0, 0, 0, 0]));
        tcp.extend_from_slice(&port_bytes(0));
        tcp.extend_from_slice(&4u32.to_le_bytes());

        let mut udp = Vec::new();
        udp.extend_from_slice(&1u32.to_le_bytes());
        udp.extend_from_slice(&ip_bytes([0, 0, 0, 0]));
        udp.extend_from_slice(&port_bytes(53));
        udp.extend_from_slice(&12u32.to_le_bytes());

        let rows = select(parse_tcp(&tcp), parse_udp(&udp));
        assert_eq!(rows.len(), 3);
        assert_eq!(rows[0].state, "ESTABLISHED");
        assert_eq!(rows[0].remote_addr, "8.8.8.8");
        assert_eq!(rows[0].remote_port, 443);
        assert_eq!(rows[0].local_addr, "10.0.0.5");
        assert_eq!(rows[0].local_port, 51515);
        assert_eq!(rows[0].pid, 100);
        assert_eq!(rows[1].state, "LISTEN");
        assert_eq!(rows[1].proto, "tcp");
        assert_eq!(rows[1].local_port, 445);
        assert_eq!(rows[2].proto, "udp");
        assert_eq!(rows[2].local_port, 53);
        assert_eq!(rows[2].pid, 12);
        let js = to_json(&rows);
        assert!(js.starts_with("[{\"proto\":\"tcp\""));
        assert!(js.contains("\"process\":\"\""));
    }

    #[test]
    fn cap_keeps_room_for_listeners() {
        let mut tcp = Vec::new();
        for i in 0..70 {
            tcp.push(Conn {
                proto: "tcp".into(),
                local_addr: "10.0.0.2".into(),
                local_port: 1000 + i,
                remote_addr: "1.2.3.4".into(),
                remote_port: 443,
                state: "ESTABLISHED".into(),
                pid: i as u32,
                process: String::new(),
            });
        }
        tcp.push(Conn {
            proto: "tcp".into(),
            local_addr: "0.0.0.0".into(),
            local_port: 80,
            remote_addr: "0.0.0.0".into(),
            remote_port: 0,
            state: "LISTEN".into(),
            pid: 4,
            process: String::new(),
        });
        let rows = select(tcp, Vec::new());
        assert_eq!(rows.len(), 61);
        assert_eq!(rows[60].state, "LISTEN");
        assert!(rows[..60].iter().all(|c| c.state == "ESTABLISHED"));
    }
}
