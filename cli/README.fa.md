# NullDPI CLI

[English](README.md) · **فارسی** · [Русский](README.ru.md) · [Español](README.es.md) · [简体中文](README.zh.md)

NullDPI یک پروکسی محلی برای دور زدن DPI (HTTP + SOCKS5) با حالت packet اختیاری است.

### ساخت
```bash
go build -o nulldpi ./cli
```

### استفاده
```bash
nulldpi <command> [options]
```

### دستورات
- `start` — شروع پروکسی محلی
- `stop` — توقف نمونهٔ در حال اجرا
- `restart` — راه‌اندازی مجدد با پیکربندی ذخیره‌شده
- `status` — نمایش وضعیت و راهنمای تنظیم کلاینت
- `test` — تست اتصال به سایت‌های مسدود
- `auto` — امتحان استراتژی‌ها و ذخیرهٔ اولین مورد موفق
- `learn` — یادگیری بهترین استراتژی برای هر سایت
- `strategies` — فهرست استراتژی‌های داخلی

### مثال‌ها
```bash
nulldpi start
nulldpi start --strategy "oob:+sni"
nulldpi test
nulldpi auto
sudo nulldpi start --strategy "fake/tlsrec:-1+sni_end" --fake-ttl 4
```

### تنظیم کلاینت
```bash
export https_proxy=http://127.0.0.1:8844
export http_proxy=http://127.0.0.1:8844
export ALL_PROXY=socks5://127.0.0.1:8845
```
