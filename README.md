# DB Tunnel

Klien SSH untuk Windows: daftar host, terminal multi-panel, SFTP dua panel, port forwarding (lokal / remote / SOCKS5), keychain, dan snippet. Aplikasi berjendela sendiri (WebView2) dalam satu exe. UI internalnya ada di `http://127.0.0.1:47800`.

Awalnya dibuat untuk SQLyog. Setiap forward lokal punya port sendiri di laptop (3307, 3308, …). Di SQLyog, sambungkan ke `127.0.0.1:<port>` dan biarkan **tab SSH tidak dicentang**.

## Fitur

| Bagian | Isi |
|---|---|
| **Host** | Dikelompokkan per grup, punya warna, bisa dicari, sambung cepat `user@host:port`, duplikat. Bisa lewat jump host (ProxyJump), dengan login sandi / kunci / identitas tersimpan. |
| **Terminal** | xterm.js dengan tab dan hingga 4 panel. Belah kanan/bawah (Ctrl+Shift+D). **Siarkan** mengirim ketikan ke semua panel. Ada cari (Ctrl+F), zoom, menu snippet, sambung ulang, dan 4 tema. |
| **SFTP** | Dua panel: laptop ⇄ server atau server ⇄ server. Seret-lepas antarpanel dan dari Explorer. Unggah, unduh, folder baru, ganti nama, chmod, hapus rekursif dengan konfirmasi, serta editor teks (≤ 2 MB, Ctrl+S). Antrean transfer menampilkan progres dan bisa dibatalkan. |
| **Port forwarding** | Lokal (`-L`), remote (`-R`), dan dinamis/SOCKS5 (`-D`). Bisa nyala otomatis saat aplikasi dibuka, sambung ulang dengan backoff, dan untuk MariaDB/MySQL dicek sampai "siap". Panel "Isian SQLyog" memandu pengisian. |
| **Keychain** | Buat kunci Ed25519/RSA, impor dari `~/.ssh` atau tempel PEM (dengan passphrase), salin kunci publik, **pasang ke server** (authorized_keys, idempoten), dan ekspor. Identitas = user + kunci/sandi yang dipakai bersama oleh banyak host. |
| **Dasbor server** | CPU, RAM, swap, disk, uptime, pembaruan (termasuk keamanan), perlu reboot, kontainer Docker, dan layanan systemd yang gagal untuk host pilihan. Disegarkan tiap 60 detik. |
| **Multi-eksekusi** | Satu perintah (atau snippet) dijalankan paralel di banyak host. Hasil, kode keluar, dan durasi tampil per host. |
| **SQLyog** | Tombol **Buka di SQLyog** di forward lokal: menyalakan forward, menambah koneksi `DBT - <nama>` ke `sqlyog.ini` (tanpa sandi), lalu membuka SQLyog. Ini ditolak bila SQLyog sedang terbuka, karena SQLyog menimpa berkas itu saat ditutup. |
| **Tray & Windows** | ✕ menyembunyikan jendela ke tray (forward tetap jalan). Menu tray bisa menyalakan/mematikan tiap forward. Opsi ikut jalan saat Windows dinyalakan (`--tray`), mengingat forward yang terakhir aktif, dan notifikasi Windows bila forward putus, gagal, atau tersambung lagi. |
| **Kunci PIN** | Kunci aplikasi dengan PIN (bcrypt), otomatis terkunci setelah N menit tanpa aktivitas. Saat terkunci, seluruh API menolak (423). Lima PIN salah memicu jeda yang makin lama. |
| **Cadangan** | Ekspor/impor terenkripsi (AES-256-GCM, kunci scrypt dari sandi cadangan) untuk pindah laptop. Impor bisa digabung atau mengganti; data lama dicadangkan dulu. |
| **Impor host** | Dari `~/.ssh/config`, sesi PuTTY, dan koneksi SSH di SQLyog. |
| **Rekam sesi** | Keluaran terminal disimpan bersih (tanpa kode ANSI) ke `Documents\DbTunnel-sesi\<host>\<waktu>.log`. |
| **Pembaruan** | Mengecek GitHub Releases. Bila ada versi baru, exe diunduh, diverifikasi, ditukar, lalu aplikasi dibuka ulang. |
| **Lainnya** | Known Hosts (TOFU, hapus untuk mempercayai ulang), Snippet, Log, Setelan terminal/keepalive, dan palet perintah **Ctrl+K**. |

## Build

```powershell
npm install          # sekali saja: Tailwind + xterm.js
npm run css          # web/input.css + web/index.html + web/js -> web/app.css
go run github.com/tc-hib/go-winres@latest make --arch amd64   # ikon + info versi (winres/)
go build -ldflags "-H windowsgui -s -w" -o DbTunnel.exe .
```

Folder `web/vendor/` berisi salinan xterm.js 6 beserta addon fit, search dan web-links (MIT) dari `node_modules/@xterm/*`.

## Catatan keamanan & perilaku

- Data ada di `%APPDATA%\DbTunnel\data.json`. Sandi, passphrase dan kunci privat dienkripsi DPAPI, jadi hanya bisa dibuka akun Windows yang sama. Log ada di `%APPDATA%\DbTunnel\log.txt`.
- `servers.json` dari versi 1 dimigrasi otomatis menjadi host (grup "Tunnel DB") beserta forward-nya, lalu berkas lamanya diganti nama menjadi `servers.json.v1.bak`.
- Kalau login ditolak, percobaan langsung dihentikan dan tidak diulang, supaya IP tidak diblokir fail2ban. Keyboard-interactive hanya dijawab sekali.
- Sidik jari host dikunci sejak koneksi pertama. Kalau kunci server berubah, koneksi ditolak sampai barisnya dihapus di **Known Hosts**.
- API hanya menerima Host/Origin `127.0.0.1:47800` ditambah token yang berlaku selama satu kali jalan, sebagai perlindungan dari DNS-rebinding dan CSRF. Token di URL hanya diterima untuk WebSocket terminal dan unduhan.
- Hapus rekursif menolak folder yang terlalu dangkal (mis. `/etc`, `C:\Windows`).
- Akun khusus tunnel (`PermitTTY no`) memang tidak bisa membuka terminal. Pesan galatnya menjelaskan hal ini.
- Dengan setelan bawaan, ✕ hanya menyembunyikan jendela ke tray. **Keluar** (sidebar atau menu tray) mematikan semua forward, terminal dan SFTP. Membuka exe lagi memunculkan jendela yang sudah ada.
- Berkas cadangan tidak memuat PIN, dan tetap terenkripsi walau disalin ke mana pun. Tanpa sandi cadangan, isinya tidak bisa dibuka.
- Rilis: unggah `DbTunnel.exe` sebagai aset GitHub Release bertag `vX.Y.Z` (sama dengan `appVersion` di `update.go`).
- Untuk pengujian: `DBTUNNEL_HEADLESS=1` (tanpa jendela) dan `DBTUNNEL_PORT=<port>` (berjalan berdampingan dengan aplikasi yang sedang dipakai).
