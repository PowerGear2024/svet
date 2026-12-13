#![cfg_attr(not(windows), allow(dead_code))]
//! Отбор соседей из таблицы ARP: только обычные IPv4-адреса локальной сети.
//!
//! `GetIpNetTable` кладёт строки `MIB_IPNETROW` сразу после `DWORD dwNumEntries`,
//! то есть со смещения 4. Это не выровнено под указатель на структуру, поэтому
//! поля читаются через `read_unaligned`. Буфер может оказаться мал
//! (`ERROR_INSUFFICIENT_BUFFER`) — его наращивают и запрос повторяют.

use std::ptr;

pub const ERROR_INSUFFICIENT_BUFFER: u32 = 122;

#[repr(C)]
#[derive(Clone, Copy)]
struct IpNetRow {
    index: u32,
    phys_len: u32,
    phys: [u8; 8],
    addr: u32,
    typ: u32,
}

const _: () = assert!(std::mem::size_of::<IpNetRow>() == 24);

pub fn is_lan_neighbor(ip: [u8; 4], mac: [u8; 6], typ: u32) -> bool {
    // 3 — dynamic, 4 — static. 2 — invalid, его не показываем.
    if typ != 3 && typ != 4 {
        return false;
    }
    // 0/8, loopback, multicast 224/4, класс E и ограниченный broadcast.
    if ip[0] == 0 || ip[0] == 127 || ip[0] >= 224 || ip == [255, 255, 255, 255] {
        return false;
    }
    // Широковещательный адрес подсети (/24 и последний октет .255).
    if ip[3] == 255 {
        return false;
    }
    let private = ip[0] == 10 || (ip[0] == 172 && (16..32).contains(&ip[1])) || (ip[0] == 192 && ip[1] == 168);
    // 169.254/16 — link-local (APIPA), это шум, не сосед в LAN.
    if !private {
        return false;
    }
    if mac == [0, 0, 0, 0, 0, 0] || mac == [0xff, 0xff, 0xff, 0xff, 0xff, 0xff] {
        return false;
    }
    if mac[0] & 1 == 1 {
        return false; // групповой MAC
    }
    true
}

pub fn fmt_ip(ip: [u8; 4]) -> String {
    format!("{}.{}.{}.{}", ip[0], ip[1], ip[2], ip[3])
}

pub fn fmt_mac(mac: [u8; 6]) -> String {
    format!("{:02X}:{:02X}:{:02X}:{:02X}:{:02X}:{:02X}", mac[0], mac[1], mac[2], mac[3], mac[4], mac[5])
}

/// Канонический вид `AA:BB:CC:DD:EE:FF`. Пустая строка, если это не MAC.
pub fn norm_mac(mac: &str) -> String {
    let hex: String = mac.chars().filter(|c| c.is_ascii_hexdigit()).map(|c| c.to_ascii_uppercase()).collect();
    if hex.len() < 12 {
        return String::new();
    }
    (0..6).map(|i| &hex[i * 2..i * 2 + 2]).collect::<Vec<_>>().join(":")
}

/// Повторяет запрос, пока буфер не вместит таблицу.
/// `query` получает указатель и ёмкость; при нехватке пишет нужный размер и возвращает 122.
pub fn read_sized_buffer(mut query: impl FnMut(*mut u8, &mut u32) -> u32) -> Vec<u8> {
    let mut cap: u32 = 256;
    for _ in 0..8 {
        if cap == 0 || cap > (1 << 20) {
            return Vec::new();
        }
        let mut buf = vec![0u8; cap as usize];
        let mut need = cap;
        let rc = query(buf.as_mut_ptr(), &mut need);
        if rc == 0 {
            return buf;
        }
        if rc != ERROR_INSUFFICIENT_BUFFER || need > (1 << 20) {
            return Vec::new();
        }
        if need > cap {
            cap = need;
        } else {
            cap = cap.saturating_mul(2).min(1 << 20);
        }
    }
    Vec::new()
}

/// Разбор `MIB_IPNETTABLE`. Одинаковые MAC схлопываются: динамическая запись (тип 3)
/// важнее статической (тип 4).
pub fn parse_ip_net_table(buf: &[u8]) -> Vec<(String, String)> {
    if buf.len() < 4 {
        return Vec::new();
    }
    let n = u32::from_le_bytes([buf[0], buf[1], buf[2], buf[3]]) as usize;
    let row_len = std::mem::size_of::<IpNetRow>();
    let mut best: Vec<(String, [u8; 4], u32)> = Vec::new();
    for i in 0..n {
        let off = 4 + i * row_len;
        if off + row_len > buf.len() {
            break;
        }
        let row = unsafe { ptr::read_unaligned(buf.as_ptr().add(off) as *const IpNetRow) };
        let ip = row.addr.to_le_bytes();
        let mut mac = [0u8; 6];
        let take = (row.phys_len as usize).min(6);
        mac[..take].copy_from_slice(&row.phys[..take]);
        if !is_lan_neighbor(ip, mac, row.typ) {
            continue;
        }
        let key = fmt_mac(mac);
        if let Some(ex) = best.iter_mut().find(|e| e.0 == key) {
            if ex.2 != 3 && row.typ == 3 {
                ex.1 = ip;
                ex.2 = row.typ;
            }
        } else {
            best.push((key, ip, row.typ));
        }
    }
    best.into_iter().map(|(mac, ip, _)| (mac, fmt_ip(ip))).collect()
}

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn filters_lan() {
        assert!(is_lan_neighbor([192, 168, 1, 20], [0x3c, 0x22, 0xfb, 1, 2, 3], 3));
        assert!(is_lan_neighbor([10, 0, 0, 2], [0xaa, 0xbb, 0xcc, 0xdd, 0xee, 0x01], 4));
        assert!(is_lan_neighbor([172, 16, 0, 1], [0xaa, 0xbb, 0xcc, 0xdd, 0xee, 0x02], 3));
        assert!(is_lan_neighbor([192, 168, 0, 5], [0x02, 0x00, 0x00, 0x00, 0x00, 0x01], 3));
        assert!(!is_lan_neighbor([172, 32, 0, 1], [0xaa, 0xbb, 0xcc, 0xdd, 0xee, 0x02], 3));
        assert!(!is_lan_neighbor([127, 0, 0, 1], [0xaa, 0xbb, 0xcc, 0xdd, 0xee, 0x03], 3));
        assert!(!is_lan_neighbor([224, 0, 0, 1], [0x01, 0x00, 0x5e, 0, 0, 1], 3));
        assert!(!is_lan_neighbor([239, 255, 255, 250], [0xaa, 0xbb, 0xcc, 0xdd, 0xee, 0x06], 3));
        assert!(!is_lan_neighbor([255, 255, 255, 255], [0xff, 0xff, 0xff, 0xff, 0xff, 0xff], 3));
        assert!(!is_lan_neighbor([192, 168, 1, 255], [0xaa, 0xbb, 0xcc, 0xdd, 0xee, 0x11], 3));
        assert!(!is_lan_neighbor([10, 0, 0, 255], [0xaa, 0xbb, 0xcc, 0xdd, 0xee, 0x12], 4));
        assert!(!is_lan_neighbor([169, 254, 8, 1], [0xaa, 0xbb, 0xcc, 0xdd, 0xee, 0x13], 3));
        assert!(!is_lan_neighbor([8, 8, 8, 8], [0xaa, 0xbb, 0xcc, 0xdd, 0xee, 0x04], 3));
        assert!(!is_lan_neighbor([192, 168, 0, 1], [0xaa, 0xbb, 0xcc, 0xdd, 0xee, 0x05], 2));
        assert!(!is_lan_neighbor([192, 168, 0, 1], [0, 0, 0, 0, 0, 0], 3));
        assert!(!is_lan_neighbor([192, 168, 0, 1], [0x01, 0x00, 0x5e, 0, 0, 1], 3));
        assert!(!is_lan_neighbor([192, 168, 0, 1], [0xff, 0xff, 0xff, 0xff, 0xff, 0xff], 4));
    }

    #[test]
    fn mac_norm() {
        assert_eq!(norm_mac("aa-bb-cc-dd-ee-ff"), "AA:BB:CC:DD:EE:FF");
        assert_eq!(norm_mac("aa:bb:cc:dd:ee:ff"), "AA:BB:CC:DD:EE:FF");
        assert_eq!(norm_mac("AABBCCDDEEFF"), "AA:BB:CC:DD:EE:FF");
        assert_eq!(norm_mac("  aa bb cc dd ee ff  "), "AA:BB:CC:DD:EE:FF");
        assert_eq!(norm_mac("bad"), "");
        assert_eq!(norm_mac(""), "");
        assert_eq!(fmt_ip([192, 168, 0, 1]), "192.168.0.1");
    }

    fn push_row(buf: &mut Vec<u8>, ip: [u8; 4], mac: [u8; 6], typ: u32) {
        buf.extend_from_slice(&1u32.to_le_bytes()); // dwIndex
        buf.extend_from_slice(&6u32.to_le_bytes()); // phys len
        buf.extend_from_slice(&mac);
        buf.extend_from_slice(&[0, 0]); // phys[6..8]
        buf.extend_from_slice(&ip); // октеты в памяти, как у dwAddr в network order
        buf.extend_from_slice(&typ.to_le_bytes());
    }

    #[test]
    fn parse_filters_and_prefers_dynamic_mac() {
        let mut body = Vec::new();
        // статическая запись раньше динамической — должен победить динамический IP
        push_row(&mut body, [192, 168, 1, 99], [0x02, 0x11, 0x22, 0x33, 0x44, 0x55], 4);
        push_row(&mut body, [192, 168, 1, 10], [0x02, 0x11, 0x22, 0x33, 0x44, 0x55], 3);
        push_row(&mut body, [169, 254, 1, 5], [0xaa, 0xbb, 0xcc, 0xdd, 0xee, 0x01], 3);
        push_row(&mut body, [192, 168, 1, 255], [0xaa, 0xbb, 0xcc, 0xdd, 0xee, 0x02], 3);
        push_row(&mut body, [224, 0, 0, 1], [0x01, 0x00, 0x5e, 0x00, 0x00, 0x01], 3);
        push_row(&mut body, [192, 168, 0, 8], [0xaa, 0xbb, 0xcc, 0xdd, 0xee, 0x03], 2);
        push_row(&mut body, [10, 1, 2, 3], [0, 0, 0, 0, 0, 0], 3);
        push_row(&mut body, [10, 1, 2, 4], [0xff, 0xff, 0xff, 0xff, 0xff, 0xff], 3);
        push_row(&mut body, [10, 1, 2, 9], [0x3c, 0x22, 0xfb, 0x00, 0x00, 0x09], 4);
        // повтор той же динамической пары не должен плодить вторую строку
        push_row(&mut body, [192, 168, 1, 77], [0x02, 0x11, 0x22, 0x33, 0x44, 0x55], 3);

        let n = (body.len() / 24) as u32;
        let mut raw = Vec::new();
        raw.extend_from_slice(&n.to_le_bytes());
        raw.extend_from_slice(&body);
        // смещение 1: строки таблицы не выровнены
        let mut unaligned = vec![0xA5u8];
        unaligned.extend_from_slice(&raw);
        let got = parse_ip_net_table(&unaligned[1..]);
        assert_eq!(got.len(), 2, "{got:?}");
        assert!(got.iter().any(|(m, ip)| m == "02:11:22:33:44:55" && ip == "192.168.1.10"));
        assert!(got.iter().any(|(m, ip)| m == "3C:22:FB:00:00:09" && ip == "10.1.2.9"));
    }

    #[test]
    fn buffer_grows_on_insufficient() {
        use std::sync::atomic::{AtomicUsize, Ordering};
        let hits = AtomicUsize::new(0);
        let buf = read_sized_buffer(|ptr, sz| {
            let n = hits.fetch_add(1, Ordering::SeqCst);
            if n < 2 {
                *sz = sz.saturating_mul(2);
                return ERROR_INSUFFICIENT_BUFFER;
            }
            if *sz >= 4 {
                unsafe { ptr::write_unaligned(ptr as *mut u32, 0u32) };
            }
            0
        });
        assert!(hits.load(Ordering::SeqCst) >= 3);
        assert!(buf.len() >= 4);
        assert!(parse_ip_net_table(&buf).is_empty());

        let empty = read_sized_buffer(|_, sz| {
            *sz = (1 << 20) + 1;
            ERROR_INSUFFICIENT_BUFFER
        });
        assert!(empty.is_empty());
    }
}
