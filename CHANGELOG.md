# Changelog

Formato basado en [Keep a Changelog](https://keepachangelog.com/es-ES/1.1.0/) y [SemVer](https://semver.org/lang/es/).

## [2.1.2]

### Corregido
- **Carpetas de Drive (TUI)**: al desmarcar una carpeta desde el modo *"Todo Mi unidad"*, solo se desmarca esa carpeta manteniendo marcadas todas las demás.
- **`setup` (`client_secret` y cancelación)**: usa `term.ReadPassword` nativo (sin `stty` externo) y aborta limpiamente ante `Ctrl+C` o EOF; ejecuta `systemctl --user daemon-reload` antes de activar el timer.
- **Ciclo de vida y visibilidad del TUI**: cancela subprocesos `rclone` en curso si sales con `Ctrl+C` y ajusta las líneas largas en el visor de salida para que no se corten.

## [2.1.1]

### Mejorado
- Primera ejecución en terminal interactiva sin `config.conf`: abre automáticamente el menú en lugar de fallar.
- En el TUI (*Exclusiones*), pulsar `r` aplica `--resync` directamente con spinner (igual que en *Carpetas de Drive*).
- `gdrive-sync logs` detecta rotación/truncado del archivo de log (`tail -F` nativo).
- Soporte de `NO_COLOR=1` en el TUI y sección de problemas comunes en READMEs.

## [2.1.0]

### Añadido
- **Sincronización selectiva de carpetas de Drive en el TUI** (`gdrive-sync menu` → *Carpetas de Drive* o `gdrive-sync folders`): lista carpetas existentes en Google Drive, permite marcar/desmarcar con `Space`, crear carpetas nuevas con `n` (`rclone mkdir`), volver a *"Todo Mi unidad"* con `a`, y aplicar con `--resync` (`r`).
- Mantiene automáticamente `+ /RCLONE_TEST` al inicio y `- *` al final en `filter.txt` sin perder exclusiones personalizadas.

### Corregido
- `.goreleaser.yaml`: `recommends` específico por formato (`libnotify-bin` para `.deb`, `libnotify` para `.rpm`).
- `README.md` / `README.es.md`: corregido el nombre del paquete RPM a `_amd64.rpm`.

## [2.0.0]

### Añadido
- Reescritura completa a **Go** como un único binario estático (`CGO_ENABLED=0`), retrocompatible con `config.conf`, `filter.txt` y `bisync_workdir` de `v1.x`.
- **TUI moderno con Bubble Tea** (`gdrive-sync menu`): navegación con flechas, spinner en vivo, visor de resultados scrollable, checkboxes interactivos para `filter.txt` y selector de papelera local.
- `gdrive-sync doctor --json`: salida estructurada en JSON para monitoreo o scripts.
- Parseo nativo de `rclone --use-json-log` para clasificación exacta de errores.
- Empaquetado automatizado con GoReleaser (`.deb`, `.rpm`, `.tar.gz`, `SHA256SUMS` para `linux/amd64` y `linux/arm64`) y receta `packaging/aur/PKGBUILD`.

### Cambiado
- Eliminadas las dependencias externas de `flock`, `curl` y utilidades GNU/coreutils (`syscall.Flock` y `net/http` nativos).
- `install.sh` instala un binario precompilado o compila desde fuente con Go.

## [1.2.0]

### Añadido
- Matriz multi-distro en GitHub Actions (`ubuntu:24.04`, `debian:bookworm-slim`, `fedora:41`, `archlinux:base`) ejecutando pruebas en entorno headless.
- Workflow de releases automáticos (`.github/workflows/release.yml`) al publicar tags `v*.*.*` con `.tar.gz` y `SHA256SUMS`.
- Documentación de arquitectura en `docs/ARCHITECTURE.md` y badges en `README.md` / `README.es.md`.
- Pruebas integradas de `install.sh` y `uninstall.sh` en `tests/run_tests.sh`.

## [1.1.0]

### Añadido
- `gdrive-sync setup`: asistente idempotente que configura `LOCAL_DIR`, crea/actualiza el remote de Google Drive con `rclone config create|update|reconnect` (con `client_id` propio, entrada oculta para el secreto y modo headless), sube el centinela `RCLONE_TEST` y ofrece activar el timer.
- `gdrive-sync menu`: menú interactivo en terminal (Bash puro) con acceso a setup, doctor, sync, dry-run, pausa/reanudación, estado, papelera y exclusiones comunes de `filter.txt`.

## [1.0.0]

### Añadido
- `gdrive-sync doctor`: diagnóstico de solo lectura (dependencias, versión de rclone, configuración, remote, `client_id` propio vs. compartido, autenticación, centinela local/remoto, systemd, linger y `PATH`). Nunca imprime credenciales.
- `gdrive-sync dry-run`: simula `rclone bisync` sin modificar archivos.
- `gdrive-sync trash list` / `trash restore`: gestión de la papelera local, con protección contra path traversal y sin sobreescribir salvo `--force`.
- `gdrive-sync version` / `--version`.
- Validación de `config.conf` y de dependencias antes de sincronizar.
- Suite de pruebas automatizadas (`tests/run_tests.sh`) con mocks y CI con `bash -n`, ShellCheck y tests.
- `install.sh` valida `rclone >= 1.68`, respeta `LOCAL_DIR` de una config existente y avisa si falta `~/.local/bin` en el `PATH`.

### Cambiado
- Código modularizado: `bin/gdrive-sync` (punto de entrada) + `lib/{core,sync,doctor,trash}.sh`, instalados en `~/.local/lib/gdrive-sync/`.
- Las exclusiones por defecto (`build`, `node_modules`, `.git`) aplican en cualquier subcarpeta.
- `TimeoutStartSec=2h` y `After=network-online.target` en el servicio.
- Detección de errores más robusta (cuota 403/429, fallo de centinela, borrado masivo) y orden que evita `--resync` indebidos.
- `DRIVE_EXPORT_FORMATS` y `DRIVE_CHUNK_SIZE` pueden dejarse vacíos para remotes que no son Google Drive.

### Corregido
- `force` y `resync` ya no dejan el timer apagado si fallan o se interrumpen.
- `gdrive-sync logs` sigue el log tras su rotación (`tail -F`).

## [0.1.0]
- Versión inicial: sincronización bidireccional con `rclone bisync` + `systemd --user`, papelera local, centinela y protección contra borrados masivos.
