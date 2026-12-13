//! Отбор соседей из таблицы ARP: только обычные IPv4-адреса локальной сети.

pub fn is_lan_neighbor(ip: [u8; 4], mac: [u8; 6], typ: u32) -> bool {
    // 3 — dynamic, 4 — static. 2 — invalid/incomplete, его не показываем.
    if typ != 3 && typ != 4 {
        return false;
    }
    if ip[0] == 0 || ip[0] == 127 || ip[0] >= 224 || ip == [255, 255, 255, 255] {
        return false;
    }
    let private = ip[0] == 10
        || (ip[0] == 172 && (16..32).contains(&ip[1]))
        || (ip[0] == 192 && ip[1] == 168)
        || (ip[0] == 169 && ip[1] == 254);
    if !private {
        return false;
    }
    if mac == [0, 0, 0, 0, 0, 0] || mac == [0xff, 0xff, 0xff, 0xff, 0xff, 0xff] {
        return false;
    }
    if mac[0] & 1 == 1 {
        return false; // групповой или широковещательный MAC
    }
    true
}

pub fn fmt_ip(ip: [u8; 4]) -> String {
    format!("{}.{}.{}.{}", ip[0], ip[1], ip[2], ip[3])
}

pub fn fmt_mac(mac: [u8; 6]) -> String {
    format!("{:02X}:{:02X}:{:02X}:{:02X}:{:02X}:{:02X}", mac[0], mac[1], mac[2], mac[3], mac[4], mac[5])
}

pub fn norm_mac(mac: &str) -> String {
    let hex: String = mac.chars().filter(|c| c.is_ascii_hexdigit()).map(|c| c.to_ascii_uppercase()).collect();
    if hex.len() < 12 {
        return mac.trim().to_ascii_uppercase();
    }
    (0..6).map(|i| &hex[i * 2..i * 2 + 2]).collect::<Vec<_>>().join(":")
}

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn filters_lan() {
        assert!(is_lan_neighbor([192, 168, 1, 20], [0x3c, 0x22, 0xfb, 1, 2, 3], 3));
        assert!(is_lan_neighbor([10, 0, 0, 2], [0xaa, 0xbb, 0xcc, 0xdd, 0xee, 0x01], 4));
        assert!(is_lan_neighbor([172, 16, 0, 1], [0xaa, 0xbb, 0xcc, 0xdd, 0xee, 0x02], 3));
        assert!(!is_lan_neighbor([172, 32, 0, 1], [0xaa, 0xbb, 0xcc, 0xdd, 0xee, 0x02], 3));
        assert!(!is_lan_neighbor([127, 0, 0, 1], [0xaa, 0xbb, 0xcc, 0xdd, 0xee, 0x03], 3));
        assert!(!is_lan_neighbor([224, 0, 0, 1], [0x01, 0x00, 0x5e, 0, 0, 1], 3));
        assert!(!is_lan_neighbor([255, 255, 255, 255], [0xff, 0xff, 0xff, 0xff, 0xff, 0xff], 3));
        assert!(!is_lan_neighbor([8, 8, 8, 8], [0xaa, 0xbb, 0xcc, 0xdd, 0xee, 0x04], 3));
        assert!(!is_lan_neighbor([192, 168, 0, 1], [0xaa, 0xbb, 0xcc, 0xdd, 0xee, 0x05], 2));
        assert!(!is_lan_neighbor([192, 168, 0, 1], [0, 0, 0, 0, 0, 0], 3));
        assert!(!is_lan_neighbor([192, 168, 0, 1], [0x01, 0x00, 0x5e, 0, 0, 1], 3));
    }

    #[test]
    fn mac_norm() {
        assert_eq!(norm_mac("aa-bb-cc-dd-ee-ff"), "AA:BB:CC:DD:EE:FF");
        assert_eq!(fmt_ip([192, 168, 0, 1]), "192.168.0.1");
    }
}
