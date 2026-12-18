[English](README.md) | **Español**

# rclone-gdrive-sync

[![Lint and Test](https://github.com/ArturoVargasDev/rclone-gdrive-sync/actions/workflows/lint.yml/badge.svg)](https://github.com/ArturoVargasDev/rclone-gdrive-sync/actions/workflows/lint.yml)
[![License: MIT](https://img.shields.io/badge/License-MIT-blue.svg)](LICENSE)

Sincronización bidireccional gratuita, confiable y blindada entre Linux y Google Drive (u otros remotes de `rclone`) usando `rclone bisync` + `systemd --user`.

Pensado para cubrir la falta de clientes gratuitos y estables en Linux sin perder archivos por errores de red, límites de cuota o borrados accidentales. Incluye asistente de configuración automatizado (`setup`), diagnóstico (`doctor`), menú interactivo en terminal (`menu`) e interfaz bilingüe automática (español / inglés).

![Demo de gdrive-sync](docs/demo.gif)

## Características de seguridad

- **Papelera local automática (`--backup-dir1`)**: los archivos borrados desde el remoto se mueven a `~/.local/share/rclone/trash/YYYY-MM-DD` y se conservan 30 días antes de purgarse. Se pueden listar y restaurar con `gdrive-sync trash`.
- **Archivo centinela (`--check-access`)**: exige que exista `RCLONE_TEST` en ambos lados; si un disco no monta o una ruta aparece vacía, aborta antes de borrar nada.
- **Protección contra borrados masivos (`>50%`)**: si mueves o borras más del 50% de los archivos de golpe, `bisync` aborta y te notifica para que lo confirmes manualmente con `gdrive-sync force`.
- **Sin `--resync` destructivo automático**: solo ejecuta `--resync` en la primera corrida (cuando no existe estado previo). Ante errores de red, centinela o cuota (`403`/`429`), nunca sobreescribe ni re-descarga archivos borrados.
- **Resiliencia nativa**: usa `--resilient --recover --max-lock 2h`, chequeo de internet previo, `flock` antes de rotar logs y notificaciones de escritorio (`notify-send`).
- **Bajo impacto en el sistema**: el servicio `systemd` corre con `Nice=10`, `IOSchedulingClass=idle` y `TimeoutStartSec=2h`.

## Requisitos

- `rclone` (`>= 1.68` para `--recover` y `--resilient`)
- `systemd` (sesión de usuario)
- Opcionales: `libnotify` (`notify-send` para notificaciones) y `go >= 1.24` (solo si compilas desde fuente)

## Instalación

### Opción A — Paquete / Binario (GitHub Releases)
Descarga el `.deb`, `.rpm` o `.tar.gz` para `amd64` / `arm64` desde [Releases](https://github.com/ArturoVargasDev/rclone-gdrive-sync/releases):

```bash
# Debian / Ubuntu
sudo apt install ./rclone-gdrive-sync_*_amd64.deb

# Fedora
sudo dnf install ./rclone-gdrive-sync_*_amd64.rpm
```

### Opción B — Arch / CachyOS (PKGBUILD)
```bash
git clone https://github.com/ArturoVargasDev/rclone-gdrive-sync.git
cd rclone-gdrive-sync/packaging/aur && makepkg -si
```

### Opción C — Desde código fuente
```bash
git clone https://github.com/ArturoVargasDev/rclone-gdrive-sync.git
cd rclone-gdrive-sync
./install.sh
```

Compila un único binario estático en Go a `~/.local/bin/gdrive-sync`, copia las configuraciones a `~/.config/gdrive-sync/` (sin sobreescribir si ya existen) y las unidades a `~/.config/systemd/user/`.

## Configurar Google Drive (100% gratis, sin tarjeta)

> **Atajo:** `gdrive-sync setup` automatiza los pasos 6 a 8 (crea o actualiza el remote con `rclone config create`, sube `RCLONE_TEST` y activa el timer) y pide el `client_id`/`client_secret` con entrada oculta. Crear el proyecto y las credenciales en Google Cloud (pasos 1 a 5) sigue siendo manual.

Usar el `client_id` compartido de `rclone` suele provocar errores `403 RATE_LIMIT_EXCEEDED` y será restringido aún más a partir de abril de 2027. Crear el tuyo en Google Cloud Console es gratuito y no requiere facturación:

1. Entra a [Google Cloud Console](https://console.cloud.google.com/) y crea un proyecto nuevo (ej. `rclone-personal`).
2. Ve a **APIs & Services → Library**, busca **Google Drive API** y pulsa **Enable**.
3. Ve a **Google Auth Platform → Branding (Desarrollo de la marca)**:
   - **Nombre de la app**: `Rclone` (o el que prefieras)
   - **Correo de asistencia** y **Contacto del desarrollador**: tu correo de Gmail
   - **Logotipo**: déjalo **vacío**
   - **Página principal**: ej. `https://rclone.org`
   - **Política de privacidad**: ej. `https://rclone.org/privacy/`
   - **Dominios autorizados**: agrega el dominio usado arriba (ej. `rclone.org`) y guarda.
4. Ve a **Google Auth Platform → Audience (Público)**, selecciona **External** y pulsa **Publish App (Publicar aplicación)** para que el token no expire cada 7 días (no hace falta enviarla a verificación).
5. Ve a **Google Auth Platform → Clients → + Create Client**, elige **Desktop app**, y copia tu **Client ID** y **Client Secret**.
6. Ejecuta el asistente automatizado:
   ```bash
   gdrive-sync setup
   ```
   *(O si prefieres hacerlo manualmente: `rclone config`, sube `rclone copyto ~/GoogleDrive/RCLONE_TEST gdrive:RCLONE_TEST` y activa el timer con `systemctl --user enable --now gdrive-sync.timer`).*
7. (Opcional) Mantener el timer activo incluso sin sesión gráfica abierta:
   ```bash
   sudo loginctl enable-linger "$USER"
   ```

## Uso diario

```bash
gdrive-sync menu      # Menú interactivo en terminal (setup, doctor, sync, papelera, exclusiones...)
gdrive-sync setup     # Asistente: carpeta local, remote de Google Drive (client_id propio), centinela y timer
gdrive-sync           # Sincronización manual inmediata
gdrive-sync doctor    # Diagnóstico de solo lectura (dependencias, config, remote, centinela, systemd; soporta --json)
gdrive-sync dry-run   # Simula la sincronización sin modificar archivos
gdrive-sync folders   # Elegir carpetas específicas de Drive a sincronizar (TUI selectivo)
gdrive-sync trash list                        # Lista los archivos de la papelera local
gdrive-sync trash restore AAAA-MM-DD/ruta     # Restaura un archivo (usa --force para sobreescribir)
gdrive-sync version   # Muestra la versión
gdrive-sync status    # Estado del timer y últimas líneas del log
gdrive-sync pause     # Pausa la sincronización automática
gdrive-sync resume    # Reactiva la sincronización automática
gdrive-sync logs      # Ver logs en tiempo real (tail -F)
gdrive-sync force     # Confirmar cambios/borrados masivos (>50%) de forma segura
gdrive-sync resync    # Ejecutar --resync manual pausando el timer
```

## Personalización

Edita `~/.config/gdrive-sync/config.conf` para cambiar:
- `LOCAL_DIR` (por defecto `~/GoogleDrive`)
- `REMOTE` (por defecto `gdrive:`, compatible con cualquier remote de `rclone`)
- `TRASH_RETENTION_DAYS` (por defecto `30`)
- `TPSLIMIT`, `TRANSFERS`, `CHECKERS`, `ENABLE_NOTIFICATIONS`
- `GDRIVE_SYNC_LANG` (`"es"` o `"en"`; vacío detecta automáticamente el idioma del sistema)

Edita `~/.config/gdrive-sync/filter.txt` (o usa la opción de exclusiones en `gdrive-sync menu`) y recuerda correr `gdrive-sync resync` después de cambiar los filtros.

## Desinstalación

```bash
./uninstall.sh
```

Detiene y elimina el binario, los módulos y las unidades `systemd`, manteniendo intactos tus archivos en `~/GoogleDrive` y tu configuración en `~/.config/gdrive-sync/`.

## Problemas comunes

- **Primera vez**: ejecuta `gdrive-sync` (o `gdrive-sync menu`) para abrir el asistente inicial.
- **Borrado masivo (`>50%`)**: si fue intencional, confirma con `gdrive-sync force`.
- **Token vencido o límite 403**: ejecuta `gdrive-sync setup` y elige opción 2 o 3.
- **Recuperar un archivo borrado**: abre `gdrive-sync menu` → *Papelera local*, o usa `gdrive-sync trash restore AAAA-MM-DD/ruta`.

## Arquitectura

Consulta [docs/ARCHITECTURE.md](docs/ARCHITECTURE.md) (en inglés) para ver la estructura de módulos y decisiones de seguridad.

## Licencia

[MIT](LICENSE)
