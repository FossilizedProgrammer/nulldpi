# NullDPI

[English](README.md) · [فارسی](README.fa.md) · [Русский](README.ru.md) · **Español** · [简体中文](README.zh.md)

Herramienta de línea de comandos para Linux que intenta evadir el filtrado DPI con un
**proxy local que no requiere root** y, cuando es necesario, activa el modo avanzado
**a nivel de paquetes** usando el motor de paquetes incluido.

Objetivo principal: evadir el filtrado sobre tu propia conexión directa, sin relés y
sin VPN. La primera fase se centra en Linux y el CLI.

---

## 1) Arquitectura

```
                        Modo por defecto (sin root)
┌──────────┐  HTTP CONNECT  o  ┌──────────────────────────────┐
│ browser/ │  SOCKS5 CONNECT   │      NullDPI (proxy local)   │
│   app    │ ───────────────►  │  ┌────────────────────────┐  │
└──────────┘                   │  │ DoH resolver           │  │
                               │  ├────────────────────────┤  │
                               │  │ desync engine:         │  │
                               │  │  tlsrec / split /      │  │
                               │  │  disorder / oob /      │  │
                               │  │  chunk / tlsminor      │  │
                               │  └────────────────────────┘  │
                               └───────────────┬──────────────┘
                                               │ TCP directo
                                               ▼
                                         Internet / servidor

                        Modo avanzado (requiere root)
┌──────────┐    nftables     ┌──────────────┐   NFQUEUE 200   ┌─────────────┐
│  sistema │ ──────────────► │ packet engine│ ◄────────────── │  recipes    │
└──────────┘   (kernel)      │  + Lua       │                 │             │
                               └──────────────┘                 └─────────────┘
```

### ¿Por qué dos modos?

- El modo packet toma paquetes del kernel mediante **NFQUEUE** y requiere **root** para
  manipular paquetes (fake, cambios de TTL, recálculo de checksum, etc.). Su motor está
  en `upstream/` y es independiente del proxy.
- Para el objetivo principal (sin root) se implementó un proxy local que aplica
  técnicas efectivas a nivel TCP en espacio de usuario:
  - **tlsrec**: divide el ClientHello en dos registros TLS (compatible con el estándar
    TLS, pero en algunas redes solo pasa el handshake y se bloquea después de ~64KB)
  - **split / sni-split**: corte en un offset arbitrario o dentro del SNI, con varios
    puntos de corte
  - **disorder**: envía el primer fragmento con `TTL=1` para que solo el DPI lo vea y
    el servidor lo reciba después (por retransmisión)
  - **oob**: envía un byte urgente con `MSG_OOB` en el límite del corte
  - **chunk**: divide en fragmentos del mismo tamaño
  - **tlsminor**: cambia la versión minor del registro TLS
  - **dcsmix**: cambia las mayúsculas/minúsculas del Host en HTTP plano
  - **fake** (solo root/CAP_NET_RAW): envía un ClientHello señuelo con seq aleatorio
    y TTL bajo antes de los datos reales; el DPI lo ve y el servidor lo descarta
- Se levantan dos listeners a la vez y ambos usan el mismo motor desync:
  **HTTP proxy** (por defecto `127.0.0.1:8844`) y **SOCKS5** (por defecto
  `127.0.0.1:8845`). SOCKS5 soporta solo `CONNECT`, solo en loopback y opcionalmente
  con usuario/contraseña (`--socks-auth user:pass`).
- El DNS también estaba envenenado en este entorno; el proxy resuelve los nombres por
  sí mismo mediante **DNS-over-HTTPS** (por defecto `1.1.1.1`), cachea el resultado y
  rechaza respuestas falsas (bogon, loopback, direcciones de página de bloqueo, etc.).
- Una estrategia exitosa se aprende por dominio (`learn`) y se aplica automáticamente
  la próxima vez para ese dominio, incluso si la estrategia global es `none`.

---

## 2) Compilación

Requisito: Go 1.22 o más reciente.

```bash
go build -o nulldpi ./cli
go build -o nulldpi-desktop ./desktop
```

El código fuente del motor del modo packet está en `upstream/` (clonado) y no es
necesario para el modo proxy.

Las guías completas en varios idiomas (persa, inglés, ruso, español, chino) están en
`cli/README.md` y `desktop/README.md`.

---

## 3) Comandos

```bash
./nulldpi start                 # proxy local: HTTP en 8844, SOCKS5 en 8845
./nulldpi status                # estado + pistas de configuración del cliente
./nulldpi test                  # prueba YouTube/Facebook/WhatsApp/Telegram
./nulldpi test --domains all    # prueba todos los objetivos (incluye Instagram y X)
./nulldpi auto                  # aprendizaje per-host, estrategia global none
./nulldpi learn                 # estrategia separada por sitio
./nulldpi learn --reset         # borra la memoria per-host
./nulldpi restart               # reinicia con la configuración guardada
./nulldpi stop
./nulldpi strategies            # lista de estrategias

# Modo packet avanzado (root):
./nulldpi start --mode packet --dry-run   # solo muestra comandos nft/engine
sudo ./nulldpi start --mode packet
sudo ./nulldpi stop
```

Opciones comunes:

| Opción | Descripción |
|---|---|
| `--port N` | puerto del proxy HTTP (por defecto 8844) |
| `--socks-port N` | puerto del proxy SOCKS5 (por defecto 8845) |
| `--socks-auth U:P` | activa usuario/contraseña en SOCKS5 |
| `--http-mod M` | ajuste HTTP plano; actualmente `dcsmix` |
| `--fake-ttl N` | TTL del paquete señuelo (por defecto 4, solo root) |
| `--fake-md5` | añade firma TCP MD5 al paquete señuelo (solo root) |
| `--fake-sni NAME` | SNI usado dentro del paquete señuelo (solo root) |
| `--strategy S` | nombre de estrategia, p. ej. `oob:+sni` o `split:10` (por defecto `none`) |
| `--mode proxy\|packet` | modo de ejecución |
| `--doh URLS` | endpoints DoH separados por coma |
| `--timeout SEC` | tiempo límite por petición |
| `--domains LIST` | `default`, `all` o lista de nombres |

La configuración se guarda en `~/.config/nulldpi/config.json` y PID/logs en
`~/.local/state/nulldpi/`.

---

## 4) Estrategias

La posición de corte puede ser un número absoluto o un ancla: `sni`, `sni_mid`,
`sni_end`, `host`, `mid`, `end`, `null`, con offset como `3+sni` o `-1+sni_end`.
Varias posiciones se separan por coma (`split:1,3,7`) y los pasos se encadenan
con `/`.

| Estrategia | Qué hace |
|---|---|
| `tlsrec:<pos>[:delay]` | divide el ClientHello en dos registros TLS, corte en `pos` (por defecto centro del SNI) |
| `sni-split[:delay]` | divide dentro del nombre SNI en dos segmentos TCP |
| `split:<pos>[:delay]` | corte en offset/ancla arbitrario (varios puntos con coma) |
| `disorder:<pos>[:delay]` | el primer fragmento va con `TTL=1` y llega después del retransmit; el DPI pierde el orden |
| `oob:<pos>[:delay]` | un byte urgente con `MSG_OOB` en el límite del corte |
| `chunk:<size>[:delay]` | divide en fragmentos del mismo tamaño |
| `tlsminor:<ver>` | reescribe la versión minor del registro TLS |
| `first-byte` | corte después del primer byte |
| `fake[:delay]` | envía un ClientHello señuelo antes de los datos reales; **solo root o CAP_NET_RAW** |
| `none` | solo DoH activo, sin manipulación |

Por defecto `none`; la mejor forma es ejecutar `learn` para que se encuentre y
guarde una estrategia adecuada por dominio. Ejemplos encadenados:

```bash
./nulldpi learn
./nulldpi start
./nulldpi start --strategy "oob:+sni"
./nulldpi start --strategy "oob:+sni/chunk:5"
./nulldpi start --strategy "split:1,3"
```

El retraso por defecto entre fragmentos es 10 ms para que el kernel no los vuelva
a fusionar. Si una página se bloquea después de unas decenas de KB, quite `tlsrec`
y pruebe `oob:+sni`.

### Niveles de privilegio

NullDPI detecta el nivel de privilegio al arrancar y activa las funciones en
consecuencia:

| Acceso | Funciones |
|---|---|
| root o `CAP_NET_RAW` | todas las estrategias, incluido `fake` con `--fake-ttl`/`--fake-md5`/`--fake-sni`, y `--mode packet` |
| sin root | solo estrategias de espacio de usuario: `tlsrec`, `split`, `disorder`, `oob`, `chunk`, `tlsminor`, `first-byte`, `dcsmix` |

- Si se selecciona `fake` sin suficientes privilegios, el programa se detiene **antes
  de arrancar** con un error claro.
- `auto` y `learn` añaden candidatos `fake` solo cuando hay suficientes privilegios,
  por lo que ninguna prueba falla inútilmente en una ejecución normal.
- Una estrategia aprendida que requiere root se ignora al ejecutar sin root.
- `status` muestra la línea `privileges:` para saber qué funciones están activas.

`learn` prueba cada dominio por separado y guarda la primera estrategia que devuelve
el **cuerpo real de la página** en `~/.local/state/nulldpi/learned.json`; el proxy
consulta primero la memoria de ese dominio al hacer CONNECT y después la estrategia
global. `auto` hace exactamente lo mismo y al final pone la estrategia global en
`none`, porque los trucos solo se necesitan para sitios filtrados y aplicarlos a
otros dominios puede ralentizar o bloquear el tráfico. `auto`/`learn`/`test`
ignoran la memoria per-host al evaluar candidatos para que el resultado sea real.

---

## 5) Resultados reales de pruebas en este entorno

Entorno de prueba: Linux, usuario sin root, el DNS del sistema devuelve la dirección
falsa `10.10.34.36` para dominios filtrados. Todas las pruebas fueron **conexiones
TCP directas** desde dentro del proxy, sin ningún proxy externo.

| Sitio | Directo (DNS del sistema) | A través del proxy | Estrategia aprendida |
|---|---|---|---|
| YouTube | fail | 200 (página completa) | `oob:+sni` |
| Facebook | fail | 200 (página completa) | `oob:+sni` |
| WhatsApp Web | fail | 200 (página completa) | `oob:+sni` |
| Reddit | — | — | no probado |
| Instagram | — | — | no probado |

Notas:

- El fallo "directo" se debe principalmente al **DNS envenenado**; tras DoH, los
  sitios filtrados también se encuentran con **RST después del ClientHello** (SNI-DPI).
- Antes `tlsrec` devolvía HTTP 200 pero el DPI mataba la conexión silenciosamente
  después de unos 64KB; el navegador se quedaba para siempre en "transferring data".
  Ahora `test` lee de verdad el cuerpo de la página (32KB) y lo reporta como
  `stalled`.
- `oob:+sni` envía un byte urgente entre dos segmentos: el flujo TLS queda intacto,
  pero el DPI no puede reconstruir el ClientHello. En esta red toda la página se
  descarga con esta estrategia.
- En dominios no filtrados (p. ej. Cloudflare) se aplica la estrategia `none`; `oob`
  allí puede causar bloqueos, por eso la estrategia global es `none` y los trucos
  van solo per-host.
- Reddit sustituyó a Telegram en la lista por defecto y aún no se ha probado en esta
  red; ejecuta `nulldpi test --domains reddit` para un resultado real.
- Los resultados dependen de tu red; ejecuta siempre `auto` y `test` en tu propia red.

---

## 6) Configuración del cliente

```bash
export https_proxy=http://127.0.0.1:8844
export http_proxy=http://127.0.0.1:8844

# o para aplicaciones que quieren SOCKS5:
export ALL_PROXY=socks5://127.0.0.1:8845
```

Para un navegador o aplicación, configura manualmente el proxy HTTP en
`127.0.0.1:8844` o el proxy SOCKS5 en `127.0.0.1:8845`. Ambos comparten un motor
y una estrategia.

Ejemplo con curl (como root también puedes activar el señuelo):

```bash
sudo ./nulldpi start --strategy "fake/tlsrec:-1+sni_end" --fake-ttl 4
```

```bash
curl --socks5-hostname 127.0.0.1:8845 https://www.youtube.com/
```

SOCKS5 actualmente soporta solo `CONNECT` (TCP): solo loopback, opcionalmente con
usuario/contraseña (RFC 1929) y sin `UDP ASSOCIATE` (por lo que UDP/QUIC no pasa).

Con autenticación:

```bash
./nulldpi start --socks-auth me:secret
curl --socks5-hostname me:secret@127.0.0.1:8845 https://www.youtube.com/
```

Si el navegador usa QUIC, el tráfico UDP no pasa por el proxy; desactiva QUIC en el
navegador si tienes problemas.

---

## 7) Modo packet (opcional, root)

Requisitos previos:

- Compilar el motor de paquetes:
  ```bash
  cd upstream
  make -C nfq2            # genera un ejecutable en nfq2/
  ```
  Paquetes necesarios:
  - Debian/Ubuntu: `build-essential zlib1g-dev libnetfilter-queue-dev libmnl-dev libluajit-5.1-dev`
  - Fedora: `gcc make zlib-devel libnetfilter-queue-devel libmnl-devel luajit-devel`
- `nftables` y un kernel con NFQUEUE.
- root.

NullDPI encuentra el motor automáticamente dentro de `upstream/nfq2/`. Si está en
otro lugar:

```bash
export NULLDPI_ENGINE=/path/to/engine
```

Los scripts Lua también se seleccionan automáticamente desde `upstream/lua/`. Para
definirlos manualmente:

```bash
export NULLDPI_LUA_INIT=/path/to/core.lua,/path/to/rules.lua
```

Después:

```bash
sudo ./nulldpi start --mode packet
```

Este comando crea una tabla nftables llamada `inet nulldpi` y envía los primeros
paquetes de TCP 80/443 y UDP 443 a la cola 200, luego ejecuta el motor con su
comando de ejemplo (`fake` + `multisplit`). `stop` elimina tanto el proceso como
las reglas nft.

Para ver los comandos exactos sin ejecutarlos:

```bash
./nulldpi start --mode packet --dry-run
```

Para encontrar una estrategia en modo packet, usa la herramienta de búsqueda incluida
con el motor en `upstream/` (requiere root).

El modo packet no se probó en este entorno (no había root ni bibliotecas NFQUEUE).

---

## 8) Limitaciones

- Los bloqueos a nivel IP (como Telegram en esta prueba) no se resuelven con el
  proxy local.
- El proxy cubre TCP (HTTP CONNECT y SOCKS5 CONNECT); UDP/QUIC y protocolos
  propietarios (p. ej. MTProto) no se cubren.
- `fake` necesita un socket raw (root o `CAP_NET_RAW`) y actualmente funciona solo
  para destinos IPv4; el paquete señuelo no lleva intencionalmente el flag ACK para
  que el servidor lo descarte silenciosamente y la conexión real no se dañe.
- `seqovl` y `udp-fake` aún no están en el motor del proxy; sus equivalentes están
  disponibles en `--mode packet`.
- `disorder` añade un RTO corto a la conexión (retransmisión) y puede fallar en
  servidores que no toleran el reordenamiento; `oob:+sni` es una opción más rápida
  y segura.
- `tlsrec` en algunas redes solo pasa el handshake y luego bloquea la conexión; si
  una página queda a medias, cambia a `oob:+sni`.
- Si el endpoint DoH está bloqueado, proporciona otro con `--doh`.
- El filtro de respuestas falsas también rechaza direcciones privadas/loopback, por
  lo que los nombres internos de red (como `nas.local`) no se resuelven a través del
  proxy. Hay una excepción para `localhost`; usa una IP directa para el resto.
- Las utilidades para el usuario final (servicio systemd, PAC, GUI) no están en la
  primera fase.
- En Windows el código compila y el proxy funciona, pero `oob` (datos urgentes) y
  `fake` (socket raw) no están disponibles y el modo packet es solo para Linux.

---

## 12) Compilaciones y releases automáticos

El flujo `.github/workflows/build.yml` ejecuta las pruebas (`gofmt`, `go vet`,
`go test`) en cada push y PR y compila binarios para cuatro objetivos:

- `nulldpi-linux-amd64`
- `nulldpi-linux-arm64`
- `nulldpi-windows-amd64.exe`
- `nulldpi-darwin-arm64`

Al enviar un tag de versión, los mismos binarios se adjuntan automáticamente a un
release de GitHub:

```bash
git tag v0.4.0
git push origin v0.4.0
```

No se guarda ningún archivo compilado en el repositorio; `.gitignore` ignora
binarios, la carpeta `dist/`, `.freebuff/` y las bibliotecas precompiladas.

---

## 9) Estructura del proyecto

```
cli/           código de línea de comandos (Go)
desktop/       aplicación de escritorio (Fyne)
main.go        CLI y ayuda
config.go      configuración y rutas XDG
daemon.go      start/stop/status/restart/serve
proxy.go       proxy local HTTP/CONNECT
socks.go       listener SOCKS5 (CONNECT + auth) con el mismo motor desync
desync.go      análisis de ClientHello multirregistro y motor de estrategias
doh.go         DNS-over-HTTPS + caché + rechazo de respuestas falsas
learn.go       memoria de estrategias per-host y comando learn
probe.go       test y auto
packet.go      modo a nivel de paquetes + nftables
rawfake.go     construcción del paquete señuelo (decoy, TTL, md5, SNI)
platform_unix.go   socket raw, TTL y OOB para Linux/BSD/macOS
platform_windows.go versión Windows (sin OOB ni paquete raw)
rawfake_test.go pruebas de construcción de paquete/señuelo y control de acceso
probe_test.go  pruebas de detección de bloqueo en test/learn
desync_test.go pruebas del motor de estrategias y del filtro DNS
.github/workflows/build.yml compilaciones automáticas Linux/Windows/macOS + release
upstream/      código fuente del motor de paquetes (para modo packet)
```

---

## 10) Siguientes pasos sugeridos (fase dos)

1. Soporte de SOCKS5/HTTP upstream para evadir bloqueos a nivel IP.
2. Cobertura UDP/QUIC (SOCKS5 `UDP ASSOCIATE`) o redirección automática del
   navegador a TCP.
3. Servicio systemd por usuario y PAC para configuración automática de clientes.
4. Pruebas automáticas del modo packet con la herramienta de búsqueda del motor y
   mapeo de resultados a estrategias del CLI.
5. Detección de cortes a mitad de conexión y mejora automática de la estrategia
   para ese dominio.
6. Cobertura IPv6 para el paquete señuelo y añadir `seqovl` al motor del proxy.

---

## 11) Técnicas y justificación

Todos los métodos del proyecto usan técnicas públicas y conocidas de evasión de DPI
en espacio de usuario:

| Técnica | Por qué es efectiva |
|---|---|
| Corte del ClientHello en el SNI | los filtros simples solo ven el paquete con el nombre completo |
| Reframing del registro TLS (`tlsrec`) | los filtros que reensamblan TCP pero leen un registro se confunden |
| Reordenación con `TTL=1` (`disorder`) | el DPI ve el orden, el servidor reensambla correctamente tras el retransmit |
| Byte urgente (`oob`) | el contador/parser del filtro se rompe con datos fuera de banda |
| Cortes múltiples y `chunk` | límites extra para reensamblado y coincidencia de patrones |
| `tlsminor` | algunos filtros son sensibles a la versión del registro |
| `dcsmix` | filtros que comparan Host letra por letra |
| DoH + rechazo de respuestas falsas | se eliminan el DNS envenenado y las páginas de bloqueo |
| Memoria per-host | cada sitio se reabre con la técnica que realmente funcionó para él |

### Lo que deliberadamente no se implementó

- **seqovl y fake sobre UDP**: necesitan NFQUEUE/socket raw con control completo del
  flujo; sus equivalentes están disponibles en `--mode packet`. (`fake` basado en
  socket raw sí se implementó.)
- **`UDP ASSOCIATE`/udp-fake**: el motor desync actual es TCP; QUIC aún no se cubre
  (ver limitaciones).
- **Driver/servicio de kernel**: específicos del SO e imposibles sin root; se
  implementaron sus análogos TCP (`split`, `disorder`, corte basado en SNI).
- **Corte `random` real**: no reproducible y sin lugar fijo en la búsqueda
  automática; el mismo efecto se obtiene con `split:<número>`.
```
