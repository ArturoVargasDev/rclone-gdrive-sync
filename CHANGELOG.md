# Changelog

Formato basado en [Keep a Changelog](https://keepachangelog.com/es-ES/1.1.0/) y [SemVer](https://semver.org/lang/es/).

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
