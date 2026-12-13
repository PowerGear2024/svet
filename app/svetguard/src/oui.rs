//! Compact MAC OUI vendor table (first three octets). Sorted for binary search.
//! Common consumer brands only — unknown prefixes return an empty name.

const OUI: &[(u32, &str)] = &[
    (0x00000C, "Cisco"),
    (0x00061B, "Lenovo"),
    (0x000C42, "MikroTik"),
    (0x0013A9, "Sony"),
    (0x0013E8, "Intel"),
    (0x001422, "Dell"),
    (0x001438, "HP"),
    (0x00146C, "Netgear"),
    (0x00155D, "Microsoft"),
    (0x00156D, "Ubiquiti"),
    (0x00166C, "Samsung"),
    (0x001788, "Philips"),
    (0x0017A4, "HP"),
    (0x001882, "Huawei"),
    (0x001A11, "Google"),
    (0x001A2F, "Cisco"),
    (0x001A80, "Sony"),
    (0x001A8A, "Samsung"),
    (0x001A92, "ASUS"),
    (0x001B11, "D-Link"),
    (0x001B21, "Intel"),
    (0x001C62, "LG"),
    (0x001CB3, "Apple"),
    (0x001D0F, "TP-Link"),
    (0x001D60, "Realtek"),
    (0x001DBA, "Sony"),
    (0x001E0B, "HP"),
    (0x001E10, "Huawei"),
    (0x001E67, "Intel"),
    (0x001E75, "LG"),
    (0x001EC2, "Apple"),
    (0x001F3B, "Intel"),
    (0x002119, "Samsung"),
    (0x00215A, "HP"),
    (0x00216A, "Intel"),
    (0x0021D1, "Samsung"),
    (0x00259E, "Huawei"),
    (0x009ACD, "Vivo"),
    (0x00E04C, "Realtek"),
    (0x00E0FC, "Huawei"),
    (0x00FC8B, "Amazon"),
    (0x0418D6, "Ubiquiti"),
    (0x045D4B, "Sony"),
    (0x049226, "ASUS"),
    (0x04D3CF, "Apple"),
    (0x04D9F5, "ASUS"),
    (0x04F938, "Huawei"),
    (0x085531, "MikroTik"),
    (0x08606E, "ASUS"),
    (0x0C1DAF, "Xiaomi"),
    (0x10604B, "HP"),
    (0x10683F, "LG"),
    (0x1449E0, "Samsung"),
    (0x1499E2, "Apple"),
    (0x14CC20, "TP-Link"),
    (0x180373, "Dell"),
    (0x1831BF, "Keenetic"),
    (0x1C7EE5, "D-Link"),
    (0x1C872C, "ASUS"),
    (0x203DBD, "LG"),
    (0x20E52A, "Netgear"),
    (0x20F3A3, "Huawei"),
    (0x240AC4, "Espressif"),
    (0x245A4C, "Ubiquiti"),
    (0x246E96, "Dell"),
    (0x246F28, "Espressif"),
    (0x280DFC, "Sony"),
    (0x286C07, "Xiaomi"),
    (0x28CDC1, "Raspberry Pi"),
    (0x28CFE9, "Apple"),
    (0x28E31F, "Xiaomi"),
    (0x2C233A, "HP"),
    (0x2C4D54, "ASUS"),
    (0x2C56DC, "ASUS"),
    (0x2CC81B, "MikroTik"),
    (0x30AEA4, "Espressif"),
    (0x30B5C2, "TP-Link"),
    (0x340804, "D-Link"),
    (0x3417EB, "Dell"),
    (0x34CE00, "Xiaomi"),
    (0x34D270, "Amazon"),
    (0x3C15C2, "Apple"),
    (0x3C22FB, "Apple"),
    (0x3C5AB4, "Google"),
    (0x3C6105, "Espressif"),
    (0x3CD92B, "HP"),
    (0x3CF862, "Intel"),
    (0x40B4CD, "Amazon"),
    (0x44650D, "Amazon"),
    (0x44A842, "Dell"),
    (0x44D9E7, "Ubiquiti"),
    (0x4846FB, "Huawei"),
    (0x488F5A, "MikroTik"),
    (0x4C5E0C, "Keenetic"),
    (0x5001BB, "Samsung"),
    (0x502B73, "Tenda"),
    (0x50465D, "ASUS"),
    (0x50642B, "Xiaomi"),
    (0x50C7BF, "TP-Link"),
    (0x50FF20, "Keenetic"),
    (0x544249, "Sony"),
    (0x546009, "Google"),
    (0x54C80F, "TP-Link"),
    (0x54EE75, "Lenovo"),
    (0x58A2B5, "LG"),
    (0x5C0A5B, "Samsung"),
    (0x5C3C27, "Samsung"),
    (0x5C514F, "Intel"),
    (0x5CF9DD, "Dell"),
    (0x6032B1, "TP-Link"),
    (0x6045CB, "ASUS"),
    (0x640980, "Xiaomi"),
    (0x64B473, "Xiaomi"),
    (0x6837E9, "Amazon"),
    (0x68D79A, "Ubiquiti"),
    (0x6C0B84, "Lenovo"),
    (0x6C3B6B, "MikroTik"),
    (0x705A0F, "Lenovo"),
    (0x70723C, "Huawei"),
    (0x744D28, "MikroTik"),
    (0x7483C2, "Ubiquiti"),
    (0x74867A, "Dell"),
    (0x74C246, "Amazon"),
    (0x7811DC, "Xiaomi"),
    (0x78843C, "Sony"),
    (0x788A20, "Ubiquiti"),
    (0x7C1E52, "Microsoft"),
    (0x7C5CF8, "Intel"),
    (0x802AA8, "Ubiquiti"),
    (0x8425DB, "Samsung"),
    (0x847BEB, "Dell"),
    (0x84CCA8, "Espressif"),
    (0x84D6D0, "Amazon"),
    (0x8853D4, "Huawei"),
    (0x88665A, "Apple"),
    (0x8C7712, "Samsung"),
    (0x8C8D28, "Intel"),
    (0x9457A5, "HP"),
    (0x94EB2C, "Google"),
    (0x98DAC4, "TP-Link"),
    (0x98FA9B, "Lenovo"),
    (0x9C8E99, "HP"),
    (0x9C99A0, "Xiaomi"),
    (0xA002DC, "Amazon"),
    (0xA0821F, "Samsung"),
    (0xA434D9, "Intel"),
    (0xA483E7, "Apple"),
    (0xA4CF12, "Espressif"),
    (0xA81B5A, "OPPO"),
    (0xA823FE, "LG"),
    (0xAC9E17, "ASUS"),
    (0xACBC32, "Apple"),
    (0xACE215, "Huawei"),
    (0xB04E26, "TP-Link"),
    (0xB49691, "Intel"),
    (0xB4B52F, "HP"),
    (0xB4E62D, "Espressif"),
    (0xB4FBE4, "Ubiquiti"),
    (0xB827EB, "Raspberry Pi"),
    (0xB82A72, "Dell"),
    (0xB869F4, "MikroTik"),
    (0xBCD074, "Apple"),
    (0xC006C3, "TP-Link"),
    (0xC0A0BB, "D-Link"),
    (0xC4366C, "LG"),
    (0xC4731E, "Samsung"),
    (0xC4AD34, "MikroTik"),
    (0xC82B96, "Espressif"),
    (0xC83A35, "Tenda"),
    (0xC85B76, "Lenovo"),
    (0xD46D6D, "Intel"),
    (0xD4AE52, "Dell"),
    (0xDC2C6E, "MikroTik"),
    (0xDC4F22, "Espressif"),
    (0xDC9FDB, "Ubiquiti"),
    (0xDCA632, "Raspberry Pi"),
    (0xDCA904, "Apple"),
    (0xE063DA, "Ubiquiti"),
    (0xE45F01, "Raspberry Pi"),
    (0xE48D8C, "MikroTik"),
    (0xEC086B, "TP-Link"),
    (0xEC94CB, "Espressif"),
    (0xF01898, "Apple"),
    (0xF09FC2, "Ubiquiti"),
    (0xF45C89, "Apple"),
    (0xF4F5D8, "Google"),
    (0xF4F5E8, "Google"),
    (0xF8BC12, "Dell"),
    (0xFC64BA, "Xiaomi"),
    (0xFC65DE, "Amazon"),
    (0xFCECDA, "Ubiquiti"),
];

/// vendor_name looks up a MAC (any common separator) and returns the brand, or "".
pub fn vendor_name(mac: &str) -> &'static str {
    let key = match oui_key(mac) {
        Some(k) => k,
        None => return "",
    };
    match OUI.binary_search_by_key(&key, |e| e.0) {
        Ok(i) => OUI[i].1,
        Err(_) => "",
    }
}

pub fn oui_key(mac: &str) -> Option<u32> {
    let hex: String = mac.chars().filter(|c| c.is_ascii_hexdigit()).collect();
    if hex.len() < 6 {
        return None;
    }
    u32::from_str_radix(&hex[..6], 16).ok()
}

pub fn oui_sorted() -> bool {
    OUI.windows(2).all(|w| w[0].0 < w[1].0)
}

#[cfg(test)]
mod tests {
    use super::*;
    #[test]
    fn table_is_sorted_and_unique() {
        assert!(oui_sorted());
        assert!(OUI.len() > 80);
    }
    #[test]
    fn known_brands() {
        assert_eq!(vendor_name("3C:22:FB:01:02:03"), "Apple");
        assert_eq!(vendor_name("50-c7-bf-11-22-33"), "TP-Link");
        assert_eq!(vendor_name("00:0c:42:aa:bb:cc"), "MikroTik");
        assert_eq!(vendor_name("24:0A:C4:00:00:01"), "Espressif");
        assert_eq!(vendor_name("50:FF:20:01:02:03"), "Keenetic");
        assert_eq!(vendor_name("B8:27:EB:00:00:01"), "Raspberry Pi");
        assert_eq!(vendor_name("00:E0:4C:11:22:33"), "Realtek");
        assert_eq!(vendor_name("F0:9F:C2:00:11:22"), "Ubiquiti");
        assert_eq!(vendor_name("11:22:33:44:55:66"), "");
        assert_eq!(vendor_name("zz"), "");
    }
}
