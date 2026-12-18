# shellcheck shell=bash
# Gestión de la papelera local (--backup-dir1): listar y restaurar archivos.

cmd_trash_help() {
    cat << 'XEOF'
Uso: gdrive-sync trash <subcomando>

Subcomandos:
  list                          Lista los archivos en la papelera local (por defecto)
  restore <AAAA-MM-DD/ruta> [--force]
                                Restaura un archivo a LOCAL_DIR. Sin --force no sobreescribe
  help                          Muestra esta ayuda
XEOF
}

_trash_list() {
    if [[ ! -d "$TRASH_BASE" ]] || [[ -z "$(find "$TRASH_BASE" -type f -print -quit 2>/dev/null)" ]]; then
        echo "La papelera local está vacía ($TRASH_BASE)."
        return 0
    fi
    find "$TRASH_BASE" -type f -printf '%P\n' | LC_ALL=C sort
}

_trash_restore() {
    local rel="" force=false arg
    for arg in "$@"; do
        case "$arg" in
            --force) force=true ;;
            *)
                if [[ -n "$rel" ]]; then
                    echo "Error: demasiados argumentos." >&2
                    return 1
                fi
                rel="$arg"
                ;;
        esac
    done

    if [[ -z "$rel" ]]; then
        echo "Error: indica la ruta a restaurar (ver 'gdrive-sync trash list')." >&2
        return 1
    fi
    if [[ "$rel" == /* || "/$rel/" == */../* || "/$rel/" == */./* || "/$rel/" == *//* ]]; then
        echo "Error: ruta inválida (no se permiten rutas absolutas, '.', '..' ni '//')." >&2
        return 1
    fi
    if ! [[ "$rel" =~ ^[0-9]{4}-[0-9]{2}-[0-9]{2}/.+ ]]; then
        echo "Error: formato esperado AAAA-MM-DD/ruta/al/archivo." >&2
        return 1
    fi

    local src="$TRASH_BASE/$rel"
    if [[ -L "$src" || ! -f "$src" ]]; then
        echo "Error: no existe en la papelera: $rel" >&2
        return 1
    fi

    local dest="$LOCAL_DIR/${rel#*/}"
    if [[ ( -e "$dest" || -L "$dest" ) && "$force" != "true" ]]; then
        echo "Error: ya existe $dest. Usa --force para sobreescribirlo." >&2
        return 1
    fi

    if ! mkdir -p "$(dirname "$dest")"; then
        echo "Error: no se pudo crear el directorio destino." >&2
        return 1
    fi
    if ! mv -f -- "$src" "$dest"; then
        echo "Error: no se pudo restaurar el archivo." >&2
        return 1
    fi
    echo "Restaurado: $dest"
}

cmd_trash() {
    local sub="${1:-list}"
    [[ $# -gt 0 ]] && shift

    case "$sub" in
        list)
            _trash_list
            ;;
        restore)
            validate_config
            _trash_restore "$@"
            ;;
        help|-h|--help)
            cmd_trash_help
            ;;
        *)
            echo "Subcomando desconocido: $sub" >&2
            cmd_trash_help >&2
            return 1
            ;;
    esac
}
