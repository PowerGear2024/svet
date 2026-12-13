// Потоковый шифр ключа UkraineAlarm. Один и тот же текст
// считает build.rs (запечатывание) и svetalert (вскрытие).
// Ключ зависит только от соли, ключа и индекса — XOR обратим.

#[allow(dead_code)]
fn ua_fnv1a(data: &[u8]) -> u32 {
    let mut h = 0x811c9dc5u32;
    for &b in data {
        h ^= b as u32;
        h = h.wrapping_mul(0x01000193);
    }
    h
}

fn ua_keystream(key: &[u8], salt: &[u8], i: usize) -> u8 {
    if key.is_empty() || salt.is_empty() {
        return 0xA5;
    }
    let mut x = key[i % key.len()] ^ salt[i % salt.len()];
    x = x.wrapping_add((i as u8).wrapping_mul(0x5b));
    x = x.rotate_left((i as u32) % 7 + 1);
    let j = i.wrapping_mul(17).wrapping_add(salt[i % salt.len()] as usize) % key.len();
    let rot = (salt[(i + 3) % salt.len()] % 7) + 1;
    x ^= key[j].rotate_left(rot as u32);
    x = x.wrapping_mul(0x9d).wrapping_add(salt[i.wrapping_mul(3) % salt.len()]);
    x ^= (i as u8).rotate_left(3);
    let r = (key[(i + 5) % key.len()] % 7) + 1;
    x = x.rotate_left(r as u32).wrapping_add(key[(i + 11) % key.len()]);
    x ^= salt[(i + 7) % salt.len()].rotate_right((i % 5) as u32);
    let k2 = key[(i.wrapping_mul(5).wrapping_add(9)) % key.len()];
    let s2 = salt[(i.wrapping_mul(7).wrapping_add(1)) % salt.len()];
    x = x.wrapping_add(k2).rotate_left((s2 % 5) as u32 + 1) ^ s2.rotate_left((i % 3) as u32);
    x ^= key[(x as usize) % key.len()].wrapping_add((i as u8).rotate_left(1));
    x
}
