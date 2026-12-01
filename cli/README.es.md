# NullDPI CLI

[English](README.md) · [فارسی](README.fa.md) · [Русский](README.ru.md) · **Español** · [简体中文](README.zh.md)

NullDPI es un proxy local para evadir DPI (HTTP + SOCKS5) con modo paquete opcional.

### Compilación
```bash
go build -o nulldpi ./cli
```

### Uso
```bash
nulldpi <command> [options]
```

### Comandos
- `start` — iniciar el proxy local
- `stop` — detener la instancia en ejecución
- `restart` — reiniciar con la configuración guardada
- `status` — estado y pistas de configuración del cliente
- `test` — probar conectividad a sitios bloqueados
- `auto` — probar estrategias y guardar la primera que funcione
- `learn` — recordar la mejor estrategia por sitio
- `strategies` — listar estrategias integradas

### Ejemplos
```bash
nulldpi start
nulldpi start --strategy "oob:+sni"
nulldpi test
nulldpi auto
sudo nulldpi start --strategy "fake/tlsrec:-1+sni_end" --fake-ttl 4
```

### Configuración del cliente
```bash
export https_proxy=http://127.0.0.1:8844
export http_proxy=http://127.0.0.1:8844
export ALL_PROXY=socks5://127.0.0.1:8845
```
