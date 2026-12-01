# NullDPI CLI

[English](README.md) · [فارسی](README.fa.md) · **Русский** · [Español](README.es.md) · [简体中文](README.zh.md)

NullDPI — локальный прокси для обхода DPI (HTTP + SOCKS5) с необязательным пакетным режимом.

### Сборка
```bash
go build -o nulldpi ./cli
```

### Использование
```bash
nulldpi <command> [options]
```

### Команды
- `start` — запуск локального прокси
- `stop` — остановка запущенного экземпляра
- `restart` — перезапуск с сохранённой конфигурацией
- `status` — состояние и подсказки по настройке клиента
- `test` — проверка доступа к заблокированным сайтам
- `auto` — перебор стратегий и сохранение первой рабочей
- `learn` — запоминание лучшей стратегии для каждого сайта
- `strategies` — список встроенных стратегий

### Примеры
```bash
nulldpi start
nulldpi start --strategy "oob:+sni"
nulldpi test
nulldpi auto
sudo nulldpi start --strategy "fake/tlsrec:-1+sni_end" --fake-ttl 4
```

### Настройка клиента
```bash
export https_proxy=http://127.0.0.1:8844
export http_proxy=http://127.0.0.1:8844
export ALL_PROXY=socks5://127.0.0.1:8845
```
