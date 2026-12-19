# DB Tunnel

Terowongan SSH ke MariaDB/MySQL untuk banyak server sekaligus. Aplikasi Windows ber-jendela (WebView2); UI internal di `http://127.0.0.1:47800`.
Tiap server yang diaktifkan mendapat port lokal sendiri (3307, 3308, …), dan SQLyog cukup tersambung ke `127.0.0.1:<port>` dengan **tab SSH tidak dicentang**.

## Build

```powershell
npm install          # sekali saja, untuk Tailwind
npm run css          # web/input.css + index.html -> web/app.css
go run github.com/tc-hib/go-winres@latest make --arch amd64   # ikon + info versi (winres/)
go build -ldflags "-H windowsgui -s -w" -o DbTunnel.exe .
```

## Catatan

- Konfigurasi ada di `%APPDATA%\DbTunnel\servers.json`. Password & passphrase dienkripsi DPAPI, jadi hanya bisa dibuka akun Windows yang sama. Log ada di `%APPDATA%\DbTunnel\log.txt`.
- Login: password, keyboard-interactive (PAM) dan/atau kunci privat OpenSSH.
- Kalau login ditolak, tunnel langsung dihentikan dan tidak dicoba ulang, supaya IP tidak diblokir fail2ban.
- Gangguan jaringan memicu sambung ulang otomatis dengan backoff 2–30 detik. Keepalive dikirim tiap 20 detik.
- Sidik jari host dikunci sejak koneksi pertama. Kalau berubah, tunnel ditolak; reset sidik jari lewat Edit.
- API hanya menerima Host/Origin `127.0.0.1:47800` dan token yang berlaku selama satu kali jalan, sebagai perlindungan dari DNS-rebinding dan CSRF.
- Jendela sendiri (WebView2) dengan ikon. Menutup jendela = semua tunnel mati; membuka exe lagi memunculkan jendela yang ada.
